package gqlschema

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// builtDocuments are the files whose literal only starts a document that a function finishes; the package of the
// function checks what it builds.
var builtDocuments = map[string]string{
	"cmd/objectstorage/metrics.go": "bucketMetricsQuery, checked in cmd/objectstorage",
}

// clientDocuments are the whole documents of the client's code.
func clientDocuments(t *testing.T) []Document {
	t.Helper()
	docs, err := Documents("../..")
	if err != nil {
		t.Fatal(err)
	}
	var out []Document
	for _, d := range docs {
		if d.Complete() {
			out = append(out, d)
		} else if _, ok := builtDocuments[d.File]; !ok {
			t.Errorf("%s: the literal is not a whole document and no test checks what is built from it", d)
		}
	}
	return out
}

func TestEveryDocumentOfTheClientValidatesAgainstThePinnedSchema(t *testing.T) {
	ops := map[string]bool{}
	for _, d := range clientDocuments(t) {
		if err := Validate(d.Text); err != nil {
			t.Errorf("%s: %v", d, err)
		}
		q, _ := parser.ParseQuery(&ast.Source{Input: d.Text})
		for _, op := range q.Operations {
			ops[op.Name] = true
		}
	}
	// The search finds the documents of every package that has them, the two that need resolvedRule and displayLabel
	// among them.
	for _, op := range []string{"CdnSecurityEvents", "CdnSecurityAnalytics", "CdnMetricsSummary", "CubecliCdnLogs",
		"CubecliCdnLogsExport", "KubernetesMetrics", "ManagedDatabaseState", "DdosTrafficCapture", "ObjectStorageUsage"} {
		if !ops[op] {
			t.Errorf("operation %s not found in the code", op)
		}
	}
}

func TestThePinnedSchemaRefusesWhatItDoesNotHave(t *testing.T) {
	err := Validate(`query($z: ID!) { cdnSecurityTop(zoneUuid: $z, minutes: 60, by: RULE, limit: 1) { key nickname } }`)
	if err == nil || !strings.Contains(err.Error(), `Cannot query field "nickname"`) {
		t.Fatalf("got %v", err)
	}
}

func TestVariablesFillWhatTheDocumentRequires(t *testing.T) {
	vars, err := Variables(`query Q($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int = 5, $after: CdnEventCursorInput, $f: DdosStatsFilter!) {
  cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit) { key }
  a: cdnSecurityEvents(zoneUuid: $zoneUuid, minutes: $minutes, limit: 1, after: $after) { visitorDataVisible }
  ddosTrafficStats(filter: $f) { intervalSeconds }
}`)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(vars)
	// Required ones only, of their type; an input object gets its required fields.
	want := `{"by":"REASON","f":{"endTime":1,"interval":"S10","startTime":1},"minutes":1,"zoneUuid":"00000000-0000-0000-0000-000000000000"}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

// CheckServed reads the answer of the real endpoint: an anonymous caller of a document it accepts gets
// UNAUTHENTICATED from every field (with a path); a document it does not accept is refused with errors without a path.
func TestCheckServedTellsARefusedDocument(t *testing.T) {
	const doc = `query CdnSecurityAnalytics($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int!) {
  cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit) { key label displayLabel }
}`
	answers := map[string]struct {
		status int
		body   string
		want   string // "" accepted, else a part of the error
	}{
		"accepted": {200, `{"data":null,"errors":[{"message":"Authentication required","locations":[{"line":2,"column":3}],"path":["cdnSecurityTop"],"extensions":{"code":"UNAUTHENTICATED"}}]}`, ""},
		"refused": {200, `{"data":null,"errors":[{"message":"Cannot query field \"displayLabel\" on type \"CdnSecurityTopRow\".","locations":[{"line":2,"column":95}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`,
			`GRAPHQL_VALIDATION_FAILED: Cannot query field "displayLabel"`},
		"variables": {200, `{"data":null,"errors":[{"message":"Variable '$by' has invalid value: Value 'REASON' does not exist in 'CdnSecurityTopBy' enum.","extensions":{"code":"BAD_USER_INPUT"}}]}`,
			"BAD_USER_INPUT: Variable '$by'"},
		"http":      {429, `{"detail":"Too many requests"}`, "HTTP 429"},
		"not json":  {200, `<html>`, "not a GraphQL answer"},
		"no errors": {200, `{"data":{"cdnSecurityTop":[]}}`, ""},
	}
	for name, a := range answers {
		t.Run(name, func(t *testing.T) {
			var sent *http.Request
			var body []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent = r
				body, _ = io.ReadAll(r.Body)
				w.WriteHeader(a.status)
				_, _ = io.WriteString(w, a.body)
			}))
			defer srv.Close()
			err := CheckServed(context.Background(), srv.Client(), srv.URL+"/graphql", doc)
			if a.want == "" && err != nil || a.want != "" && (err == nil || !strings.Contains(err.Error(), a.want)) {
				t.Fatalf("got %v, want %q", err, a.want)
			}
			if sent.Method != http.MethodPost || sent.Header.Get("Authorization") != "" || sent.Header.Get("X-Requested-With") == "" {
				t.Fatalf("sent %s with headers %v", sent.Method, sent.Header)
			}
			var req struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			if err := json.Unmarshal(body, &req); err != nil || req.Query != doc || req.Variables["by"] != "REASON" || req.Variables["limit"] != 1.0 {
				t.Fatalf("body %s", body)
			}
		})
	}
	// A document the pinned schema refuses is not sent.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent") }))
	defer srv.Close()
	if err := CheckServed(context.Background(), srv.Client(), srv.URL, `query { nothing }`); err == nil || !strings.Contains(err.Error(), "pinned schema") {
		t.Fatalf("got %v", err)
	}
}

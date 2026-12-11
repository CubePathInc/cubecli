package cdn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

const testZone = "c440f550-b1b5-4a7d-a337-f8392ea75a29"

// gqlReq is one GraphQL request the command sent.
type gqlReq struct {
	Vars   map[string]any
	Header http.Header
	Query  string
}

func (r gqlReq) input() map[string]any { m, _ := r.Vars["input"].(map[string]any); return m }

type fakeAPI struct {
	mu   sync.Mutex
	reqs []gqlReq
}

func (f *fakeAPI) requests() []gqlReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]gqlReq(nil), f.reqs...)
}

// runLogs runs `cdn <args>` against a fake GraphQL endpoint; respond gets the request number (from 0).
func runLogsCmd(t *testing.T, respond func(n int, r gqlReq) string, args ...string) (stdout, stderr string, f *fakeAPI, err error) {
	t.Helper()
	f = &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Query     string
			Variables map[string]any
		}
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		n := len(f.reqs)
		req := gqlReq{Vars: body.Variables, Header: r.Header.Clone(), Query: body.Query}
		f.reqs = append(f.reqs, req)
		f.mu.Unlock()
		_, _ = w.Write([]byte(respond(n, req)))
	}))
	defer srv.Close()

	root := &cobra.Command{Use: "cubecli", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.AddCommand(NewCmd())
	var errBuf bytes.Buffer
	root.SetErr(&errBuf)
	root.SetArgs(append([]string{"cdn"}, args...))
	ctx := context.WithValue(context.Background(), cmdutil.ClientKey, api.NewClient(srv.URL, "tok"))

	oldStdout, oldColor := os.Stdout, color.Output
	r, w, _ := os.Pipe()
	os.Stdout, color.Output = w, w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	err = root.ExecuteContext(ctx)
	_ = w.Close()
	os.Stdout, color.Output = oldStdout, oldColor
	return <-done, errBuf.String(), f, err
}

func pageJSON(rows string, next string, extra string) string {
	if next == "" {
		next = "null"
	}
	return fmt.Sprintf(`{"data":{"cdnLogs":{"rows":[%s],"next":%s,"canonical":"","plan":{"class":"LIST","estimatedRows":null,"branches":1,"retentionDays":30,"dataUntilMs":1796946000000,"effectiveFromMs":1796942400000,"approximate":false},"retentionDays":30,"visitorDataVisible":false%s}}}`, rows, next, extra)
}

func rowJSON(ts int64, id string, values string) string {
	return fmt.Sprintf(`{"requestId":%q,"timestampMs":%d,"values":%s,"truncatedFields":[],"untrustedFields":["path"]}`, id, ts, values)
}

func TestLogsRequestShapeAndTable(t *testing.T) {
	out, _, f, err := runLogsCmd(t, func(n int, r gqlReq) string {
		return pageJSON(rowJSON(1796946000123, "aa", `{"host":"cdn.example.com","method":"GET","path":"/a/b","status":200,"totalTimeMs":0.39,"cacheStatus":"HIT"}`), "", "")
	}, "logs", testZone, "--q", `status >= 500`, "--since", "2h", "--fields", "host,path,status", "--dataset", "origin-requests", "--limit", "10")
	if err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	in := reqs[0].input()
	scope, _ := in["scope"].(map[string]any)
	rng, _ := in["range"].(map[string]any)
	if in["dataset"] != "ORIGIN_REQUESTS" || scope["zoneUuid"] != testZone || rng["minutes"] != 120.0 || in["q"] != "status >= 500" || in["limit"] != 10.0 {
		t.Fatalf("input %v", in)
	}
	if fl, _ := in["fields"].([]any); len(fl) != 3 || fl[0] != "host" {
		t.Fatalf("fields %v", in["fields"])
	}
	if _, has := in["tail"]; has {
		t.Fatal("a plain read must not take a tail lease")
	}
	if !strings.HasPrefix(reqs[0].Header.Get("X-CubePath-Client"), "cubecli/") {
		t.Fatalf("header %v", reqs[0].Header)
	}
	// the columns are the ones asked for, in that order; a field the row has but was not asked for is not shown
	if !strings.Contains(out, "2026-12-10T") || !strings.Contains(out, "cdn.example.com") || !strings.Contains(out, "/a/b") ||
		strings.Contains(out, "totalTimeMs") || strings.Index(out, "host") > strings.Index(out, "path") {
		t.Fatalf("table:\n%s", out)
	}
}

func TestLogsAllZonesAndExplicitRange(t *testing.T) {
	_, _, f, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") },
		"logs", "all", "--from", "2026-12-10T10:00:00Z", "--to", "2026-12-10T11:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	in := f.requests()[0].input()
	rng, _ := in["range"].(map[string]any)
	if sc, _ := in["scope"].(map[string]any); len(sc) != 0 {
		t.Fatalf("scope %v", sc)
	}
	if rng["from"] != 1796896800000.0 || rng["to"] != 1796900400000.0 || rng["minutes"] != nil {
		t.Fatalf("range %v", rng)
	}
}

func TestLogsPaginatesByCursor(t *testing.T) {
	_, errOut, f, err := runLogsCmd(t, func(n int, r gqlReq) string {
		var rows []string
		count := 200
		next := `{"timestampMs":1796946000100,"requestId":"c1"}`
		if n == 1 {
			count, next = 50, `{"timestampMs":1796946000000,"requestId":"c2"}`
		}
		for i := 0; i < count; i++ {
			rows = append(rows, rowJSON(1796946000000+int64(n*1000+i), fmt.Sprintf("r%d-%d", n, i), `{"status":200}`))
		}
		return pageJSON(strings.Join(rows, ","), next, "")
	}, "logs", testZone, "--limit", "250", "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	if reqs[0].input()["limit"] != 200.0 || reqs[0].input()["after"] != nil {
		t.Fatalf("first %v", reqs[0].input())
	}
	after, _ := reqs[1].input()["after"].(map[string]any)
	if reqs[1].input()["limit"] != 50.0 || after["requestId"] != "c1" || after["timestampMs"] != 1796946000100.0 {
		t.Fatalf("second %v", reqs[1].input())
	}
	_ = errOut
}

func TestLogsJSONOutput(t *testing.T) {
	out, _, _, err := runLogsCmd(t, func(int, gqlReq) string {
		return pageJSON(rowJSON(1796946000123, "aa", `{"status":200,"big":9007199254740993}`), `{"timestampMs":5,"requestId":"zz"}`, "")
	}, "logs", testZone, "--output", "json", "--limit", "1")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Rows []struct {
			RequestID string
			Values    map[string]json.Number
		}
		Next *struct {
			RequestID string
		}
		Plan struct{ Class string }
	}
	dec := json.NewDecoder(strings.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Rows) != 1 || got.Rows[0].RequestID != "aa" || got.Rows[0].Values["big"] != "9007199254740993" || got.Next == nil || got.Next.RequestID != "zz" || got.Plan.Class != "LIST" {
		t.Fatalf("got %+v\n%s", got, out)
	}
	// the global --json is the same output
	out2, _, _, _ := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") }, "--json", "logs", testZone)
	if !strings.Contains(out2, `"rows": []`) {
		t.Fatalf("--json: %s", out2)
	}
}

func TestLogsResumeFromCursor(t *testing.T) {
	_, _, f, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") },
		"logs", testZone, "--cursor", "1796946000100:abc:def")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := f.requests()[0].input()["after"].(map[string]any)
	if after["timestampMs"] != 1796946000100.0 || after["requestId"] != "abc:def" {
		t.Fatalf("after %v", after)
	}
}

func TestLogsEscapesThirdPartyText(t *testing.T) {
	hostile := `{"host":"h","path":"/a\u001b[31m\nINJECT\\n‮","status":200}`
	out, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON(rowJSON(1796946000123, "aa", hostile), "", "") },
		"logs", testZone, "--fields", "host,path,status")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out, "\x1b‮") || strings.Contains(out, "\nINJECT") {
		t.Fatalf("raw control characters reached the terminal: %q", out)
	}
	if !strings.Contains(out, `\x1b[31m\nINJECT\\n\u{202e}`) {
		t.Fatalf("not escaped as expected:\n%s", out)
	}
}

func gqlError(code, reason, extra string) string {
	return fmt.Sprintf(`{"data":null,"errors":[{"message":"server message","extensions":{"code":%q,"reason":%q%s}}]}`, code, reason, extra)
}

func TestLogsSyntaxErrorPointsAtTheQuery(t *testing.T) {
	_, _, _, err := runLogsCmd(t, func(int, gqlReq) string {
		return gqlError("BAD_USER_INPUT", "syntax", `,"position":12`)
	}, "logs", testZone, "--q", `status >= 5 AND`)
	if err == nil {
		t.Fatal("want an error")
	}
	var a *api.APIError
	if !errors.As(err, &a) {
		t.Fatalf("main.go prints an APIError: %T", err)
	}
	lines := strings.Split(a.Detail, "\n")
	if len(lines) < 3 || !strings.Contains(lines[0], "position 12") || lines[1] != "  status >= 5 AND" || lines[2] != "  "+strings.Repeat(" ", 12)+"^" {
		t.Fatalf("detail:\n%s", a.Detail)
	}
	var g *api.GQLError
	if !errors.As(err, &g) || g.Reason != "syntax" {
		t.Fatalf("the GraphQL error must stay reachable: %v", err)
	}
}

func TestLogsRangeErrorSaysWhatToDo(t *testing.T) {
	_, _, _, err := runLogsCmd(t, func(int, gqlReq) string {
		return gqlError("BAD_USER_INPUT", "range", `,"maxMinutes":390,"suggestedFilters":["status","host"]`)
	}, "logs", testZone, "--since", "7d", "--q", `path : "x"`)
	if err == nil || !strings.Contains(err.Error(), "390 minutes") || !strings.Contains(err.Error(), "status, host") || !strings.Contains(err.Error(), "shorter --since") {
		t.Fatalf("got %v", err)
	}
}

func TestLogsVisitorPermissionAndZoneErrors(t *testing.T) {
	_, _, _, err := runLogsCmd(t, func(int, gqlReq) string {
		return gqlError("FORBIDDEN", "visitor_permission", `,"field":"clientIp"`)
	}, "logs", testZone, "--fields", "clientIp")
	if err == nil || !strings.Contains(err.Error(), "cdn_visitors:view") || !strings.Contains(err.Error(), "clientIp") {
		t.Fatalf("got %v", err)
	}
	_, _, _, err = runLogsCmd(t, func(int, gqlReq) string { return gqlError("NOT_FOUND", "zone_not_found", "") }, "logs", testZone)
	if !api.IsGQLError(err, "NOT_FOUND", "zone_not_found") {
		t.Fatalf("got %v", err)
	}
}

func TestLogsRetriesAShortRateLimit(t *testing.T) {
	out, errOut, f, err := runLogsCmd(t, func(n int, r gqlReq) string {
		if n < 2 {
			return gqlError("RATE_LIMITED", "org_busy", `,"retryAfterMs":5`)
		}
		return pageJSON(rowJSON(1796946000123, "aa", `{"status":200}`), "", "")
	}, "logs", testZone)
	if err != nil || len(f.requests()) != 3 || !strings.Contains(out, "200") || !strings.Contains(errOut, "org_busy") {
		t.Fatalf("err=%v requests=%d err output=%q", err, len(f.requests()), errOut)
	}
}

func TestLogsDoesNotWaitLongForARateLimit(t *testing.T) {
	_, _, f, err := runLogsCmd(t, func(int, gqlReq) string {
		return gqlError("RATE_LIMITED", "budget", `,"retryAfterMs":45000`)
	}, "logs", testZone)
	if !api.IsGQLError(err, "RATE_LIMITED", "budget") || len(f.requests()) != 1 || !strings.Contains(err.Error(), "45000 ms") {
		t.Fatalf("err=%v requests=%d", err, len(f.requests()))
	}
}

func TestLogsRejectsBadFlagsBeforeCallingTheAPI(t *testing.T) {
	cases := [][]string{
		{"logs", testZone, "--since", "1h", "--from", "2026-12-10T10:00:00Z"},
		{"logs", testZone, "--since", "31d"},
		{"logs", testZone, "--since", "soon"},
		{"logs", testZone, "--to", "2026-12-10T10:00:00Z"},
		{"logs", testZone, "--from", "2026-12-10T10:00:00Z", "--to", "2026-12-10T09:00:00Z"},
		{"logs", testZone, "--dataset", "everything"},
		{"logs", "not-a-zone"},
		{"logs", testZone, "--limit", "0"},
		{"logs", testZone, "--limit", "5001"},
		{"logs", testZone, "--output", "xml"},
		{"logs", testZone, "--cursor", "garbage"},
		{"logs", testZone, "--follow", "--cursor", "1796946000100:a"},
		{"logs", "export", "--format", "csv"},
		{"logs", "export", testZone, "--format", "xlsx"},
		{"logs", "export", testZone, "--since", "8d"},
	}
	for _, args := range cases {
		_, _, f, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") }, args...)
		if err == nil || len(f.requests()) != 0 {
			t.Errorf("%v: err=%v requests=%d", args, err, len(f.requests()))
		}
	}
}

func TestLogsVisitorFieldsWarnAndNote(t *testing.T) {
	_, errOut, _, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") }, "logs", testZone, "--fields", "host,userAgent")
	if err != nil || !strings.Contains(errOut, "audited") {
		t.Fatalf("err=%v stderr=%q", err, errOut)
	}
	_, errOut, _, _ = runLogsCmd(t, func(int, gqlReq) string {
		return pageJSON(rowJSON(1796946000123, "aa", `{"host":"h"}`), "", "")
	}, "logs", testZone, "--fields", "host,clientIp")
	if !strings.Contains(errOut, "not shown") {
		t.Fatalf("stderr=%q", errOut)
	}
}

func TestParseSince(t *testing.T) {
	ok := map[string]time.Duration{"90s": 90 * time.Second, "15m": 15 * time.Minute, "2h": 2 * time.Hour, "7d": 7 * 24 * time.Hour, "1d12h": 36 * time.Hour, "30d": 30 * 24 * time.Hour}
	for in, want := range ok {
		if got, err := parseSince(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "d", "-1h", "0m", "31d", "1x", "abc"} {
		if _, err := parseSince(in); err == nil {
			t.Errorf("%q must fail", in)
		}
	}
}

// ---- export

func exportJSON(content string, rows int, truncated bool) string {
	b, _ := json.Marshal(map[string]any{"data": map[string]any{"cdnLogsExport": map[string]any{
		"filename": "logs.csv", "contentType": "text/csv", "content": content, "rows": rows, "truncated": truncated}}})
	return string(b)
}

func TestExportToStdout(t *testing.T) {
	out, errOut, f, err := runLogsCmd(t, func(int, gqlReq) string {
		return exportJSON("host,path\r\nh,\"'=cmd\"\r\n", 1, true)
	}, "logs", "export", testZone, "--format", "csv", "--since", "3d", "--fields", "host,path", "--q", "status = 200")
	if err != nil {
		t.Fatal(err)
	}
	r := f.requests()[0]
	rng, _ := r.Vars["range"].(map[string]any)
	if r.Vars["format"] != "CSV" || r.Vars["dataset"] != "REQUESTS" || r.Vars["q"] != "status = 200" || rng["minutes"] != 4320.0 ||
		r.Vars["scope"].(map[string]any)["zoneUuid"] != testZone || r.Header.Get("X-CubePath-Client") == "" {
		t.Fatalf("vars %v", r.Vars)
	}
	if out != "host,path\r\nh,\"'=cmd\"\r\n" {
		t.Fatalf("stdout %q", out)
	}
	if !strings.Contains(errOut, "cut at 5000 rows or 8 MiB") {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestExportNDJSONToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.ndjson")
	content := "{\"host\":\"h\"}\n{\"host\":\"i\"}\n"
	_, _, f, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON(content, 2, false) },
		"logs", "export", testZone, "--format", "NDJSON", "--out", path)
	if err != nil {
		t.Fatal(err)
	}
	if f.requests()[0].Vars["format"] != "NDJSON" {
		t.Fatalf("vars %v", f.requests()[0].Vars)
	}
	got, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if string(got) != content || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %q mode %v", got, st.Mode())
	}
	// an existing file is not overwritten without --force, and the API is not called
	_, _, f2, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON("new\n", 1, false) },
		"logs", "export", testZone, "--out", path)
	if err == nil || len(f2.requests()) != 0 {
		t.Fatalf("overwrote? err=%v", err)
	}
	if _, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON("new\n", 1, false) },
		"logs", "export", testZone, "--out", path, "--force"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new\n" {
		t.Fatalf("file %q", got)
	}
}

func TestExportEscapesControlCharacters(t *testing.T) {
	out, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON("a\x1b[2J,b‮\n", 1, false) }, "logs", "export", testZone)
	if err != nil || strings.ContainsAny(out, "\x1b‮") || !strings.Contains(out, `\x1b[2J`) {
		t.Fatalf("err=%v out=%q", err, out)
	}
}

func TestExportErrorsAreDecorated(t *testing.T) {
	_, _, _, err := runLogsCmd(t, func(int, gqlReq) string {
		return gqlError("FORBIDDEN", "visitor_permission", `,"field":"clientIp"`)
	}, "logs", "export", testZone, "--fields", "clientIp")
	if !api.IsGQLError(err, "FORBIDDEN", "visitor_permission") {
		t.Fatalf("got %v", err)
	}
}

func errorsAs[T any](err error, target *T) bool {
	for err != nil {
		if t, ok := err.(T); ok {
			*target = t
			return true
		}
		switch u := err.(type) {
		case interface{ Unwrap() error }:
			err = u.Unwrap()
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				if errors.As(e, target) {
					return true
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

func TestExportNDJSONStaysValidWithHostileText(t *testing.T) {
	line1, _ := json.Marshal(map[string]any{"path": "/a\u202eb\u0085c\x7fd\u009be\u200b", "n": 1})
	line2, _ := json.Marshal(map[string]any{"ua": "x\u2060\ufeffy", "n": 2})
	content := string(line1) + "\n" + string(line2) + "\n"
	check := func(out string) {
		t.Helper()
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 {
			t.Fatalf("lines %q", out)
		}
		for i, l := range lines {
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("line %d invalid JSON: %v\n%s", i, err, l)
			}
		}
		if strings.ContainsAny(out, "\u202e\u0085\x7f\u009b\u200b\u2060\ufeff") {
			t.Fatalf("raw characters left: %q", out)
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(lines[0]), &m)
		if m["path"] != "/a\u202eb\u0085c\x7fd\u009be\u200b" {
			t.Fatalf("value changed: %q", m["path"])
		}
	}
	out, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON(content, 2, false) },
		"logs", "export", testZone, "--format", "ndjson")
	if err != nil {
		t.Fatal(err)
	}
	check(out)
	path := filepath.Join(t.TempDir(), "o.ndjson")
	if _, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return exportJSON(content, 2, false) },
		"logs", "export", testZone, "--format", "ndjson", "--out", path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	check(string(b))
}

func TestExportOutFileModeSymlinkAndJSON(t *testing.T) {
	dir := t.TempDir()
	ans := func(int, gqlReq) string { return exportJSON("a,b\n", 1, false) }
	// an existing 0644 file becomes 0600 with --force
	path := filepath.Join(dir, "o.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := runLogsCmd(t, ans, "logs", "export", testZone, "--out", path, "--force"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	// a symlink is refused, also with --force, and its target is untouched
	target := filepath.Join(dir, "target")
	_ = os.WriteFile(target, []byte("keep"), 0o600)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks")
	}
	_, _, f, err := runLogsCmd(t, ans, "logs", "export", testZone, "--out", link, "--force")
	if err == nil || len(f.requests()) != 0 {
		t.Fatalf("followed the link? err=%v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Fatalf("target %q", b)
	}
	// --json with --out writes the file and prints the summary without the content
	jpath := filepath.Join(dir, "j.csv")
	out, _, _, err := runLogsCmd(t, ans, "--json", "logs", "export", testZone, "--out", jpath)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(jpath); string(b) != "a,b\n" {
		t.Fatalf("file %q", b)
	}
	if !strings.Contains(out, `"rows": 1`) || strings.Contains(out, "a,b") {
		t.Fatalf("summary %q", out)
	}
}

func TestOriginCursorRoundTrips(t *testing.T) {
	c := logCursor{TimestampMs: 1700000000000}
	got, err := parseLogCursor(c.String(), "ORIGIN_REQUESTS")
	if err != nil || got.TimestampMs != c.TimestampMs || got.RequestID != "" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := parseLogCursor(c.String(), "REQUESTS"); err == nil {
		t.Fatal("empty request id accepted for requests")
	}
	if _, err := parseLogCursor("1700000000000:", "SECURITY_EVENTS"); err == nil {
		t.Fatal("empty request id accepted for security_events")
	}
	_, _, f, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON("", "", "") },
		"logs", testZone, "--dataset", "origin_requests", "--cursor", "1700000000000:")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := f.requests()[0].Vars["input"].(map[string]any)["after"].(map[string]any)
	if after["timestampMs"] != 1.7e12 {
		t.Fatalf("after %v", after)
	}
}

func TestJSONOutputEscapesTerminalCharacters(t *testing.T) {
	vals := `{"path":"/a\u007fb\u009bc` + "\u202e" + `d"}`
	out, _, _, err := runLogsCmd(t, func(int, gqlReq) string { return pageJSON(rowJSON(1796946000100, "r1", vals), "", "") },
		"logs", testZone, "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out, "\x7f\u009b\u202e") || !json.Valid([]byte(out)) {
		t.Fatalf("raw characters in %q", out)
	}
}

package cdn

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

// gqlResponder answers POST /graphql with the first answer whose root field the query selects, and every other
// request (the REST reads that stay: the rules of a zone) with rest[path], an empty list when there is none.
func gqlResponder(answers map[string]string, rest map[string]string) cmdtest.RequestResponder {
	return func(r cmdtest.Request) (int, string) {
		if r.Path == "/graphql" {
			for field, body := range answers {
				if strings.Contains(r.Query(), field+"(") {
					return http.StatusOK, body
				}
			}
			return http.StatusOK, `{"errors":[{"message":"no answer for this query","extensions":{"code":"INTERNAL"}}]}`
		}
		if body, ok := rest[r.Path]; ok {
			return http.StatusOK, body
		}
		return http.StatusOK, `[]`
	}
}

func graphqlRequests(reqs []cmdtest.Request) []cmdtest.Request {
	var out []cmdtest.Request
	for _, r := range reqs {
		if r.Path == "/graphql" {
			out = append(out, r)
		}
	}
	return out
}

var (
	windowKeys = []string{"domain", "from", "to"}
	noWindow   = []string{"from", "to"}
)

// TestMetricsCommandsGiveTheRESTOutput runs every command that read a REST analytics route against the recorded
// GraphQL answer and compares its --json output with the recorded REST body.
func TestMetricsCommandsGiveTheRESTOutput(t *testing.T) {
	const zone = "3f0c9b1e-5a6d-4c7e-9f21-0a1b2c3d4e5f"
	cases := []struct {
		id, field string
		args      []string
		omit      []string
		tweak     func(rest map[string]any)
	}{
		{"cdn-metrics-summary", "cdnSummary", []string{"metrics", "summary", zone, "--minutes", "30"}, []string{"domain"}, nil},
		{"cdn-metrics-requests", "cdnRequests", []string{"metrics", "requests", zone, "--minutes", "30", "--interval", "600"}, windowKeys, nil},
		{"cdn-metrics-bandwidth-time", "cdnBandwidth", []string{"metrics", "bandwidth", zone, "--minutes", "30", "--interval", "600"}, windowKeys, nil},
		{"cdn-metrics-bandwidth-region", "cdnBandwidthByRegion", []string{"metrics", "bandwidth", zone, "--minutes", "30", "--group-by", "region"}, windowKeys, nil},
		{"cdn-metrics-cache", "cdnCache", []string{"metrics", "cache", zone, "--minutes", "30"}, noWindow, nil},
		{"cdn-metrics-status-codes", "cdnStatusCodes", []string{"metrics", "status-codes", zone, "--minutes", "30"}, windowKeys, nil},
		{"cdn-metrics-top-urls", "cdnTopUrls", []string{"metrics", "top-urls", zone, "--minutes", "30", "--limit", "4"}, windowKeys, nil},
		{"cdn-metrics-top-countries", "cdnTopCountries", []string{"metrics", "top-countries", zone, "--minutes", "30", "--limit", "4"}, windowKeys, func(rest map[string]any) {
			for _, row := range rest["data"].([]any) {
				m := row.(map[string]any)
				m["country_name"] = m["country_code"] // the REST handler fills country_name with the code
			}
		}},
		{"cdn-metrics-top-asn", "cdnTopAsns", []string{"metrics", "top-asn", zone, "--minutes", "30", "--limit", "4"}, windowKeys, nil},
		{"cdn-metrics-top-user-agents", "cdnTopUserAgents", []string{"metrics", "top-user-agents", zone, "--minutes", "30", "--limit", "4"}, windowKeys, nil},
		{"cdn-metrics-blocked", "cdnBlocked", []string{"metrics", "blocked", zone, "--minutes", "30"}, windowKeys, nil},
		{"cdn-metrics-pops", "cdnPops", []string{"metrics", "pops", zone, "--minutes", "30"}, windowKeys, nil},
		{"cdn-metrics-file-extensions", "cdnFileExtensions", []string{"metrics", "file-extensions", zone, "--minutes", "30", "--limit", "4"}, noWindow, nil},
		{"cdn-metrics-top-ja4", "cdnTopJa4", []string{"metrics", "top-ja4", zone, "--minutes", "30", "--limit", "4"}, windowKeys, nil},
		{"cdn-metrics-waf", "cdnWafSummary", []string{"metrics", "waf", zone, "--minutes", "30"}, nil, nil},
		{"cdn-metrics-waf-events", "cdnWafEvents", []string{"metrics", "waf-events", zone, "--minutes", "30", "--limit", "2"}, []string{"visitor_data_visible"}, nil},
		{"cdn-security-analytics", "cdnSecurityTop", []string{"security-top", zone, "--minutes", "30", "--by", "reason", "--limit", "20"}, []string{"domain", "visitor_data_visible"}, nil},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			fx := restfix.Load(t, c.id)
			out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{c.field: fx.GraphQL}, nil), append(c.args, "--json")...)
			if err != nil {
				t.Fatal(err)
			}
			gq := graphqlRequests(reqs)
			if len(gq) != 1 || len(reqs) != 1 {
				t.Fatalf("one GraphQL request and nothing else expected, got %d of %d", len(gq), len(reqs))
			}
			if gq[0].Vars()["zoneUuid"] != zone || gq[0].Vars()["minutes"] != 30.0 {
				t.Errorf("variables %v", gq[0].Vars())
			}
			want := fx.RestObject(t)
			for _, k := range c.omit {
				delete(want, k)
			}
			if c.tweak != nil {
				c.tweak(want)
			}
			restfix.Equal(t, c.id, out, want)
		})
	}
}

func TestEventsGiveTheRESTOutput(t *testing.T) {
	const zone = "3f0c9b1e-5a6d-4c7e-9f21-0a1b2c3d4e5f"
	fx := restfix.Load(t, "cdn-security-events")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityEvents": fx.GraphQL}, nil),
		"events", zone, "--minutes", "30", "--limit", "2", "--json")
	if err != nil {
		t.Fatal(err)
	}
	// One REST read (the rules of the zone, to name the rule of each event) and one GraphQL read.
	if len(reqs) != 2 || reqs[0].Method != http.MethodGet || reqs[0].Path != "/cdn/zones/"+zone+"/rules" || reqs[1].Path != "/graphql" {
		t.Fatalf("requests %+v", reqs)
	}
	want := fx.RestObject(t)
	// What the command prints is the events and the cursor of the page, as before.
	page := map[string]any{"events": want["events"], "next_cursor": want["next_cursor"]}
	for _, e := range page["events"].([]any) {
		e.(map[string]any)["rule_kind"] = "unknown" // an event with no rule name: see the contract test of gqlread
		delete(e.(map[string]any), "bot_score")     // no GraphQL field: see the contract test of gqlread
	}
	restfix.Equal(t, fx.ID, out, page)
}

func TestEventsSendTheirFilterToGraphQL(t *testing.T) {
	const rule = "aaaaaaaa-1111-4222-8333-444444444444"
	rules := `[{"uuid":"` + rule + `","name":"Block admin","rule_type":"deny"}]`
	_, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityEvents": `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":null,"visitorDataVisible":false}}}`},
		map[string]string{"/cdn/zones/z1/rules": rules}),
		"events", "z1", "--minutes", "1440", "--action", "monitored", "--country", "es", "--asn", "64500", "--path-prefix", "/admin",
		"--rule", rule, "--reason", "blocked_ip", "--status", "403", "--request-id", "r1")
	if err != nil {
		t.Fatal(err)
	}
	vars := cmdtest.Last(reqs).Vars()
	filter, _ := vars["filter"].(map[string]any)
	if vars["zoneUuid"] != "z1" || vars["minutes"] != 1440.0 || vars["limit"] != 50.0 {
		t.Fatalf("vars %v", vars)
	}
	if a, _ := filter["actions"].([]any); len(a) != 1 || a[0] != "monitored" {
		t.Fatalf("actions %v", filter)
	}
	if names, _ := filter["ruleNames"].([]any); len(names) != 4 || names[0] != "raaaaaaaa" {
		t.Fatalf("ruleNames %v", filter)
	}
	for k, v := range map[string]any{"country": "ES", "asn": 64500.0, "pathPrefix": "/admin", "reason": "blocked_ip", "status": 403.0, "requestId": "r1"} {
		if filter[k] != v {
			t.Errorf("filter %s = %v, want %v", k, filter[k], v)
		}
	}
	// A rule of another zone is a 404, as the REST route answered, and no events are read.
	_, reqs, err = cmdtest.RunR(t, NewCmd(), gqlResponder(nil, map[string]string{"/cdn/zones/z1/rules": `[]`}), "events", "z1", "--rule", rule)
	if err == nil || !strings.Contains(err.Error(), "Rule not found") || len(graphqlRequests(reqs)) != 0 {
		t.Fatalf("got %v", err)
	}
}

func TestSecurityTopByRuleNamesTheRule(t *testing.T) {
	const rule = "aaaaaaaa-1111-4222-8333-444444444444"
	out, _, err := cmdtest.RunR(t, NewCmd(), gqlResponder(
		map[string]string{"cdnSecurityTop": `{"data":{"cdnSecurityTop":[{"key":"raaaaaaaa","label":"raaaaaaaa","events":3,"blocked":3,"challenged":0,"monitored":0,"rateLimited":0}]}}`},
		map[string]string{"/cdn/zones/z1/rules": `[{"uuid":"` + rule + `","name":"Block admin","rule_type":"deny"}]`}),
		"security-top", "z1", "--by", "rule")
	if err != nil || !strings.Contains(out, "Block admin") {
		t.Fatalf("got %v %s", err, out)
	}
}

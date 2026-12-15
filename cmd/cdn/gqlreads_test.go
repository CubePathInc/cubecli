package cdn

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

// gqlResponder answers POST /graphql with the first answer whose root field the query selects, and every other
// request (the REST read that stays: the rule of `cdn events --rule`) with rest[path], a 404 when there is none.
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
		return http.StatusNotFound, `{"detail":"Not found"}`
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
		// by=rule: the label is the name of the rule (displayLabel), with no read of the zone's rules.
		{"cdn-security-analytics-rule", "cdnSecurityTop", []string{"security-top", zone, "--minutes", "30", "--by", "rule", "--limit", "20"}, []string{"domain", "visitor_data_visible"}, nil},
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
	// One GraphQL read: the rule of each event comes resolved (resolvedRule), the zone's rules are not read.
	if len(reqs) != 1 || reqs[0].Path != "/graphql" || !strings.Contains(reqs[0].Query(), "resolvedRule { kind uuid name type }") {
		t.Fatalf("requests %+v", reqs)
	}
	want := fx.RestObject(t)
	// What the command prints is the events and the cursor of the page, as before.
	restfix.Equal(t, fx.ID, out, map[string]any{"events": want["events"], "next_cursor": want["next_cursor"]})
}

func TestEventsSendTheirFilterToGraphQL(t *testing.T) {
	const rule = "aaaaaaaa-1111-4222-8333-444444444444"
	ruleBody := `{"uuid":"` + rule + `","name":"Block admin","rule_type":"firewall_ua","priority":100,"match_conditions":null,"action_config":{},"enabled":true,"expires_at":null,"created_at":null,"updated_at":null}`
	empty := map[string]string{"cdnSecurityEvents": `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":null,"visitorDataVisible":false}}}`}
	_, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(empty, map[string]string{"/cdn/zones/z1/rules/" + rule: ruleBody}),
		"events", "z1", "--minutes", "1440", "--action", "monitored", "--country", "es", "--asn", "64500", "--path-prefix", "/admin",
		"--rule", rule, "--reason", "blocked_ip", "--status", "403", "--request-id", "r1")
	if err != nil {
		t.Fatal(err)
	}
	// The rule is read once, by its uuid (a rule of any type, the WAF ones too), before the events.
	if len(reqs) != 2 || reqs[0].Method != http.MethodGet || reqs[0].Path != "/cdn/zones/z1/rules/"+rule || reqs[1].Path != "/graphql" {
		t.Fatalf("requests %+v", reqs)
	}
	vars := cmdtest.Last(reqs).Vars()
	filter, _ := vars["filter"].(map[string]any)
	if vars["zoneUuid"] != "z1" || vars["minutes"] != 1440.0 || vars["limit"] != 50.0 {
		t.Fatalf("vars %v", vars)
	}
	if a, _ := filter["actions"].([]any); len(a) != 1 || a[0] != "monitored" {
		t.Fatalf("actions %v", filter)
	}
	if names, _ := filter["ruleNames"].([]any); len(names) != 4 || names[0] != "raaaaaaaa" || names[3] != "raaaaaaaa111142228333444444444444_blk" {
		t.Fatalf("ruleNames %v", filter)
	}
	for k, v := range map[string]any{"country": "ES", "asn": 64500.0, "pathPrefix": "/admin", "reason": "blocked_ip", "status": 403.0, "requestId": "r1"} {
		if filter[k] != v {
			t.Errorf("filter %s = %v, want %v", k, filter[k], v)
		}
	}

	// --all reads the rule once, not once a page.
	gets := 0
	_, reqs, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		if r.Path != "/graphql" {
			gets++
			return http.StatusOK, ruleBody
		}
		if r.Vars()["after"] != nil {
			return http.StatusOK, `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":null,"visitorDataVisible":true}}}`
		}
		return http.StatusOK, `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":{"timestampMs":1795600800000,"requestId":"r1"},"visitorDataVisible":true}}}`
	}, "events", "z1", "--rule", rule, "--all")
	if err != nil || gets != 1 || len(graphqlRequests(reqs)) != 2 {
		t.Fatalf("--all: %d reads of the rule, %d pages, %v", gets, len(graphqlRequests(reqs)), err)
	}

	// A rule of another zone, or deleted, is the 404 of the REST route, and no events are read.
	_, reqs, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		if r.Path == "/cdn/zones/z1/rules/"+rule {
			return http.StatusNotFound, `{"detail":"Rule not found"}`
		}
		return http.StatusOK, empty["cdnSecurityEvents"]
	}, "events", "z1", "--rule", rule)
	if err == nil || !strings.Contains(err.Error(), "Rule not found") || len(reqs) != 1 || len(graphqlRequests(reqs)) != 0 {
		t.Fatalf("another zone: %v %+v", err, reqs)
	}
	// The REST route compared the uuid as written: the upper case spelling the database also finds is not the rule.
	_, reqs, err = cmdtest.RunR(t, NewCmd(), gqlResponder(empty, map[string]string{"/cdn/zones/z1/rules/" + strings.ToUpper(rule): ruleBody}),
		"events", "z1", "--rule", strings.ToUpper(rule))
	if err == nil || !strings.Contains(err.Error(), "Rule not found") || len(graphqlRequests(reqs)) != 0 {
		t.Fatalf("upper case: %v", err)
	}
	// Text no rule id can have is not found without a request: it never becomes another path.
	for _, bad := range []string{"../waf-rules", "a?b=c", "a b", "a%2Fb"} {
		_, reqs, err = cmdtest.RunR(t, NewCmd(), gqlResponder(empty, nil), "events", "z1", "--rule", bad)
		if err == nil || !strings.Contains(err.Error(), "Rule not found") || len(reqs) != 0 {
			t.Fatalf("%q: %v %+v", bad, err, reqs)
		}
	}
}

func TestSecurityTopByRuleNamesTheRule(t *testing.T) {
	out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(
		map[string]string{"cdnSecurityTop": `{"data":{"cdnSecurityTop":[{"key":"raaaaaaaa","label":"raaaaaaaa","displayLabel":"Block admin","events":3,"blocked":3,"challenged":0,"monitored":0,"rateLimited":0}]}}`}, nil),
		"security-top", "z1", "--by", "rule")
	if err != nil || !strings.Contains(out, "Block admin (raaaaaaaa)") {
		t.Fatalf("got %v %s", err, out)
	}
	// The name comes with the row: the zone's rules are not read.
	if len(reqs) != 1 || reqs[0].Path != "/graphql" || cmdtest.Last(reqs).Vars()["by"] != "RULE" {
		t.Fatalf("requests %+v", reqs)
	}
}

// What REST answered live on 2026-12-15 for a test zone of CubePath whose event comes from a WAF rule (firewall_ua: GET
// /waf-rules lists it, GET /rules does not), and which the reads over GraphQL printed as unknown and as the bare matcher
// (r0a8450df_blk) while the client named the rules itself from GET /rules. The address of the visitor and the host of the
// zone are documentation values here; the rest is as captured. The GraphQL answers are the rows of that log with the
// resolvedRule and displayLabel the schema of cubepath-graphql gives them.
const (
	liveZone          = "07c47b6d-451c-4462-b94c-e023bd3fce78"
	liveRule          = "0a8450df-5963-427c-a490-2f258b3f9f95"
	liveEventsREST    = `{"events":[{"timestamp":"2026-11-26T12:16:50.852Z","action":"blocked","reason":"blocked_ua","rule_kind":"customer","rule_uuid":"0a8450df-5963-427c-a490-2f258b3f9f95","rule_name":"ua-block","rule_type":"firewall_ua","status":500,"client_ip":"2001:db8::118","user_agent":"BadBot","ja4":null,"bot_score":null,"country":"ES","asn":26141,"asn_org":"CubePath","host":"cmp.example","method":"GET","path":"/","request_id":"2b661b79da149de6bb2679e397ebe7f6","pop":"BCN01-2"}],"next_cursor":null,"retention_days":30,"visitor_data_visible":true}`
	liveEventsGraphQL = `{"data":{"cdnSecurityEvents":{"events":[{"timestampMs":1795695410852,"clientIp":"2001:db8::118","country":"ES","asn":26141,"asnOrg":"CubePath","host":"cmp.example","method":"GET","path":"/","status":500,"userAgent":"BadBot","blockReason":"blocked_ua","rule":"r0a8450df_blk","requestId":"2b661b79da149de6bb2679e397ebe7f6","pop":"BCN01-2","ja4":"","wouldRule":"","wouldReason":"","botScore":null,"resolvedRule":{"kind":"customer","uuid":"0a8450df-5963-427c-a490-2f258b3f9f95","name":"ua-block","type":"firewall_ua"}}],"nextCursor":null,"visitorDataVisible":true}}}`
	liveTopREST       = `{"zone_uuid":"07c47b6d-451c-4462-b94c-e023bd3fce78","domain":"cmp.example","period_minutes":43200,"by":"rule","retention_days":30,"visitor_data_visible":true,"data":[{"key":"r2d413bf2","label":"test","events":67,"blocked":0,"challenged":67,"monitored":0,"rate_limited":0},{"key":"r0a8450df_blk","label":"ua-block","events":1,"blocked":1,"challenged":0,"monitored":0,"rate_limited":0}]}`
	liveTopGraphQL    = `{"data":{"cdnSecurityTop":[{"key":"r2d413bf2","label":"r2d413bf2","displayLabel":"test","events":67,"blocked":0,"challenged":67,"monitored":0,"rateLimited":0},{"key":"r0a8450df_blk","label":"r0a8450df_blk","displayLabel":"ua-block","events":1,"blocked":1,"challenged":0,"monitored":0,"rateLimited":0}]}}`
	// GET /cdn/zones/{z}/rules/{uuid} of that rule, from its row of GET /waf-rules: that route answers for any type.
	liveRuleREST = `{"uuid":"0a8450df-5963-427c-a490-2f258b3f9f95","name":"ua-block","rule_type":"firewall_ua","priority":100,"match_conditions":null,"action_config":{"block_patterns":["BadBot*"]},"enabled":true,"expires_at":null,"created_at":"2026-11-24T19:31:30","updated_at":null}`
)

func liveJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSecurityReadsNameTheWAFRulesAsRESTDidLive(t *testing.T) {
	rest := liveJSON(t, liveEventsREST)
	page := map[string]any{"events": rest["events"], "next_cursor": rest["next_cursor"]}
	t.Run("events", func(t *testing.T) {
		out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityEvents": liveEventsGraphQL}, nil),
			"events", liveZone, "--minutes", "43200", "--limit", "50", "--json")
		if err != nil || len(reqs) != 1 {
			t.Fatalf("%v %+v", err, reqs)
		}
		restfix.Equal(t, "live events", out, page)
	})
	t.Run("events --rule", func(t *testing.T) {
		out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityEvents": liveEventsGraphQL},
			map[string]string{"/cdn/zones/" + liveZone + "/rules/" + liveRule: liveRuleREST}),
			"events", liveZone, "--minutes", "43200", "--limit", "50", "--rule", liveRule, "--json")
		if err != nil {
			t.Fatal(err)
		}
		filter, _ := cmdtest.Last(reqs).Vars()["filter"].(map[string]any)
		if names, _ := filter["ruleNames"].([]any); len(names) != 4 || names[2] != "r0a8450df_blk" {
			t.Fatalf("ruleNames %v", filter)
		}
		restfix.Equal(t, "live events --rule", out, page)
	})
	t.Run("security-top --by rule", func(t *testing.T) {
		out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityTop": liveTopGraphQL}, nil),
			"security-top", liveZone, "--by", "rule", "--minutes", "43200", "--limit", "20", "--json")
		if err != nil || len(reqs) != 1 {
			t.Fatalf("%v %+v", err, reqs)
		}
		want := liveJSON(t, liveTopREST)
		delete(want, "domain")
		delete(want, "visitor_data_visible")
		restfix.Equal(t, "live security-top", out, want)
	})
}

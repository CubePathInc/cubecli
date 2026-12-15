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
	// Text no rule id can have never becomes another path: it is asked as a uuid no rule has, so the answer is the one
	// of the REST route, the 404 of the zone when there is no zone and else Rule not found in the account's language.
	const noRule = "/cdn/zones/z1/rules/00000000-0000-0000-0000-000000000000"
	for _, bad := range []string{"../waf-rules", "a?b=c", "a b", "a%2Fb"} {
		_, reqs, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
			if r.Path == noRule {
				return http.StatusNotFound, `{"detail":"Regla no encontrada"}`
			}
			return http.StatusOK, empty["cdnSecurityEvents"]
		}, "events", "z1", "--rule", bad)
		if err == nil || !strings.Contains(err.Error(), "Regla no encontrada") || len(reqs) != 1 || reqs[0].Path != noRule {
			t.Fatalf("%q: %v %+v", bad, err, reqs)
		}
	}
	_, reqs, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		return http.StatusNotFound, `{"detail":"CDN zone not found"}`
	}, "events", "z1", "--rule", "../waf-rules")
	if err == nil || !strings.Contains(err.Error(), "CDN zone not found") || len(graphqlRequests(reqs)) != 0 {
		t.Fatalf("no zone: %v %+v", err, reqs)
	}
	// Nor does a zone no zone id can be: that is the 404 of the zone, which the REST route answered first, without a
	// request.
	for _, bad := range []string{"x/../../../account", "z1?x=1", "z 1", ".."} {
		_, reqs, err = cmdtest.RunR(t, NewCmd(), gqlResponder(empty, nil), "events", bad, "--rule", rule)
		if err == nil || !strings.Contains(err.Error(), "CDN zone not found") || len(reqs) != 0 {
			t.Fatalf("zone %q: %v %+v", bad, err, reqs)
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

// What REST answered live on 2026-12-15 for the test zone of CubePath whose events come from the managed protections
// (bot protection in block and log mode, the allowed methods): the rule names of the platform in the events, the
// readable reasons of the ranking by reason and the protection names of the ranking by rule, none of them the key. The
// events are the first two of their page (with the cursor of that page) and the ranking is whole. As above, the visitor
// address and the host are documentation values and the GraphQL answers are those rows with the resolvedRule and
// displayLabel of the schema; label is the key, as the server gives it for these dimensions.
const (
	liveZ1Zone             = "4da09132-ca0f-4216-ae15-d54fc318b305"
	liveZ1MonitoredREST    = `{"events":[{"timestamp":"2026-12-13T14:58:25.680Z","action":"monitored","reason":"bot_js_score","rule_kind":"system","rule_uuid":null,"rule_name":"Bot protection: browser signals","rule_type":null,"status":501,"client_ip":"2001:db8::118","user_agent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36","ja4":"t13d1517h2_8daaf6152771_cb7bf5808d99","bot_score":1,"country":"ES","asn":26141,"asn_org":"CubePath","host":"waf-test.example","method":"GET","path":"/favicon.ico","request_id":"9899516605cec05600059d988198b768","pop":"BCN01-1"},{"timestamp":"2026-12-13T14:57:29.670Z","action":"monitored","reason":"bot_ja4_mismatch","rule_kind":"system","rule_uuid":null,"rule_name":"Bot protection: browser fingerprint mismatch","rule_type":null,"status":200,"client_ip":"2001:db8::118","user_agent":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.2 Safari/605.1.15","ja4":"t13d2914h2_723694b0fccc_067a5f92fbdb","bot_score":null,"country":"ES","asn":26141,"asn_org":"CubePath","host":"waf-test.example","method":"GET","path":"/calib/p2.html","request_id":"c29ff51d73476f282e9a2c33a9009ed1","pop":"BCN01-1"}],"next_cursor":"eyJ0IjoxNzk3MTczNzUxMjA3LCJpIjoiMWY0YmE5NDdlYzkyZGYxNDk0YjBmYWIxMTdlNDQxYTkifQ","retention_days":30,"visitor_data_visible":true}`
	liveZ1MonitoredGraphQL = `{"data":{"cdnSecurityEvents":{"events":[{"timestampMs":1797173905680,"clientIp":"2001:db8::118","country":"ES","asn":26141,"asnOrg":"CubePath","host":"waf-test.example","method":"GET","path":"/favicon.ico","status":501,"userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36","blockReason":"","rule":"","requestId":"9899516605cec05600059d988198b768","pop":"BCN01-1","ja4":"t13d1517h2_8daaf6152771_cb7bf5808d99","wouldRule":"bf_js","wouldReason":"bot_js_score","botScore":1,"resolvedRule":{"kind":"system","uuid":null,"name":"Bot protection: browser signals","type":null}},{"timestampMs":1797173849670,"clientIp":"2001:db8::118","country":"ES","asn":26141,"asnOrg":"CubePath","host":"waf-test.example","method":"GET","path":"/calib/p2.html","status":200,"userAgent":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.2 Safari/605.1.15","blockReason":"","rule":"","requestId":"c29ff51d73476f282e9a2c33a9009ed1","pop":"BCN01-1","ja4":"t13d2914h2_723694b0fccc_067a5f92fbdb","wouldRule":"bf_ja4","wouldReason":"bot_ja4_mismatch","botScore":null,"resolvedRule":{"kind":"system","uuid":null,"name":"Bot protection: browser fingerprint mismatch","type":null}}],"nextCursor":{"timestampMs":1797173751207,"requestId":"1f4ba947ec92df1494b0fab117e441a9"},"visitorDataVisible":true}}}`
	liveZ1BlockedREST      = `{"events":[{"timestamp":"2026-12-09T12:26:06.327Z","action":"blocked","reason":"invalid_method","rule_kind":"system","rule_uuid":null,"rule_name":null,"rule_type":null,"status":405,"client_ip":"2001:db8::118","user_agent":"curl/8.14.1","ja4":"t13d3013h2_1d37bd780c83_8537cf56674e","bot_score":null,"country":"ES","asn":26141,"asn_org":"CubePath","host":"waf-test.example","method":"POST","path":"/index.html","request_id":"acd679da464028850741a213b3bcf926","pop":"BCN01-1"},{"timestamp":"2026-12-09T12:23:23.457Z","action":"blocked","reason":"bot_fake_crawler","rule_kind":"system","rule_uuid":null,"rule_name":"Bot protection: fake search crawler","rule_type":null,"status":403,"client_ip":"2001:db8::118","user_agent":"Mozilla/5.0 AppleWebKit/537.36 (compatible; GPTBot/1.1; +https://openai.com/gptbot)","ja4":"t13d3013h2_1d37bd780c83_8537cf56674e","bot_score":null,"country":"ES","asn":26141,"asn_org":"CubePath","host":"waf-test.example","method":"GET","path":"/","request_id":"96b572fceac4c311ef49ef30051daf4a","pop":"BCN01-1"}],"next_cursor":null,"retention_days":30,"visitor_data_visible":true}`
	liveZ1BlockedGraphQL   = `{"data":{"cdnSecurityEvents":{"events":[{"timestampMs":1796819166327,"clientIp":"2001:db8::118","country":"ES","asn":26141,"asnOrg":"CubePath","host":"waf-test.example","method":"POST","path":"/index.html","status":405,"userAgent":"curl/8.14.1","blockReason":"invalid_method","rule":"allow_methods","requestId":"acd679da464028850741a213b3bcf926","pop":"BCN01-1","ja4":"t13d3013h2_1d37bd780c83_8537cf56674e","wouldRule":"","wouldReason":"","botScore":null,"resolvedRule":{"kind":"system","uuid":null,"name":null,"type":null}},{"timestampMs":1796819003457,"clientIp":"2001:db8::118","country":"ES","asn":26141,"asnOrg":"CubePath","host":"waf-test.example","method":"GET","path":"/","status":403,"userAgent":"Mozilla/5.0 AppleWebKit/537.36 (compatible; GPTBot/1.1; +https://openai.com/gptbot)","blockReason":"bot_fake_crawler","rule":"bf_fake","requestId":"96b572fceac4c311ef49ef30051daf4a","pop":"BCN01-1","ja4":"t13d3013h2_1d37bd780c83_8537cf56674e","wouldRule":"","wouldReason":"","botScore":null,"resolvedRule":{"kind":"system","uuid":null,"name":"Bot protection: fake search crawler","type":null}}],"nextCursor":null,"visitorDataVisible":true}}}`
	liveZ1TopReasonREST    = `{"zone_uuid":"4da09132-ca0f-4216-ae15-d54fc318b305","domain":"waf-test.example","period_minutes":10080,"by":"reason","retention_days":30,"visitor_data_visible":true,"data":[{"key":"bot_js_score","label":"Browser signals scored low","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rate_limited":0},{"key":"bot_tool_ua","label":"bot_tool_ua","events":396,"blocked":26,"challenged":0,"monitored":370,"rate_limited":0},{"key":"bot_no_score","label":"No browser signals after several pages","events":310,"blocked":0,"challenged":0,"monitored":310,"rate_limited":0},{"key":"bot_no_client_hints","label":"bot_no_client_hints","events":79,"blocked":9,"challenged":0,"monitored":70,"rate_limited":0},{"key":"js_challenge","label":"js_challenge","events":23,"blocked":0,"challenged":23,"monitored":0,"rate_limited":0},{"key":"bot_no_accept_language","label":"bot_no_accept_language","events":20,"blocked":20,"challenged":0,"monitored":0,"rate_limited":0},{"key":"bot_fake_crawler","label":"bot_fake_crawler","events":5,"blocked":3,"challenged":0,"monitored":2,"rate_limited":0},{"key":"bot_ja4_mismatch","label":"Browser fingerprint does not match its User-Agent","events":3,"blocked":0,"challenged":0,"monitored":3,"rate_limited":0},{"key":"invalid_method","label":"invalid_method","events":3,"blocked":3,"challenged":0,"monitored":0,"rate_limited":0}]}`
	liveZ1TopReasonGraphQL = `{"data":{"cdnSecurityTop":[{"key":"bot_js_score","label":"bot_js_score","displayLabel":"Browser signals scored low","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rateLimited":0},{"key":"bot_tool_ua","label":"bot_tool_ua","displayLabel":"bot_tool_ua","events":396,"blocked":26,"challenged":0,"monitored":370,"rateLimited":0},{"key":"bot_no_score","label":"bot_no_score","displayLabel":"No browser signals after several pages","events":310,"blocked":0,"challenged":0,"monitored":310,"rateLimited":0},{"key":"bot_no_client_hints","label":"bot_no_client_hints","displayLabel":"bot_no_client_hints","events":79,"blocked":9,"challenged":0,"monitored":70,"rateLimited":0},{"key":"js_challenge","label":"js_challenge","displayLabel":"js_challenge","events":23,"blocked":0,"challenged":23,"monitored":0,"rateLimited":0},{"key":"bot_no_accept_language","label":"bot_no_accept_language","displayLabel":"bot_no_accept_language","events":20,"blocked":20,"challenged":0,"monitored":0,"rateLimited":0},{"key":"bot_fake_crawler","label":"bot_fake_crawler","displayLabel":"bot_fake_crawler","events":5,"blocked":3,"challenged":0,"monitored":2,"rateLimited":0},{"key":"bot_ja4_mismatch","label":"bot_ja4_mismatch","displayLabel":"Browser fingerprint does not match its User-Agent","events":3,"blocked":0,"challenged":0,"monitored":3,"rateLimited":0},{"key":"invalid_method","label":"invalid_method","displayLabel":"invalid_method","events":3,"blocked":3,"challenged":0,"monitored":0,"rateLimited":0}]}}`
	liveZ1TopRuleREST      = `{"zone_uuid":"4da09132-ca0f-4216-ae15-d54fc318b305","domain":"waf-test.example","period_minutes":10080,"by":"rule","retention_days":30,"visitor_data_visible":true,"data":[{"key":"bf_js","label":"Bot protection: browser signals","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rate_limited":0},{"key":"bf_tool","label":"Bot protection: known scripting tool","events":408,"blocked":26,"challenged":12,"monitored":370,"rate_limited":0},{"key":"bf_nojs","label":"Bot protection: no browser signals","events":312,"blocked":0,"challenged":2,"monitored":310,"rate_limited":0},{"key":"bf_chr","label":"Bot protection: browser without client hints","events":81,"blocked":9,"challenged":2,"monitored":70,"rate_limited":0},{"key":"bf_nav","label":"Bot protection: browser without Accept-Language","events":20,"blocked":20,"challenged":0,"monitored":0,"rate_limited":0},{"key":"bf_ja4","label":"Bot protection: browser fingerprint mismatch","events":8,"blocked":0,"challenged":5,"monitored":3,"rate_limited":0},{"key":"bf_fake","label":"Bot protection: fake search crawler","events":7,"blocked":3,"challenged":2,"monitored":2,"rate_limited":0},{"key":"allow_methods","label":"allow_methods","events":3,"blocked":3,"challenged":0,"monitored":0,"rate_limited":0}]}`
	liveZ1TopRuleGraphQL   = `{"data":{"cdnSecurityTop":[{"key":"bf_js","label":"bf_js","displayLabel":"Bot protection: browser signals","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rateLimited":0},{"key":"bf_tool","label":"bf_tool","displayLabel":"Bot protection: known scripting tool","events":408,"blocked":26,"challenged":12,"monitored":370,"rateLimited":0},{"key":"bf_nojs","label":"bf_nojs","displayLabel":"Bot protection: no browser signals","events":312,"blocked":0,"challenged":2,"monitored":310,"rateLimited":0},{"key":"bf_chr","label":"bf_chr","displayLabel":"Bot protection: browser without client hints","events":81,"blocked":9,"challenged":2,"monitored":70,"rateLimited":0},{"key":"bf_nav","label":"bf_nav","displayLabel":"Bot protection: browser without Accept-Language","events":20,"blocked":20,"challenged":0,"monitored":0,"rateLimited":0},{"key":"bf_ja4","label":"bf_ja4","displayLabel":"Bot protection: browser fingerprint mismatch","events":8,"blocked":0,"challenged":5,"monitored":3,"rateLimited":0},{"key":"bf_fake","label":"bf_fake","displayLabel":"Bot protection: fake search crawler","events":7,"blocked":3,"challenged":2,"monitored":2,"rateLimited":0},{"key":"allow_methods","label":"allow_methods","displayLabel":"allow_methods","events":3,"blocked":3,"challenged":0,"monitored":0,"rateLimited":0}]}}`
)

func TestSecurityReadsNameTheManagedProtectionsAsRESTDidLive(t *testing.T) {
	events := func(t *testing.T, rest, gql string, args ...string) {
		t.Helper()
		out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityEvents": gql}, nil),
			append([]string{"events", liveZ1Zone, "--minutes", "10080", "--json"}, args...)...)
		if err != nil || len(reqs) != 1 {
			t.Fatalf("%v %+v", err, reqs)
		}
		page := liveJSON(t, rest)
		restfix.Equal(t, "live events", out, map[string]any{"events": page["events"], "next_cursor": page["next_cursor"]})
	}
	// Monitored: the reason and the rule are what the protection would have done (wouldReason, the would rule).
	t.Run("events --action monitored", func(t *testing.T) {
		events(t, liveZ1MonitoredREST, liveZ1MonitoredGraphQL, "--action", "monitored")
	})
	// A protection with a name, and one without (allow_methods: system, rule_name null).
	t.Run("events", func(t *testing.T) { events(t, liveZ1BlockedREST, liveZ1BlockedGraphQL) })
	for _, c := range []struct{ by, rest, gql string }{
		{"reason", liveZ1TopReasonREST, liveZ1TopReasonGraphQL},
		{"rule", liveZ1TopRuleREST, liveZ1TopRuleGraphQL},
	} {
		t.Run("security-top --by "+c.by, func(t *testing.T) {
			out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnSecurityTop": c.gql}, nil),
				"security-top", liveZ1Zone, "--by", c.by, "--minutes", "10080", "--limit", "20", "--json")
			if err != nil || len(reqs) != 1 {
				t.Fatalf("%v %+v", err, reqs)
			}
			want := liveJSON(t, c.rest)
			delete(want, "domain")
			delete(want, "visitor_data_visible")
			restfix.Equal(t, "live security-top --by "+c.by, out, want)
		})
	}
}

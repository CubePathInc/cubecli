package cdn

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/gqlread"
)

func TestEventsQueryAndOutput(t *testing.T) {
	out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{
		"cdnSecurityEvents": `{"data":{"cdnSecurityEvents":{"events":[{"timestampMs":1795600800000,"clientIp":null,"country":"ES","asn":1,"asnOrg":"x","host":"a.example.com","method":"GET","path":"/x","status":403,"userAgent":null,"blockReason":"blocked_ip","rule":"","requestId":"r1","pop":"BCN","ja4":null,"wouldRule":"","wouldReason":"","resolvedRule":{"kind":"unknown","uuid":null,"name":null,"type":null}}],"nextCursor":{"timestampMs":1795600800000,"requestId":"r1"},"visitorDataVisible":false}}}`,
	}, nil), "events", "z1", "--minutes", "1440", "--action", "blocked", "--country", "es", "--asn", "64500", "--path-prefix", "/admin")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	filter, _ := r.Vars()["filter"].(map[string]any)
	if r.Method != http.MethodPost || r.Path != "/graphql" || r.Vars()["minutes"] != 1440.0 || r.Vars()["limit"] != 50.0 ||
		filter["country"] != "ES" || filter["asn"] != 64500.0 || filter["pathPrefix"] != "/admin" {
		t.Fatalf("got %s %s", r.Path, r.Raw)
	}
	cursor := gqlread.EncodeCursor(1795600800000, "r1")
	if !strings.Contains(out, "blocked_ip") || !strings.Contains(out, "2026-11-25T10:00:00.000Z") || !strings.Contains(out, "--cursor "+cursor) {
		t.Fatalf("got %s", out)
	}
}

func TestEventsAllFollowsTheCursor(t *testing.T) {
	cursor := gqlread.EncodeCursor(1795600800000, "r1")
	calls := 0
	_, reqs, err := cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		if r.Path != "/graphql" {
			return 200, `[]`
		}
		calls++
		if r.Vars()["after"] != nil {
			return 200, `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":null,"visitorDataVisible":true}}}`
		}
		return 200, `{"data":{"cdnSecurityEvents":{"events":[],"nextCursor":{"timestampMs":1795600800000,"requestId":"r1"},"visitorDataVisible":true}}}`
	}, "events", "z1", "--all")
	if err != nil || calls != 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	after, _ := cmdtest.Last(reqs).Vars()["after"].(map[string]any)
	if after["timestampMs"] != 1795600800000.0 || after["requestId"] != "r1" {
		t.Fatalf("the second page must continue from the cursor %s, got %v", cursor, after)
	}
}

func TestEventsRejectsBadFlags(t *testing.T) {
	for _, args := range [][]string{{"events", "z1", "--action", "nope"}, {"events", "z1", "--minutes", "0"}, {"events", "z1", "--limit", "500"}} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v", args, err)
		}
	}
}

func TestZoneUpdateManagedWaf(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "zone", "update", "z1", "--waf-mode", "log", "--waf-level", "2", "--waf-exclude-rule-ids", "942100,941100", "--waf-exclude-categories", "")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	waf, _ := r.Obj()["managed_waf"].(map[string]interface{})
	ids, _ := waf["exclude_rule_ids"].([]interface{})
	cats, _ := waf["exclude_categories"].([]interface{})
	if r.Method != http.MethodPatch || r.Path != "/cdn/zones/z1" || waf["mode"] != "log" || waf["level"] != 2.0 || len(ids) != 2 || cats == nil || len(cats) != 0 {
		t.Fatalf("got %s %s", r.Method, r.Raw)
	}
	// mode block carries the threshold.
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "zone", "update", "z1", "--waf-mode", "block", "--waf-threshold", "7")
	if err != nil {
		t.Fatal(err)
	}
	r = cmdtest.Last(reqs)
	waf, _ = r.Obj()["managed_waf"].(map[string]interface{})
	if waf["mode"] != "block" || waf["threshold"] != 7.0 {
		t.Fatalf("block: got %s", r.Raw)
	}
	// An empty value clears the list of rule ids, as the help says.
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "zone", "update", "z1", "--waf-exclude-rule-ids", "")
	if err != nil {
		t.Fatal(err)
	}
	r = cmdtest.Last(reqs)
	waf, _ = r.Obj()["managed_waf"].(map[string]interface{})
	ids, ok := waf["exclude_rule_ids"].([]interface{})
	if !ok || len(ids) != 0 || len(waf) != 1 {
		t.Fatalf("clearing the ids: got %s", r.Raw)
	}
	for _, args := range [][]string{
		{"zone", "update", "z1", "--waf-exclude-rule-ids", "abc"},
		{"zone", "update", "z1", "--waf-mode", "deny"},
		{"zone", "update", "z1", "--waf-threshold", "0"},
		{"zone", "update", "z1", "--waf-threshold", "101"},
		{"zone", "update", "z1", "--waf-level", "3"},
		{"zone", "update", "z1", "--waf-exclude-rule-ids", "0"},
		{"zone", "update", "z1", "--waf-exclude-rule-ids", "5,5"},
		{"zone", "update", "z1", "--waf-exclude-categories", "SQLi"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v", args, err)
		}
	}
}

func TestMetricsWaf(t *testing.T) {
	out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{
		"cdnWafSummary": `{"data":{"summary":{"evaluated":10,"flagged":2,"wouldBlock":1,"blocked":0,"skipped":0,"ruleset":"core@2026.11-1","notes":[]},"rules":[{"ruleId":"942100","category":"sqli","description":null,"hits":2}],"paths":[],"countries":[]}}`,
	}, nil), "metrics", "waf", "z1", "--minutes", "120")
	if err != nil {
		t.Fatal(err)
	}
	if v := cmdtest.Last(reqs).Vars(); v["zoneUuid"] != "z1" || v["minutes"] != 120.0 || !strings.Contains(out, "942100") {
		t.Fatalf("got %v %s", v, out)
	}
}

func TestMetricsWafEventsFilters(t *testing.T) {
	_, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{"cdnWafEvents": `{"data":{"cdnWafEvents":[]}}`}, nil),
		"metrics", "waf-events", "z1", "--minutes", "30", "--limit", "5", "--min-score", "5", "--rule-id", "942100")
	v := cmdtest.Last(reqs).Vars()
	if err != nil || v["minScore"] != 5.0 || v["ruleId"] != "942100" || v["limit"] != 5.0 {
		t.Fatalf("got %v %v", err, v)
	}
}

// SEC-F11-03: what a visitor sends (path, User-Agent, referer, rule) must not reach the terminal as an escape sequence.
func TestTablesEscapeVisitorText(t *testing.T) {
	const evil = `/\u001b]0;pwned\u0007\u001b[2J`
	answers := map[string]string{
		"cdnTopUrls":        `{"data":{"cdnTopUrls":[{"url":"` + evil + `","requests":1,"bandwidth":2}]}}`,
		"cdnTopUserAgents":  `{"data":{"cdnTopUserAgents":[{"userAgent":"` + evil + `","requests":1}]}}`,
		"cdnTopJa4":         `{"data":{"cdnTopJa4":[{"ja4":"x","requests":1,"userAgent":"` + evil + `"}]}}`,
		"cdnSecurityTop":    `{"data":{"cdnSecurityTop":[{"key":"` + evil + `","label":"` + evil + `","displayLabel":"` + evil + `x","events":3,"blocked":3,"challenged":0,"monitored":0,"rateLimited":0}]}}`,
		"cdnWafEvents":      `{"data":{"cdnWafEvents":[{"timestampMs":1795600800000,"host":"a.example.com","method":"GET","path":"` + evil + `","status":403,"country":"ES","asn":1,"clientIp":null,"score":9,"wouldBlock":true,"ruleIds":["` + evil + `"],"ruleset":"x","requestId":"r","pop":"BCN"}]}}`,
		"cdnSecurityEvents": `{"data":{"cdnSecurityEvents":{"events":[{"timestampMs":1795600800000,"clientIp":null,"country":"ES","asn":1,"asnOrg":"x","host":"a.example.com","method":"GET","path":"` + evil + `","status":403,"userAgent":null,"blockReason":"blocked_ip","rule":"","requestId":"r1","pop":"BCN","ja4":null,"wouldRule":"","wouldReason":"","resolvedRule":{"kind":"customer","uuid":"u","name":"` + evil + `","type":"firewall_ua"}}],"nextCursor":null,"visitorDataVisible":true}}}`,
	}
	for _, args := range [][]string{
		{"metrics", "top-urls", "z1"}, {"metrics", "top-user-agents", "z1"}, {"metrics", "top-ja4", "z1"},
		{"security-top", "z1", "--by", "path"}, {"security-top", "z1", "--by", "rule"}, {"metrics", "waf-events", "z1"}, {"events", "z1"},
	} {
		out, _, err := cmdtest.RunR(t, NewCmd(), gqlResponder(answers, nil), args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 0x07) {
			t.Fatalf("%v printed a control character: %q", args, out)
		}
	}
}

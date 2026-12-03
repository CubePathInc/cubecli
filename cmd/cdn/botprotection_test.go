package cdn

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func TestBotProtectionPatchesTheZone(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"bot_protection":{"mode":"challenge","ai_crawlers":"block","available":true}}`
	}, "bot-protection", "z1", "--mode", "challenge", "--ai-crawlers", "block")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	bp, _ := r.Obj()["bot_protection"].(map[string]interface{})
	if r.Method != http.MethodPatch || r.Path != "/cdn/zones/z1" || len(r.Obj()) != 1 || bp["mode"] != "challenge" || bp["ai_crawlers"] != "block" || len(bp) != 2 {
		t.Fatalf("got %s %s %s", r.Method, r.Path, r.Raw)
	}
	if !strings.Contains(out, "challenge") || !strings.Contains(out, "block") {
		t.Fatalf("got %s", out)
	}
}

func TestBotProtectionSendsOnlyTheFlagsGiven(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "bot-protection", "z1", "--ai-crawlers", "allow")
	if err != nil {
		t.Fatal(err)
	}
	bp, _ := cmdtest.Last(reqs).Obj()["bot_protection"].(map[string]interface{})
	if _, has := bp["mode"]; has || bp["ai_crawlers"] != "allow" {
		t.Fatalf("got %s", cmdtest.Last(reqs).Raw)
	}
}

func TestBotProtectionRejectsBadFlags(t *testing.T) {
	for _, args := range [][]string{
		{"bot-protection", "z1"},
		{"bot-protection", "z1", "--mode", "high"},
		{"bot-protection", "z1", "--ai-crawlers", "maybe"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v", args, err)
		}
	}
}

func TestSecurityLevelPatchesTheZone(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"security":{"level":"medium","level_effective":"under_attack"}}`
	}, "security-level", "z1", "--level", "medium")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	sec, _ := r.Obj()["security"].(map[string]interface{})
	if r.Method != http.MethodPatch || r.Path != "/cdn/zones/z1" || sec["level"] != "medium" || len(sec) != 1 {
		t.Fatalf("got %s %s %s", r.Method, r.Path, r.Raw)
	}
	if !strings.Contains(out, "medium") || !strings.Contains(out, "under_attack") {
		t.Fatalf("got %s", out)
	}
}

func TestSecurityLevelRejectsBadLevels(t *testing.T) {
	for _, args := range [][]string{
		{"security-level", "z1"},
		{"security-level", "z1", "--level", "under_attack"},
		{"security-level", "z1", "--level", "paranoid"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v", args, err)
		}
	}
}

func TestSecurityTopQueryAndOutput(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"data":[{"key":"bot_tool_ua","label":"Bot protection","events":10,"blocked":6,"challenged":2,"monitored":1,"rate_limited":1}]}`
	}, "security-top", "z1", "--by", "reason", "--minutes", "1440", "--limit", "5")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	for _, want := range []string{"by=reason", "minutes=1440", "limit=5"} {
		if r.Method != http.MethodGet || !strings.HasPrefix(r.Path, "/cdn/zones/z1/security-analytics?") || !strings.Contains(r.Path, want) {
			t.Fatalf("missing %s in %s", want, r.Path)
		}
	}
	if !strings.Contains(out, "bot_tool_ua") {
		t.Fatalf("got %s", out)
	}
}

func TestSecurityTopRejectsBadFlags(t *testing.T) {
	for _, args := range [][]string{
		{"security-top", "z1", "--by", "color"},
		{"security-top", "z1", "--minutes", "0"},
		{"security-top", "z1", "--limit", "101"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v", args, err)
		}
	}
	for _, by := range securityTopBy {
		if _, _, err := cmdtest.Run(t, NewCmd(), nil, "security-top", "z1", "--by", by); err != nil {
			t.Fatalf("%s: %v", by, err)
		}
	}
}

func TestEventsAcceptsMonitored(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"events":[],"next_cursor":null}`
	}, "events", "z1", "--action", "monitored")
	if err != nil || !strings.Contains(cmdtest.Last(reqs).Path, "action=monitored") {
		t.Fatalf("got %v", err)
	}
}

func TestWAFCreateHelpDocumentsTheNewFields(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), nil, "waf", "create", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"action": "challenge"`, `"ja4"`, "count_status", "mitigation_timeout", "under_attack, managed_waf, rate_limit, bot_protection and", "reputation"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help misses %q", want)
		}
	}
}

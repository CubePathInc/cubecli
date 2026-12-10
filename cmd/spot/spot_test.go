package spot

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

const (
	ruleUUID = "7a1d3c52-1111-4222-8333-444455556666"
	destUUID = "0b0e3c1c-6d2a-4f6c-8f5e-3f2c1d9a7b10"
)

const ruleJSON = `{"uuid":"` + ruleUUID + `","name":"failover","destination_uuid":"` + destUUID + `","destination_name":"Main hook",
"events":["vps.spot.interruption_notice","vps.spot.interrupted"],"project_id":null,"enabled":true,"created_at":"2026-12-10T10:00:00Z","updated_at":null}`

func fakeAPI(method, path string) (int, string) {
	switch {
	case method == http.MethodGet && strings.HasPrefix(path, "/spot/interruptions"):
		return 200, `{"interruptions":[{"id":"6f1c2a0e","vps_id":12345,"vps_name":"worker-7","plan_name":"gp.small.spot","location":"us-mia-1","project_id":7,"kubernetes":null,"action":"delete","state":"completed","notice_at":"2026-12-10T10:00:00Z","action_at":"2026-12-10T10:02:00Z","hard_stop_at":"2026-12-10T10:02:30Z","completed_at":"2026-12-10T10:02:10Z"}],"next_before":"2026-12-10T10:00:00Z"}`
	case method == http.MethodGet && strings.HasPrefix(path, "/spot/capacity"):
		return 200, `{"generated_at":"2026-12-10T10:00:00Z","window_days":30,"plans":[{"plan_name":"gp.small.spot","location":"us-mia-1","available":true,"interruptions_30d":3,"instance_months_30d":412.5,"interruption_rate_30d":0.0073,"interruption_band":"<5%"}]}`
	case path == "/spot/event-rules" && method == http.MethodGet:
		return 200, "[" + ruleJSON + "]"
	case path == "/spot/event-rules" && method == http.MethodPost:
		return 201, ruleJSON
	case strings.HasPrefix(path, "/spot/event-rules/") && method == http.MethodPut:
		return 200, ruleJSON
	case strings.HasPrefix(path, "/spot/event-rules/") && method == http.MethodDelete:
		return 200, `{"detail":"Spot event rule deleted."}`
	case path == "/object-storage/event-destinations":
		return 200, `[{"uuid":"` + destUUID + `","name":"Main hook"}]`
	}
	return 404, `{"detail":"nope"}`
}

func run(t *testing.T, args ...string) (string, []cmdtest.Request, error) {
	t.Helper()
	return cmdtest.Run(t, NewCmd(), fakeAPI, args...)
}

func TestInterruptionsQuery(t *testing.T) {
	out, reqs, err := run(t, "interruptions", "--state", "notified", "--project", "7", "--vps", "12345",
		"--since", "2026-12-01T00:00:00Z", "--limit", "25")
	if err != nil {
		t.Fatal(err)
	}
	want := "/spot/interruptions?limit=25&project_id=7&since=2026-12-01T00%3A00%3A00Z&state=notified&vps_id=12345"
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != want {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if !strings.Contains(out, "worker-7") || !strings.Contains(out, "--before 2026-12-10T10:00:00Z") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestInterruptionsRejectsBadFlagsWithoutCalling(t *testing.T) {
	for _, args := range [][]string{
		{"interruptions", "--state", "failed"},
		{"interruptions", "--state", "other"},
		{"interruptions", "--limit", "500"},
		{"interruptions", "--limit", "0"},
		{"interruptions", "--since", "2026-12-01T00:00:00"},
		{"interruptions", "--since", "2026-12-01"},
		{"interruptions", "--since", "yesterday"},
		{"interruptions", "--before", "10/12/2026"},
	} {
		_, reqs, err := run(t, args...)
		if err == nil || len(reqs) != 0 {
			t.Fatalf("%v: err %v, %d requests", args, err, len(reqs))
		}
	}
}

func TestInterruptionsNoFilters(t *testing.T) {
	_, reqs, err := run(t, "interruptions")
	if err != nil {
		t.Fatal(err)
	}
	if p := cmdtest.Last(reqs).Path; p != "/spot/interruptions" {
		t.Fatalf("path %s", p)
	}
}

func TestInterruptionsJSONIsTheRawBody(t *testing.T) {
	out, _, err := run(t, "--json", "interruptions")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"next_before"`) || !strings.Contains(out, `"completed_at"`) {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestCapacity(t *testing.T) {
	out, reqs, err := run(t, "capacity", "--location", "us-mia-1", "--plan", "gp.small.spot")
	if err != nil {
		t.Fatal(err)
	}
	if p := cmdtest.Last(reqs).Path; p != "/spot/capacity?location=us-mia-1&plan_name=gp.small.spot" {
		t.Fatalf("path %s", p)
	}
	if !strings.Contains(out, "<5%") || !strings.Contains(out, "0.73%") || !strings.Contains(out, "yes") {
		t.Fatalf("stdout:\n%s", out)
	}
	_, reqs, err = run(t, "capacity")
	if err != nil || cmdtest.Last(reqs).Path != "/spot/capacity" {
		t.Fatalf("err %v reqs %v", err, reqs)
	}
}

func TestRulesList(t *testing.T) {
	out, reqs, err := run(t, "rules", "list")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/spot/event-rules" {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(out, "failover") || !strings.Contains(out, "notice,interrupted") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestRulesCreateTranslatesAliasesAndSendsOrgWideRule(t *testing.T) {
	_, reqs, err := run(t, "rules", "create", "--name", "failover", "--destination", destUUID, "--events", "notice,interrupted,risk,cancelled")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/spot/event-rules" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	want := map[string]interface{}{
		"name":             "failover",
		"destination_uuid": destUUID,
		"events": []interface{}{"vps.spot.interruption_notice", "vps.spot.interrupted",
			"vps.spot.interruption_risk", "vps.spot.interruption_cancelled"},
		"enabled":    true,
		"project_id": nil,
	}
	if !reflect.DeepEqual(r.Body, want) {
		t.Fatalf("body %v", r.Body)
	}
}

func TestRulesCreateProjectDisabledDestinationByName(t *testing.T) {
	_, reqs, err := run(t, "rules", "create", "--name", "x", "--destination", "Main hook", "--events", "vps.spot.interrupted,interrupted",
		"--project", "7", "--disabled")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if b["destination_uuid"] != destUUID || b["enabled"] != false || b["project_id"] != float64(7) {
		t.Fatalf("body %v", b)
	}
	if !reflect.DeepEqual(b["events"], []interface{}{"vps.spot.interrupted"}) {
		t.Fatalf("events %v", b["events"])
	}
}

func TestRulesCreateRejectsUnknownEvent(t *testing.T) {
	_, reqs, err := run(t, "rules", "create", "--name", "x", "--destination", destUUID, "--events", "notice,boom")
	if err == nil || !strings.Contains(err.Error(), "unknown event") || len(reqs) != 0 {
		t.Fatalf("err %v reqs %d", err, len(reqs))
	}
}

func TestRulesUpdateAndDeleteByNameOrUUID(t *testing.T) {
	base := "/spot/event-rules/" + ruleUUID
	_, reqs, err := run(t, "rules", "update", "failover", "--events", "risk", "--disable", "--name", "renamed")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPut || r.Path != base {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	want := map[string]interface{}{"name": "renamed", "events": []interface{}{"vps.spot.interruption_risk"}, "enabled": false}
	if !reflect.DeepEqual(r.Body, want) {
		t.Fatalf("body %v", r.Body)
	}

	_, reqs, err = run(t, "rules", "delete", ruleUUID, "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != base || len(reqs) != 1 {
		t.Fatalf("got %v", reqs)
	}
	_, reqs, err = run(t, "rules", "delete", "failover", "--force")
	if err != nil || cmdtest.Last(reqs).Path != base {
		t.Fatalf("err %v reqs %v", err, reqs)
	}
}

func TestRulesUpdateNeedsAChange(t *testing.T) {
	_, reqs, err := run(t, "rules", "update", "failover")
	if err == nil || len(reqs) != 0 {
		t.Fatalf("err %v reqs %d", err, len(reqs))
	}
	if _, _, err := run(t, "rules", "update", "failover", "--enable", "--disable"); err == nil {
		t.Fatal("expected an error for --enable with --disable")
	}
}

func TestRulesUnknownNameSendsNothingToDelete(t *testing.T) {
	_, reqs, err := run(t, "rules", "delete", "ghost", "--force")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err %v", err)
	}
	for _, r := range reqs {
		if r.Method == http.MethodDelete {
			t.Fatalf("unexpected %v", r)
		}
	}
}

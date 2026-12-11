package objectstorage

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestEventsDestinationCreateWebhookShowsSecretOnce(t *testing.T) {
	out, reqs, err := run(t, "s3", "events", "destination", "create", "--name", "uploads-hook", "--webhook", "https://example.com/hooks", "--format", "s3")
	if err != nil {
		t.Fatal(err)
	}
	req := last(reqs)
	if req.Method != http.MethodPost || req.Path != "/object-storage/event-destinations" {
		t.Fatalf("got %+v", req)
	}
	want := map[string]interface{}{"name": "uploads-hook", "type": "webhook", "url": "https://example.com/hooks", "payload_format": "s3"}
	if !reflect.DeepEqual(req.Body, want) {
		t.Fatalf("body %v", req.Body)
	}
	if !strings.Contains(out, "whsec_S3cretS3cretS3cretS3cretS3cr") || !strings.Contains(out, "https://example.com/***") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestEventsDestinationCreateChannel(t *testing.T) {
	_, reqs, err := run(t, "s3", "events", "destination", "create", "--name", "ops", "--channel", "n1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"name": "ops", "type": "notificator", "notificator_id": "n1"}
	if b := last(reqs).Body; !reflect.DeepEqual(b, want) {
		t.Fatalf("body %v", b)
	}
}

func TestEventsDestinationCreateNeedsOneTarget(t *testing.T) {
	if _, _, err := run(t, "s3", "events", "destination", "create", "--name", "x"); err == nil {
		t.Fatal("expected an error without --webhook or --channel")
	}
	if _, _, err := run(t, "s3", "events", "destination", "create", "--name", "x", "--webhook", "https://a", "--format", "xml"); err == nil {
		t.Fatal("expected an error for --format xml")
	}
}

func TestEventsDestinationListDoesNotShowSecret(t *testing.T) {
	out, _, err := run(t, "s3", "events", "destination", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "uploads-hook") || strings.Contains(out, "whsec_") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestEventsDestinationRoutesByName(t *testing.T) {
	base := "/object-storage/event-destinations/" + destUUID
	cases := []struct {
		args   []string
		method string
		path   string
	}{
		{[]string{"get", "uploads-hook"}, http.MethodGet, base},
		{[]string{"update", "uploads-hook", "--disable"}, http.MethodPatch, base},
		{[]string{"delete", "uploads-hook", "--force"}, http.MethodDelete, base},
		{[]string{"rotate-secret", destUUID, "--force"}, http.MethodPost, base + "/rotate-secret"},
		{[]string{"test", "uploads-hook"}, http.MethodPost, base + "/test"},
	}
	for _, c := range cases {
		out, reqs, err := run(t, append([]string{"s3", "events", "destination"}, c.args...)...)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if req := last(reqs); req.Method != c.method || req.Path != c.path {
			t.Fatalf("%v: got %+v", c.args, req)
		}
		if c.args[0] == "update" && last(reqs).Body["enabled"] != false {
			t.Fatalf("update body %v", last(reqs).Body)
		}
		if c.args[0] == "rotate-secret" && !strings.Contains(out, "whsec_S3cretS3cretS3cretS3cretS3cr") {
			t.Fatalf("rotate stdout:\n%s", out)
		}
	}
}

func TestEventsDeliveriesReadGraphQL(t *testing.T) {
	out, reqs, err := run(t, "s3", "events", "destination", "deliveries", "uploads-hook", "--status", "failed", "--limit", "1", "--before", "2026-10-01T00:00:00")
	if err != nil {
		t.Fatal(err)
	}
	r := last(reqs)
	vars, _ := r.Body["variables"].(map[string]interface{})
	if r.Method != http.MethodPost || r.Path != "/graphql" || vars["destinationUuid"] != destUUID || vars["status"] != "FAILED" ||
		vars["limit"] != 1.0 || vars["before"] != 1790812800000.0 {
		t.Fatalf("got %+v", r)
	}
	// The bucket name comes from the bucket list: the answer has only the uuid.
	if !strings.Contains(out, "incoming/a.jpg") || !strings.Contains(out, "photos") || !strings.Contains(out, "failed") || !strings.Contains(out, "--before 1790964001250") {
		t.Fatalf("deliveries stdout:\n%s", out)
	}
}

func TestEventsDestinationUpdateNeedsAField(t *testing.T) {
	if _, _, err := run(t, "s3", "events", "destination", "update", "uploads-hook"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestEventsRuleCreate(t *testing.T) {
	out, reqs, err := run(t, "s3", "events", "rule", "create", "--bucket", "photos", "--destination", "uploads-hook",
		"--events", "created,object.removed,created", "--prefix", "incoming/", "--suffix", ".jpg")
	if err != nil {
		t.Fatal(err)
	}
	req := last(reqs)
	if req.Method != http.MethodPost || req.Path != "/object-storage/buckets/"+bucketUUID+"/event-rules" {
		t.Fatalf("got %+v", req)
	}
	want := map[string]interface{}{
		"name": "on-created-removed", "destination_uuid": destUUID,
		"events": []interface{}{"object.created", "object.removed"},
		"prefix": "incoming/", "suffix": ".jpg", "enabled": true,
	}
	if !reflect.DeepEqual(req.Body, want) {
		t.Fatalf("body %v", req.Body)
	}
	if !strings.Contains(out, "pending") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestEventsRuleCreateRejectsUnknownEvent(t *testing.T) {
	if _, _, err := run(t, "s3", "events", "rule", "create", "--bucket", "photos", "--destination", "uploads-hook", "--events", "copied"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestEventsRuleListUpdateDelete(t *testing.T) {
	base := "/object-storage/buckets/" + bucketUUID + "/event-rules"
	out, reqs, err := run(t, "s3", "events", "rule", "list", "--bucket", "photos")
	if err != nil || last(reqs).Path != base || !strings.Contains(out, "on-created") {
		t.Fatalf("list: %v %+v\n%s", err, last(reqs), out)
	}

	_, reqs, err = run(t, "s3", "events", "rule", "update", "on-created", "--bucket", "photos", "--events", "tagging", "--suffix", "", "--enable")
	if err != nil {
		t.Fatal(err)
	}
	req := last(reqs)
	want := map[string]interface{}{"events": []interface{}{"object.tagging"}, "suffix": "", "enabled": true}
	if req.Method != http.MethodPatch || req.Path != base+"/"+ruleUUID || !reflect.DeepEqual(req.Body, want) {
		t.Fatalf("update %+v", req)
	}

	_, reqs, err = run(t, "s3", "events", "rule", "delete", ruleUUID, "--bucket", "photos", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if req := last(reqs); req.Method != http.MethodDelete || req.Path != base+"/"+ruleUUID {
		t.Fatalf("delete %+v", req)
	}
}

func TestParseBefore(t *testing.T) {
	for in, want := range map[string]string{"1790964001250": "1790964001250", "2026-10-01": "1790812800000", "2026-10-01T00:00:00Z": "1790812800000"} {
		if got, err := parseBefore(in); err != nil || got != want {
			t.Fatalf("%s: got %s, %v", in, got, err)
		}
	}
	if _, err := parseBefore("yesterday"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestEventDestinationTotalRulesAddsSpotRules(t *testing.T) {
	var d eventDestination
	if err := json.Unmarshal([]byte(`{"rules_count": 0, "vps_rules_count": 2}`), &d); err != nil {
		t.Fatal(err)
	}
	if got := d.totalRules(); got != 2 {
		t.Fatalf("a destination used only by spot rules: want 2, got %d", got)
	}
	d = eventDestination{RulesCount: 3, VPSRulesCount: 1}
	if got := d.totalRules(); got != 4 {
		t.Fatalf("bucket plus spot rules: want 4, got %d", got)
	}
}

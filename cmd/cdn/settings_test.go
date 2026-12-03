package cdn

import (
	"net/http"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func TestZoneUpdateSettingsBody(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "zone", "update", "z1",
		"--always-https=false", "--min-tls", "1.3", "--hsts", "--hsts-max-age", "300",
		"--websockets=false", "--image-transform", "--challenge-ttl", "15", "--challenge-difficulty", "14")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	body := r.Obj()
	https, _ := body["https"].(map[string]interface{})
	hsts, _ := https["hsts"].(map[string]interface{})
	ch, _ := body["challenge"].(map[string]interface{})
	if r.Method != http.MethodPatch || r.Path != "/cdn/zones/z1" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if https["always_use_https"] != false || https["min_tls_version"] != "1.3" {
		t.Fatalf("https: %s", r.Raw)
	}
	if hsts["enabled"] != true || hsts["max_age"] != 300.0 || len(hsts) != 2 {
		t.Fatalf("hsts: %s", r.Raw)
	}
	if body["websockets_enabled"] != false || body["image_transform_enabled"] != true {
		t.Fatalf("switches: %s", r.Raw)
	}
	if ch["ttl_minutes"] != 15.0 || ch["difficulty"] != 14.0 {
		t.Fatalf("challenge: %s", r.Raw)
	}
}

func TestZoneUpdateSettingsOnlyWhatWasSet(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "zone", "update", "z1", "--hsts=false")
	if err != nil {
		t.Fatal(err)
	}
	body := cmdtest.Last(reqs).Obj()
	https, _ := body["https"].(map[string]interface{})
	hsts, _ := https["hsts"].(map[string]interface{})
	if len(body) != 1 || len(https) != 1 || len(hsts) != 1 || hsts["enabled"] != false {
		t.Fatalf("got %v", body)
	}
}

func TestZoneUpdateSettingsRejectsOutOfRange(t *testing.T) {
	for _, args := range [][]string{
		{"zone", "update", "z1", "--min-tls", "1.1"},
		{"zone", "update", "z1", "--hsts-max-age", "60"},
		{"zone", "update", "z1", "--challenge-ttl", "4"},
		{"zone", "update", "z1", "--challenge-difficulty", "23"},
	} {
		_, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...)
		if err == nil || len(reqs) != 0 {
			t.Fatalf("%v: err %v, %d requests", args, err, len(reqs))
		}
	}
}

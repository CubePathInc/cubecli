package vps

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
)

func spotAPI(body string) cmdtest.Responder {
	return func(method, path string) (int, string) {
		if method == http.MethodGet && path == "/vps/12345/spot" {
			return 200, body
		}
		if path == "/vps/7/spot" {
			return 404, `{"detail":"The server is not a spot instance"}`
		}
		return 404, `{"detail":"nope"}`
	}
}

const spotNotice = `{"interruption":{"id":"6f1c2a0e","action":"delete","notice_at":"2026-12-10T10:00:00Z","action_at":"2026-12-10T10:02:00Z","hard_stop_at":"2026-12-10T10:02:30Z"},"interruption_risk":"elevated"}`

func TestSpotWithNoticeExitsThree(t *testing.T) {
	old := now
	now = func() time.Time { return time.Date(2026, 12, 10, 10, 0, 37, 0, time.UTC) }
	defer func() { now = old }()

	out, reqs, err := cmdtest.Run(t, NewCmd(), spotAPI(spotNotice), "spot", "12345")
	var exit *cmdutil.ExitError
	if !errors.As(err, &exit) || exit.Code != 3 || exit.Msg != "" {
		t.Fatalf("err %v", err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/vps/12345/spot" {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(out, "in 1m 23s") || !strings.Contains(out, "elevated") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestSpotWithNoticeJSONStillExitsThree(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), spotAPI(spotNotice), "--json", "spot", "12345")
	var exit *cmdutil.ExitError
	if !errors.As(err, &exit) || exit.Code != 3 {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(out, `"action_at"`) {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestSpotWithoutNoticeExitsZero(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), spotAPI(`{"interruption":null,"interruption_risk":"normal"}`), "spot", "12345")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "normal") || !strings.Contains(out, "none") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestSpotNotASpotServerIsAnError(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), spotAPI(spotNotice), "spot", "7")
	var exit *cmdutil.ExitError
	if err == nil || errors.As(err, &exit) {
		t.Fatalf("err %v", err)
	}
	if _, _, err := cmdtest.Run(t, NewCmd(), spotAPI(spotNotice), "spot", "abc"); err == nil {
		t.Fatal("expected an error for a bad id")
	}
}

func TestCountdown(t *testing.T) {
	ref := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"2026-12-10T10:02:00Z": "2m 00s",
		"2026-12-10T10:00:30Z": "30s",
		"2026-12-10T09:59:00Z": "now",
		"bad":                  "-",
	}
	for in, want := range cases {
		if got := countdown(in, ref); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

func projectsWith(vpsJSON string) cmdtest.Responder {
	return func(string, string) (int, string) {
		return 200, `[{"project": {"id": 7, "name": "prod"}, "vps": [` + vpsJSON + `]}]`
	}
}

const spotVPSBase = `"status": "active", "plan": {"plan_name": "gp.small.spot", "storage": 20}, "template": {"os_name": "Ubuntu 24"}, "location": {"location_name": "Miami"}`

func TestListMarksSpot(t *testing.T) {
	resp := projectsWith(`{"id": 1, "name": "regular", ` + spotVPSBase + `, "spot": null},
	  {"id": 2, "name": "calm", ` + spotVPSBase + `, "spot": {"interruption": null, "interruption_risk": "normal"}},
	  {"id": 3, "name": "risky", ` + spotVPSBase + `, "spot": {"interruption": null, "interruption_risk": "elevated"}},
	  {"id": 4, "name": "noticed", ` + spotVPSBase + `, "spot": {"interruption": {"id": "x", "action": "delete", "notice_at": "2026-12-10T10:00:00Z", "action_at": "2026-12-10T10:02:00Z", "hard_stop_at": "2026-12-10T10:02:30Z"}, "interruption_risk": "normal"}}`)
	out, _, err := cmdtest.Run(t, NewCmd(), resp, "list")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Spot", "spot, risk elevated", "spot, interruption at 2026-12-10T10:02:00Z"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestShowSpotRows(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), projectsWith(`{"id": 4, "name": "noticed", `+spotVPSBase+`, "spot": {"interruption": {"id": "x", "action": "delete", "notice_at": "2026-12-10T10:00:00Z", "action_at": "2026-12-10T10:02:00Z", "hard_stop_at": "2026-12-10T10:02:30Z"}, "interruption_risk": "elevated"}}`), "show", "4")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Interruption risk", "elevated", "Action at", "2026-12-10T10:02:00Z"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	out, _, err = cmdtest.Run(t, NewCmd(), projectsWith(`{"id": 1, "name": "regular", `+spotVPSBase+`, "spot": null}`), "show", "1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Interruption") {
		t.Fatalf("spot rows must be hidden for a regular server:\n%s", out)
	}
}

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

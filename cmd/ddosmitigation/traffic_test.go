package ddosmitigation

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

func graphqlAnswer(body string) cmdtest.RequestResponder {
	return func(r cmdtest.Request) (int, string) { return http.StatusOK, body }
}

func TestTrafficCaptureGivesTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "ddos-traffic-capture")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), graphqlAnswer(fx.GraphQL), "traffic", "capture", "192.0.2.50",
		"--start", "2026-12-01T09:00:00Z", "--end", "2026-12-01T09:05:00Z", "--protocol", "udp,tcp", "--limit", "100", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Path != "/graphql" {
		t.Fatalf("requests %+v", reqs)
	}
	if got, want := reqs[0].Vars()["filter"], fx.Variables["filter"]; !restfix.EqualValues(got, want) {
		t.Errorf("filter %v, want %v", got, want)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)
}

func TestTrafficCaptureTable(t *testing.T) {
	fx := restfix.Load(t, "ddos-traffic-capture")
	out, _, err := cmdtest.RunR(t, NewCmd(), graphqlAnswer(fx.GraphQL), "traffic", "capture", "192.0.2.50",
		"--start", "2026-12-01T09:00:00Z", "--end", "2026-12-01T09:05:00Z")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Captured Packets (2)", "198.51.100.20:40123", "udp-amp-dns", "DROP", "PASS", "SYN"} {
		if !strings.Contains(out, want) {
			t.Errorf("table misses %q:\n%s", want, out)
		}
	}
}

func TestTrafficStatsGivesTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "ddos-traffic-stats")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), graphqlAnswer(fx.GraphQL), "traffic", "stats", "192.0.2.50",
		"--start", "2026-12-01T09:00:00Z", "--end", "2026-12-01T09:02:00Z", "--interval", "1m", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reqs[0].Vars()["filter"], fx.Variables["filter"]; !restfix.EqualValues(got, want) {
		t.Errorf("filter %v, want %v", got, want)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)

	// All the Premium IPs by default: no destinationIps, and a wrong interval is refused before any request.
	_, reqs, err = cmdtest.RunR(t, NewCmd(), graphqlAnswer(fx.GraphQL), "traffic", "stats", "--interval", "2m")
	if err == nil || len(reqs) != 0 {
		t.Fatalf("interval 2m: %v", err)
	}
	_, reqs, _ = cmdtest.RunR(t, NewCmd(), graphqlAnswer(fx.GraphQL), "traffic", "stats")
	if f, _ := reqs[0].Vars()["filter"].(map[string]interface{}); f["destinationIps"] != nil || f["interval"] != "M1" {
		t.Errorf("filter %v", f)
	}
}

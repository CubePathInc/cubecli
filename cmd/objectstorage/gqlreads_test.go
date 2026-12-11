package objectstorage

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

func TestUsageGivesTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "object-storage-usage")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) { return http.StatusOK, fx.GraphQL },
		"usage", "--period", "2026-11", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || !restfix.EqualValues(reqs[0].Vars(), map[string]any{"period": "2026-11"}) {
		t.Fatalf("requests %+v", reqs)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)

	// The table still reads the same body.
	out, _, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) { return http.StatusOK, fx.GraphQL }, "usage", "--period", "2026-11")
	if err != nil || !strings.Contains(out, "Standard") || !strings.Contains(out, "$0.0643") {
		t.Fatalf("table: %v\n%s", err, out)
	}
}

func TestDeliveriesGiveTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "object-storage-event-deliveries")
	const dest = "7d1e5c52-0b8a-4f3e-8c4d-9a6b2e1f0c33"
	out, reqs, err := cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		switch {
		case r.Path == "/graphql":
			return http.StatusOK, fx.GraphQL
		case r.Path == "/object-storage/buckets":
			return http.StatusOK, `[{"uuid":"a1b2c3d4-0000-4000-8000-00000000b001","name":"assets-prod"}]`
		}
		return http.StatusOK, `[]`
	}, "events", "destination", "deliveries", dest, "--limit", "2", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if v := cmdtest.Last(reqs).Vars(); !restfix.EqualValues(v, map[string]any{"destinationUuid": dest, "limit": 2}) {
		t.Errorf("variables %v", v)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)
}

func TestDeliveriesUnavailableIs503(t *testing.T) {
	_, _, err := cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
		if r.Path == "/graphql" {
			return http.StatusOK, `{"data":{"objectStorageEventDeliveries":{"available":false,"deliveries":[]}}}`
		}
		return http.StatusOK, `[]`
	}, "events", "destination", "deliveries", "7d1e5c52-0b8a-4f3e-8c4d-9a6b2e1f0c33")
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("got %v", err)
	}
}

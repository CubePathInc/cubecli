package gqlread

import (
	"testing"
	"time"
)

func TestEndTimeRoundsUp(t *testing.T) {
	start := time.Unix(1000, 900_000_000)
	end := time.Unix(2000, 100_000_000)
	whole := time.Unix(3000, 0)

	vars := CaptureVars(CaptureFilter{Start: start, End: end, DestinationIP: "192.0.2.1"})
	f := vars["filter"].(map[string]any)
	if f["startTime"] != int64(1000) || f["endTime"] != int64(2001) {
		t.Fatalf("capture window: %v", f)
	}
	vars, err := StatsVars(start, end, nil, "1m")
	if err != nil {
		t.Fatal(err)
	}
	f = vars["filter"].(map[string]any)
	if f["startTime"] != int64(1000) || f["endTime"] != int64(2001) {
		t.Fatalf("stats window: %v", f)
	}
	if endUnix(whole) != 3000 {
		t.Fatalf("a whole second must stay: %d", endUnix(whole))
	}
}

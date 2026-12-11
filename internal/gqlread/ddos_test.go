package gqlread

import (
	"encoding/json"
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

// The packets outside the exact window are dropped: the query is in whole seconds (C16).
func TestCaptureKeepsOnlyTheExactWindow(t *testing.T) {
	start := time.Unix(100, 500_000_000)
	end := time.Unix(160, 250_000_000)
	row := func(us string) string {
		return `{"tsUs":` + us + `,"srcIp":"198.51.100.1","dstIp":"192.0.2.1","srcCountry":"","srcPort":1,"dstPort":2,"protocol":"UDP","isDrop":false,"packetLen":10,"ttl":5}`
	}
	data := `{"ddosTrafficCapture":[` + row("100499999") + "," + row("100500000") + "," + row("130000000") + "," + row("160250000") + "," + row("160250001") + `]}`
	out, err := ShapeCapture([]byte(data), start, end)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		TotalLogs int              `json:"total_logs"`
		Logs      []map[string]any `json:"logs"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.TotalLogs != 3 || len(got.Logs) != 3 {
		t.Fatalf("kept %d packets, want the 3 inside the window", len(got.Logs))
	}
}

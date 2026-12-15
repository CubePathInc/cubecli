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

// The per-second rates are Python's round(x, 2) of REST (merge_traffic_buckets). Over 1 hour buckets 450 packets are
// 0.125 per second, an exact tie that REST sends to the even digit (0.12), and 54 packets are 0.015, a float a bit
// under 0.015 that REST gives as 0.01 (both were 0.13 and 0.02 here). The other rates come out the same either way.
// The REST body is what merge_traffic_buckets of cubepath-api returns for these rows.
func TestStatsRatesRoundAsREST(t *testing.T) {
	data := `{"ddosTrafficStats":{"intervalSeconds":3600,
		"scrubber":[{"ts":1796115600,"passCount":54,"dropCount":450,"passBytes":40500,"dropBytes":337500}],
		"edge":[{"ts":1796115600,"totalCount":504,"totalBytes":378000}],
		"buckets":[{"ts":1796115600,"passCount":54,"droppedCount":450,"totalCount":504,"passBytes":40500,"droppedBytes":337500,"totalBytes":378000}]}}`
	rest := `{"start_time":"2026-12-01T09:00:00+00:00","end_time":"2026-12-01T10:00:00+00:00","interval":"1h",
		"total_pass":54,"total_drop":450,"total_packets":504,"dropped_packets":450,"edge_available":true,"buckets":[
		{"timestamp":"2026-12-01T09:00:00+00:00","pass_count":54,"drop_count":450,"pass_bytes":40500,"drop_bytes":337500,
		"pass_pps":0.01,"drop_pps":0.12,"pass_bps":90.0,"drop_bps":750.0,"total_count":504,"total_bytes":378000,
		"total_pps":0.14,"total_bps":840.0,"dropped_count":450,"dropped_bytes":337500,"dropped_pps":0.12,"dropped_bps":750.0}]}`
	got, err := ShapeStats(json.RawMessage(data), time.Unix(1796115600, 0), time.Unix(1796119200, 0), "1h")
	if err != nil {
		t.Fatal(err)
	}
	sameBody(t, got, rest)
}

package gqlread

import (
	"encoding/json"
	"reflect"
	"testing"
)

// sameBody compares a shaped body with a REST body, both decoded, without the keys GraphQL has no field for.
func sameBody(t *testing.T, got json.RawMessage, rest string, omit ...string) {
	t.Helper()
	var g, w map[string]any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(rest), &w); err != nil {
		t.Fatal(err)
	}
	for _, k := range omit {
		delete(w, k)
	}
	if !reflect.DeepEqual(g, w) {
		gb, _ := json.MarshalIndent(g, "", " ")
		wb, _ := json.MarshalIndent(w, "", " ")
		t.Errorf("body differs\n got:\n%s\n want:\n%s", gb, wb)
	}
}

// The REST route only opened a bucket for a HIT or a MISS row: a minute with nothing but other statuses (the empty
// status of the requests the edge refused, CLUSTER) is not in data. Both answers were read live on 2026-12-15 over
// the same closed window, 2026-11-25 12:00Z to 2026-11-26 12:00Z, 1 minute buckets: REST had 5 points where the
// command printed 10, the 5 more all zero.
func TestCacheLeavesOutTheMinutesWithNoHitAndNoMiss(t *testing.T) {
	data := `{"cdnCache":[
		{"ts":1795625460,"cacheStatus":"HIT","requests":4,"bytes":589306},
		{"ts":1795625460,"cacheStatus":"MISS","requests":9,"bytes":489613},
		{"ts":1795625520,"cacheStatus":"","requests":2,"bytes":7894},
		{"ts":1795625520,"cacheStatus":"CLUSTER","requests":530,"bytes":2091910},
		{"ts":1795625580,"cacheStatus":"","requests":5,"bytes":19735},
		{"ts":1795625580,"cacheStatus":"CLUSTER","requests":58,"bytes":228926},
		{"ts":1795629180,"cacheStatus":"CLUSTER","requests":180,"bytes":710460},
		{"ts":1795629180,"cacheStatus":"","requests":2,"bytes":7894},
		{"ts":1795634280,"cacheStatus":"","requests":1,"bytes":3947},
		{"ts":1795634280,"cacheStatus":"MISS","requests":31,"bytes":29914},
		{"ts":1795639320,"cacheStatus":"HIT","requests":1,"bytes":23015},
		{"ts":1795639320,"cacheStatus":"MISS","requests":36,"bytes":3056181},
		{"ts":1795639320,"cacheStatus":"","requests":4,"bytes":8940},
		{"ts":1795639380,"cacheStatus":"","requests":52,"bytes":27196},
		{"ts":1795639380,"cacheStatus":"MISS","requests":15,"bytes":426851},
		{"ts":1795639440,"cacheStatus":"MISS","requests":2,"bytes":54494},
		{"ts":1795641240,"cacheStatus":"","requests":1,"bytes":523},
		{"ts":1795687020,"cacheStatus":"","requests":3,"bytes":8417}]}`
	rest := `{"from":"2026-11-25T12:00:00Z","to":"2026-11-26T12:00:00Z","hits":5,"misses":93,"hit_rate":5.1,
		"hit_bytes":612321,"miss_bytes":4057053,"byte_hit_rate":13.11,"data":[
		{"timestamp":"2026-11-25 16:51:00","hits":4,"misses":9,"hit_bytes":589306,"miss_bytes":489613},
		{"timestamp":"2026-11-25 19:18:00","hits":0,"misses":31,"hit_bytes":0,"miss_bytes":29914},
		{"timestamp":"2026-11-25 20:42:00","hits":1,"misses":36,"hit_bytes":23015,"miss_bytes":3056181},
		{"timestamp":"2026-11-25 20:43:00","hits":0,"misses":15,"hit_bytes":0,"miss_bytes":426851},
		{"timestamp":"2026-11-25 20:44:00","hits":0,"misses":2,"hit_bytes":0,"miss_bytes":54494}]}`
	got, err := ShapeCache(json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	sameBody(t, got, rest, "from", "to")

	// Nothing but other statuses (live, the last 1500 minutes of a test zone): no point at all and zero rates.
	got, err = ShapeCache(json.RawMessage(`{"cdnCache":[{"ts":1797337260,"cacheStatus":"","requests":3,"bytes":33261},` +
		`{"ts":1797337320,"cacheStatus":"","requests":11,"bytes":121957}]}`))
	if err != nil {
		t.Fatal(err)
	}
	sameBody(t, got, `{"hits":0,"misses":0,"hit_rate":0.0,"hit_bytes":0,"miss_bytes":0,"byte_hit_rate":0.0,"data":[]}`)
}

// With compare: PREVIOUS_PERIOD and a period before with no traffic, the four changes are null, as REST gave them
// (no division by zero); they are not 0. The answers are the live ones of 2026-12-13 12:00Z to 2026-12-14 12:00Z
// (null changes) and 2026-12-14 00:00Z to 12:00Z (numbers), with the zone replaced by the synthetic one.
func TestSummaryKeepsTheNullChanges(t *testing.T) {
	const zone = "3f0c9b1e-5a6d-4c7e-9f21-0a1b2c3d4e5f"
	cases := []struct {
		name, data, rest string
		minutes          int
	}{
		{"empty period before", `{"cdnSummary":{"totalRequests":237,"totalBandwidth":748732,"cacheHitRate":16.67,"errorRate":37.63,
			"cacheHits":31,"cacheMisses":155,"cacheHitBytes":17050,"cacheMissBytes":137741,"cacheByteHitRate":11.01,
			"error4xxRate":0,"error5xxRate":37.63,"from":1797163200,"to":1797249600,
			"previous":{"from":1797076800,"to":1797163200,"totalRequests":0,"totalBandwidth":0,"cacheHitRate":0,"errorRate":0},
			"delta":{"totalRequestsPct":null,"totalBandwidthPct":null,"cacheHitRatePp":null,"errorRatePp":null}}}`,
			`{"from":"2026-12-13T12:00:00Z","to":"2026-12-14T12:00:00Z","zone_uuid":"` + zone + `","domain":"cdn.example",
			"period_minutes":1440,"total_requests":237,"total_bandwidth":748732,"cache_hit_rate":16.67,"error_rate":37.63,
			"cache_hits":31,"cache_misses":155,"cache_hit_bytes":17050,"cache_miss_bytes":137741,"cache_byte_hit_rate":11.01,
			"error_4xx_rate":0.0,"error_5xx_rate":37.63,
			"previous":{"from":"2026-12-12T12:00:00Z","to":"2026-12-13T12:00:00Z","total_requests":0,"total_bandwidth":0,"cache_hit_rate":0.0,"error_rate":0.0},
			"delta":{"total_requests_pct":null,"total_bandwidth_pct":null,"cache_hit_rate_pp":null,"error_rate_pp":null}}`, 1440},
		{"period before with traffic", `{"cdnSummary":{"totalRequests":127,"totalBandwidth":655793,"cacheHitRate":18.42,"errorRate":42.11,
			"cacheHits":14,"cacheMisses":62,"cacheHitBytes":7700,"cacheMissBytes":54152,"cacheByteHitRate":12.45,
			"error4xxRate":0,"error5xxRate":42.11,"from":1797206400,"to":1797249600,
			"previous":{"from":1797163200,"to":1797206400,"totalRequests":110,"totalBandwidth":92939,"cacheHitRate":15.45,"errorRate":34.55},
			"delta":{"totalRequestsPct":15.5,"totalBandwidthPct":605.6,"cacheHitRatePp":3,"errorRatePp":7.6}}}`,
			`{"from":"2026-12-14T00:00:00Z","to":"2026-12-14T12:00:00Z","zone_uuid":"` + zone + `","domain":"cdn.example",
			"period_minutes":720,"total_requests":127,"total_bandwidth":655793,"cache_hit_rate":18.42,"error_rate":42.11,
			"cache_hits":14,"cache_misses":62,"cache_hit_bytes":7700,"cache_miss_bytes":54152,"cache_byte_hit_rate":12.45,
			"error_4xx_rate":0.0,"error_5xx_rate":42.11,
			"previous":{"from":"2026-12-13T12:00:00Z","to":"2026-12-14T00:00:00Z","total_requests":110,"total_bandwidth":92939,"cache_hit_rate":15.45,"error_rate":34.55},
			"delta":{"total_requests_pct":15.5,"total_bandwidth_pct":605.6,"cache_hit_rate_pp":3.0,"error_rate_pp":7.6}}`, 720},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ShapeSummary(json.RawMessage(c.data), zone, c.minutes)
			if err != nil {
				t.Fatal(err)
			}
			sameBody(t, got, c.rest, "domain")
		})
	}
}

// REST rounded the rates with Python's round(x, 2), which sends an exact tie to the even digit: 1 HIT in 32 is
// 3.125 %, REST (and cubecli 2.11.1, which read it) gave 3.12, not 3.13. 5 bytes in 32 is 15.625 %: 15.62.
func TestCacheRatesRoundTiesToEvenAsREST(t *testing.T) {
	data := `{"cdnCache":[
		{"ts":1795625460,"cacheStatus":"HIT","requests":1,"bytes":5},
		{"ts":1795625460,"cacheStatus":"MISS","requests":31,"bytes":27}]}`
	rest := `{"hits":1,"misses":31,"hit_rate":3.12,"hit_bytes":5,"miss_bytes":27,"byte_hit_rate":15.62,"data":[
		{"timestamp":"2026-11-25 16:51:00","hits":1,"misses":31,"hit_bytes":5,"miss_bytes":27}]}`
	got, err := ShapeCache(json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	sameBody(t, got, rest)
}

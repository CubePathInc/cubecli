package gqlread

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/CubePathInc/cubecli/internal/api"
)

// The CDN analytics of `cubecli cdn metrics ...`: GET /cdn/zones/{zone}/metrics/{kind} became one field each.

const (
	querySummary = `query CdnMetricsSummary($zoneUuid: ID!, $minutes: Int!) {
  cdnSummary(zoneUuid: $zoneUuid, minutes: $minutes) {
    totalRequests totalBandwidth cacheHitRate errorRate cacheHits cacheMisses cacheHitBytes cacheMissBytes
    cacheByteHitRate error4xxRate error5xxRate from to
  }
}`
	queryRequests = `query CdnMetricsRequests($zoneUuid: ID!, $minutes: Int!, $intervalSeconds: Int!) {
  cdnRequests(zoneUuid: $zoneUuid, minutes: $minutes, intervalSeconds: $intervalSeconds) { ts value }
}`
	queryBandwidthTime = `query CdnMetricsBandwidthTime($zoneUuid: ID!, $minutes: Int!, $intervalSeconds: Int!) {
  cdnBandwidth(zoneUuid: $zoneUuid, minutes: $minutes, intervalSeconds: $intervalSeconds) { ts value }
}`
	queryBandwidthRegion = `query CdnMetricsBandwidthRegion($zoneUuid: ID!, $minutes: Int!) {
  cdnBandwidthByRegion(zoneUuid: $zoneUuid, minutes: $minutes) { region bandwidth requests }
}`
	queryCache = `query CdnMetricsCache($zoneUuid: ID!, $minutes: Int!, $intervalSeconds: Int!) {
  cdnCache(zoneUuid: $zoneUuid, minutes: $minutes, intervalSeconds: $intervalSeconds) { ts cacheStatus requests bytes }
}`
	queryStatusCodes = `query CdnMetricsStatusCodes($zoneUuid: ID!, $minutes: Int!) {
  cdnStatusCodes(zoneUuid: $zoneUuid, minutes: $minutes) { status2xx status3xx status4xx status5xx blocked }
}`
)

func zoneVars(zone string, minutes int) map[string]any {
	return map[string]any{"zoneUuid": zone, "minutes": minutes}
}

func zoneLimitVars(zone string, minutes, limit int) map[string]any {
	v := zoneVars(zone, minutes)
	v["limit"] = limit
	return v
}

func zoneIntervalVars(zone string, minutes, interval int) map[string]any {
	v := zoneVars(zone, minutes)
	v["intervalSeconds"] = interval
	return v
}

// --- summary ---

// SummaryVars are the variables of the summary query.
func SummaryVars(zone string, minutes int) map[string]any { return zoneVars(zone, minutes) }

// Summary reads GET .../metrics/summary.
func Summary(ctx context.Context, c *api.Client, zone string, minutes int) (json.RawMessage, error) {
	data, err := c.Query(ctx, querySummary, SummaryVars(zone, minutes))
	if err != nil {
		return nil, err
	}
	return ShapeSummary(data, zone, minutes)
}

// ShapeSummary is the REST body of the summary. previous and delta are null unless the query asked for them
// (`compare: PREVIOUS_PERIOD`); the command does not, as the REST call did not. A change of delta is null when the
// period before had no traffic, in GraphQL as in REST, and stays null here.
func ShapeSummary(data json.RawMessage, zone string, minutes int) (json.RawMessage, error) {
	s, err := objOf(data, "cdnSummary")
	if err != nil {
		return nil, err
	}
	var previous, delta any
	if p := s.obj("previous"); p != nil {
		previous = obj{{"from", tsZ(p.i64("from"))}, {"to", tsZ(p.i64("to"))}, {"total_requests", p.num("totalRequests")},
			{"total_bandwidth", p.num("totalBandwidth")}, {"cache_hit_rate", p.num("cacheHitRate")}, {"error_rate", p.num("errorRate")}}
	}
	if d := s.obj("delta"); d != nil {
		delta = obj{{"total_requests_pct", d.nullable("totalRequestsPct")}, {"total_bandwidth_pct", d.nullable("totalBandwidthPct")},
			{"cache_hit_rate_pp", d.nullable("cacheHitRatePp")}, {"error_rate_pp", d.nullable("errorRatePp")}}
	}
	return marshal(obj{
		{"zone_uuid", zone}, {"period_minutes", minutes},
		{"from", tsZ(s.i64("from"))}, {"to", tsZ(s.i64("to"))},
		{"total_requests", s.num("totalRequests")}, {"total_bandwidth", s.num("totalBandwidth")},
		{"cache_hit_rate", s.num("cacheHitRate")}, {"error_rate", s.num("errorRate")},
		{"cache_hits", s.num("cacheHits")}, {"cache_misses", s.num("cacheMisses")},
		{"cache_hit_bytes", s.num("cacheHitBytes")}, {"cache_miss_bytes", s.num("cacheMissBytes")},
		{"cache_byte_hit_rate", s.num("cacheByteHitRate")},
		{"error_4xx_rate", s.num("error4xxRate")}, {"error_5xx_rate", s.num("error5xxRate")},
		{"previous", previous}, {"delta", delta},
	})
}

// --- time series ---

// Requests reads GET .../metrics/requests.
func Requests(ctx context.Context, c *api.Client, zone string, minutes, interval int) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryRequests, zoneIntervalVars(zone, minutes, interval))
	if err != nil {
		return nil, err
	}
	return ShapeRequests(data, zone, minutes, interval)
}

func ShapeRequests(data json.RawMessage, zone string, minutes, interval int) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnRequests")
	if err != nil {
		return nil, err
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes}, {"interval_seconds", interval}, {"data", points(rows)}})
}

// Bandwidth reads GET .../metrics/bandwidth, grouped by time or by region.
func Bandwidth(ctx context.Context, c *api.Client, zone string, minutes int, groupBy string, interval int) (json.RawMessage, error) {
	switch groupBy {
	case "time":
		data, err := c.Query(ctx, queryBandwidthTime, zoneIntervalVars(zone, minutes, interval))
		if err != nil {
			return nil, err
		}
		return ShapeBandwidthTime(data, zone, minutes, interval)
	case "region":
		data, err := c.Query(ctx, queryBandwidthRegion, zoneVars(zone, minutes))
		if err != nil {
			return nil, err
		}
		return ShapeBandwidthRegion(data, zone, minutes)
	}
	return nil, &api.APIError{StatusCode: 400, Detail: fmt.Sprintf("invalid group_by %q: use time or region", groupBy)}
}

func ShapeBandwidthTime(data json.RawMessage, zone string, minutes, interval int) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnBandwidth")
	if err != nil {
		return nil, err
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes}, {"interval_seconds", interval}, {"group_by", "time"}, {"data", points(rows)}})
}

func ShapeBandwidthRegion(data json.RawMessage, zone string, minutes int) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnBandwidthByRegion")
	if err != nil {
		return nil, err
	}
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		out = append(out, obj{{"region", r.str("region")}, {"bandwidth", r.num("bandwidth")}, {"requests", r.num("requests")}})
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes}, {"group_by", "region"}, {"data", out}})
}

func points(rows []row) []obj {
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		out = append(out, obj{{"timestamp", tsSpace(r.i64("ts"))}, {"value", r.num("value")}})
	}
	return out
}

// Cache reads GET .../metrics/cache.
func Cache(ctx context.Context, c *api.Client, zone string, minutes, interval int) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryCache, zoneIntervalVars(zone, minutes, interval))
	if err != nil {
		return nil, err
	}
	return ShapeCache(data)
}

// ShapeCache folds the (bucket, status) rows into one point per bucket with the totals, as the REST route did:
// only HIT and MISS count, the rest is ignored, and a bucket with neither (only the empty status of the requests the
// edge refused, or CLUSTER) is not in data.
func ShapeCache(data json.RawMessage) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnCache")
	if err != nil {
		return nil, err
	}
	type bucket struct{ hits, misses, hitBytes, missBytes int64 }
	byTS := map[int64]*bucket{}
	at := func(ts int64) *bucket {
		b := byTS[ts]
		if b == nil {
			b = &bucket{}
			byTS[ts] = b
		}
		return b
	}
	for _, r := range rows {
		switch r.str("cacheStatus") {
		case "HIT":
			b := at(r.i64("ts"))
			b.hits += r.i64("requests")
			b.hitBytes += r.i64("bytes")
		case "MISS":
			b := at(r.i64("ts"))
			b.misses += r.i64("requests")
			b.missBytes += r.i64("bytes")
		}
	}
	keys := make([]int64, 0, len(byTS))
	for k := range byTS {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	var hits, misses, hitBytes, missBytes int64
	points := make([]obj, 0, len(keys))
	for _, k := range keys {
		b := byTS[k]
		hits, misses, hitBytes, missBytes = hits+b.hits, misses+b.misses, hitBytes+b.hitBytes, missBytes+b.missBytes
		points = append(points, obj{{"timestamp", tsSpace(k)}, {"hits", b.hits}, {"misses", b.misses}, {"hit_bytes", b.hitBytes}, {"miss_bytes", b.missBytes}})
	}
	var hitRate, byteHitRate float64
	if hits+misses > 0 {
		hitRate = float64(hits) / float64(hits+misses) * 100
	}
	if hitBytes+missBytes > 0 {
		byteHitRate = float64(hitBytes) / float64(hitBytes+missBytes) * 100
	}
	return marshal(obj{{"hits", hits}, {"misses", misses}, {"hit_rate", round2(hitRate)}, {"hit_bytes", hitBytes},
		{"miss_bytes", missBytes}, {"byte_hit_rate", round2(byteHitRate)}, {"data", points}})
}

// StatusCodes reads GET .../metrics/status-codes.
func StatusCodes(ctx context.Context, c *api.Client, zone string, minutes int) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryStatusCodes, zoneVars(zone, minutes))
	if err != nil {
		return nil, err
	}
	return ShapeStatusCodes(data, zone, minutes)
}

func ShapeStatusCodes(data json.RawMessage, zone string, minutes int) (json.RawMessage, error) {
	s, err := objOf(data, "cdnStatusCodes")
	if err != nil {
		return nil, err
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes},
		{"status_2xx", s.num("status2xx")}, {"status_3xx", s.num("status3xx")}, {"status_4xx", s.num("status4xx")},
		{"status_5xx", s.num("status5xx")}, {"blocked", s.num("blocked")}})
}

// --- ranked lists ---

type col struct {
	rest string
	conv func(r row) any
}

func same(rest, gql string, number bool) col {
	if number {
		return col{rest, func(r row) any { return r.num(gql) }}
	}
	return col{rest, func(r row) any { return r.str(gql) }}
}

type listSpec struct {
	query, field string
	limit        bool // the field takes `limit`
	envelope     bool // the REST body carries zone_uuid and period_minutes
	cols         []col
}

// lists are the ranked and grouped reads: the key is the command (and the REST route name).
var lists = map[string]listSpec{
	"top-urls": {
		query: `query CdnMetricsTopUrls($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnTopUrls(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { url requests bandwidth }
}`,
		field: "cdnTopUrls", limit: true, envelope: true,
		cols: []col{same("url", "url", false), same("requests", "requests", true), same("bandwidth", "bandwidth", true)},
	},
	"top-countries": {
		query: `query CdnMetricsTopCountries($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnTopCountries(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { country requests bandwidth }
}`,
		field: "cdnTopCountries", limit: true, envelope: true,
		// The REST route filled country_name with the code, not with a name.
		cols: []col{same("country_code", "country", false), same("country_name", "country", false), same("requests", "requests", true), same("bandwidth", "bandwidth", true)},
	},
	"top-asn": {
		query: `query CdnMetricsTopAsn($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnTopAsns(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { asn organization requests bandwidth }
}`,
		field: "cdnTopAsns", limit: true, envelope: true,
		cols: []col{same("asn", "asn", true), {"asn_name", func(r row) any {
			if name := r.str("organization"); name != "" {
				return name
			}
			return "AS" + r.num("asn").String()
		}}, same("requests", "requests", true), same("bandwidth", "bandwidth", true)},
	},
	"top-user-agents": {
		query: `query CdnMetricsTopUserAgents($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnTopUserAgents(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { userAgent requests }
}`,
		field: "cdnTopUserAgents", limit: true, envelope: true,
		cols: []col{same("user_agent", "userAgent", false), same("requests", "requests", true)},
	},
	"blocked": {
		query: `query CdnMetricsBlocked($zoneUuid: ID!, $minutes: Int!) {
  cdnBlocked(zoneUuid: $zoneUuid, minutes: $minutes) { reason requests }
}`,
		field: "cdnBlocked", envelope: true,
		cols: []col{same("reason", "reason", false), same("requests", "requests", true)},
	},
	"pops": {
		query: `query CdnMetricsPops($zoneUuid: ID!, $minutes: Int!) {
  cdnPops(zoneUuid: $zoneUuid, minutes: $minutes) { pop requests bandwidth cacheHitPct }
}`,
		field: "cdnPops", envelope: true,
		cols: []col{same("pop", "pop", false), same("requests", "requests", true), same("bandwidth", "bandwidth", true), same("cache_hit_pct", "cacheHitPct", true)},
	},
	"file-extensions": {
		query: `query CdnMetricsFileExtensions($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnFileExtensions(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { extension requests bandwidth }
}`,
		field: "cdnFileExtensions", limit: true,
		cols: []col{same("extension", "extension", false), same("requests", "requests", true), same("bandwidth", "bandwidth", true)},
	},
	"top-ja4": {
		query: `query CdnMetricsTopJa4($zoneUuid: ID!, $minutes: Int!, $limit: Int!) {
  cdnTopJa4(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit) { ja4 requests userAgent }
}`,
		field: "cdnTopJa4", limit: true, envelope: true,
		cols: []col{same("ja4", "ja4", false), same("requests", "requests", true), {"user_agent_sample", func(r row) any { return r.nullable("userAgent") }}},
	},
}

// ListKinds are the names Fetch/ShapeList accept.
func ListKinds() []string {
	out := make([]string, 0, len(lists))
	for k := range lists {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ListQuery is the operation of a ranked read.
func ListQuery(kind string) string { return lists[kind].query }

// ListVars are its variables (limit is ignored by the fields that take none).
func ListVars(kind, zone string, minutes, limit int) map[string]any {
	if lists[kind].limit {
		return zoneLimitVars(zone, minutes, limit)
	}
	return zoneVars(zone, minutes)
}

// List reads GET .../metrics/<kind> for top-urls, top-countries, top-asn, top-user-agents, blocked, pops,
// file-extensions and top-ja4.
func List(ctx context.Context, c *api.Client, kind, zone string, minutes, limit int) (json.RawMessage, error) {
	spec, ok := lists[kind]
	if !ok {
		return nil, fmt.Errorf("no such CDN metric %q", kind)
	}
	data, err := c.Query(ctx, spec.query, ListVars(kind, zone, minutes, limit))
	if err != nil {
		return nil, err
	}
	return ShapeList(kind, data, zone, minutes)
}

func ShapeList(kind string, data json.RawMessage, zone string, minutes int) (json.RawMessage, error) {
	spec, ok := lists[kind]
	if !ok {
		return nil, fmt.Errorf("no such CDN metric %q", kind)
	}
	rows, err := rowsOf(data, spec.field)
	if err != nil {
		return nil, err
	}
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		o := make(obj, 0, len(spec.cols))
		for _, c := range spec.cols {
			o = append(o, kv{c.rest, c.conv(r)})
		}
		out = append(out, o)
	}
	if !spec.envelope {
		return marshal(obj{{"data", out}})
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes}, {"data", out}})
}

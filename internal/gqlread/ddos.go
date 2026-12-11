package gqlread

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
)

// `cubecli ddos traffic capture` and `stats`: POST /ddos-mitigation/traffic-capture[/stats].

const (
	queryDdosCapture = `query DdosTrafficCapture($filter: DdosCaptureFilter!) {
  ddosTrafficCapture(filter: $filter) {
    tsUs node srcIp dstIp srcCountry srcPort dstPort protocol mitigationName isDrop packetLen ttl sampleRate
    tcpFlags icmpType icmpCode payloadLen payload
  }
}`
	queryDdosStats = `query DdosTrafficStats($filter: DdosStatsFilter!) {
  ddosTrafficStats(filter: $filter) {
    intervalSeconds
    scrubber { ts passCount dropCount passBytes dropBytes }
    edge { ts totalCount totalBytes }
    buckets { ts passCount droppedCount totalCount passBytes droppedBytes totalBytes }
  }
}`
)

// CaptureFilter is the body of the REST capture route, field by field. Lists that are empty are not sent.
type CaptureFilter struct {
	Start, End                       time.Time
	DestinationIP                    string
	IncludeSrcIPs, ExcludeSrcIPs     []string
	IncludeProtocols                 []string
	IncludeActions                   []string
	IncludeTCPFlags                  []string
	IncludeDstPorts, IncludeSrcPorts []int
	Limit                            int // 0 is the server default
}

// endUnix is the end of a window in whole seconds, rounded up: the REST routes took the end as sent, and cutting the
// fraction off would leave out the last second of the window.
func endUnix(t time.Time) int64 {
	u := t.Unix()
	if t.Nanosecond() > 0 {
		u++
	}
	return u
}

// CaptureVars builds the DdosCaptureFilter variable.
func CaptureVars(f CaptureFilter) map[string]any {
	filter := map[string]any{"startTime": f.Start.Unix(), "endTime": endUnix(f.End), "destinationIp": f.DestinationIP}
	set := func(key string, v []string) {
		if len(v) > 0 {
			filter[key] = v
		}
	}
	set("includeSrcIps", f.IncludeSrcIPs)
	set("excludeSrcIps", f.ExcludeSrcIPs)
	set("includeProtocols", upper(f.IncludeProtocols))
	set("includeActions", upper(f.IncludeActions))
	set("includeTcpFlags", upper(f.IncludeTCPFlags))
	if len(f.IncludeDstPorts) > 0 {
		filter["includeDstPorts"] = f.IncludeDstPorts
	}
	if len(f.IncludeSrcPorts) > 0 {
		filter["includeSrcPorts"] = f.IncludeSrcPorts
	}
	if f.Limit > 0 {
		filter["limit"] = f.Limit
	}
	return map[string]any{"filter": filter}
}

func upper(v []string) []string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = strings.ToUpper(s)
	}
	return out
}

// Capture reads POST /ddos-mitigation/traffic-capture.
func Capture(ctx context.Context, c *api.Client, f CaptureFilter) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryDdosCapture, CaptureVars(f))
	if err != nil {
		return nil, err
	}
	return ShapeCapture(data, f.Start, f.End)
}

// ShapeCapture is the REST body. total_logs is the number of packets returned and action is DROP or PASS from
// isDrop: neither is a field of the answer.
func ShapeCapture(data json.RawMessage, start, end time.Time) (json.RawMessage, error) {
	rows, err := rowsOf(data, "ddosTrafficCapture")
	if err != nil {
		return nil, err
	}
	// The query is in whole seconds; the REST route kept only the packets inside the exact window, to the microsecond.
	low, high := start.UnixMicro(), end.UnixMicro()
	logs := make([]obj, 0, len(rows))
	for _, r := range rows {
		if us := r.i64("tsUs"); us < low || us > high {
			continue
		}
		action := "PASS"
		if drop, _ := r["isDrop"].(bool); drop {
			action = "DROP"
		}
		us := r.i64("tsUs")
		logs = append(logs, obj{
			{"timestamp", isoPy(time.Unix(us/1_000_000, (us%1_000_000)*1000))}, {"node", r.nullable("node")},
			{"src_ip", r.str("srcIp")}, {"dst_ip", r.str("dstIp")}, {"src_port", r.num("srcPort")}, {"dst_port", r.num("dstPort")},
			{"protocol", r.str("protocol")}, {"action", action}, {"mitigation_name", r.nullable("mitigationName")},
			{"is_drop", r["isDrop"]}, {"packet_len", r.num("packetLen")}, {"ttl", r.num("ttl")}, {"sample_rate", r.nullable("sampleRate")},
			{"tcp_flags", r.nullable("tcpFlags")}, {"icmp_type", r.nullable("icmpType")}, {"icmp_code", r.nullable("icmpCode")},
			{"src_country", nilIfEmpty(r.str("srcCountry"))}, {"payload_len", r.nullable("payloadLen")}, {"payload", r.nullable("payload")},
		})
	}
	return marshal(obj{{"start_time", isoPy(start)}, {"end_time", isoPy(end)}, {"total_logs", len(logs)}, {"logs", logs}})
}

var statsIntervals = map[string]string{"10s": "S10", "30s": "S30", "1m": "M1", "5m": "M5", "15m": "M15", "1h": "H1"}

// StatsVars builds the DdosStatsFilter variable; interval is the text of the REST route (10s, 30s, 1m, 5m, 15m, 1h).
func StatsVars(start, end time.Time, ips []string, interval string) (map[string]any, error) {
	enum, ok := statsIntervals[interval]
	if !ok {
		return nil, badInput("invalid interval %q: use 10s, 30s, 1m, 5m, 15m or 1h", interval)
	}
	filter := map[string]any{"startTime": start.Unix(), "endTime": endUnix(end), "interval": enum}
	if len(ips) > 0 {
		filter["destinationIps"] = ips
	}
	return map[string]any{"filter": filter}, nil
}

// Stats reads POST /ddos-mitigation/traffic-capture/stats.
func Stats(ctx context.Context, c *api.Client, start, end time.Time, ips []string, interval string) (json.RawMessage, error) {
	vars, err := StatsVars(start, end, ips, interval)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryDdosStats, vars)
	if err != nil {
		return nil, err
	}
	return ShapeStats(data, start, end, interval)
}

// ShapeStats derives what the REST route computed from the buckets: the per-second rates (count over
// intervalSeconds, bytes times 8 over it) and the totals. total_* are null when the edge side did not answer.
func ShapeStats(data json.RawMessage, start, end time.Time, interval string) (json.RawMessage, error) {
	s, err := objOf(data, "ddosTrafficStats")
	if err != nil {
		return nil, err
	}
	secs := float64(s.i64("intervalSeconds"))
	if secs <= 0 {
		secs = 1
	}
	_, edgeAvailable := s["edge"].([]any)

	scrubber := map[int64]row{}
	for _, r := range s.list("scrubber") {
		scrubber[r.i64("ts")] = r
	}
	merged := s.list("buckets")
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].i64("ts") < merged[j].i64("ts") })

	var totalPass, totalDrop, totalPackets, droppedPackets int64
	buckets := make([]obj, 0, len(merged))
	for _, m := range merged {
		sc := scrubber[m.i64("ts")]
		passCount, dropCount := m.i64("passCount"), sc.i64("dropCount")
		passBytes, dropBytes := m.i64("passBytes"), sc.i64("dropBytes")
		droppedCount, droppedBytes := m.i64("droppedCount"), m.i64("droppedBytes")
		totalCount, totalBytes := m.i64("totalCount"), m.i64("totalBytes")
		totalPass += passCount
		totalDrop += dropCount
		droppedPackets += droppedCount
		var tc, tb, tpps, tbps any
		if edgeAvailable {
			totalPackets += totalCount
			tc, tb = totalCount, totalBytes
			tpps, tbps = round2(float64(totalCount)/secs), round2(float64(totalBytes)*8/secs)
		}
		buckets = append(buckets, obj{
			{"timestamp", isoPy(time.Unix(m.i64("ts"), 0))},
			{"pass_count", passCount}, {"drop_count", dropCount}, {"pass_bytes", passBytes}, {"drop_bytes", dropBytes},
			{"pass_pps", round2(float64(passCount) / secs)}, {"drop_pps", round2(float64(dropCount) / secs)},
			{"pass_bps", round2(float64(passBytes) * 8 / secs)}, {"drop_bps", round2(float64(dropBytes) * 8 / secs)},
			{"total_count", tc}, {"total_bytes", tb}, {"total_pps", tpps}, {"total_bps", tbps},
			{"dropped_count", droppedCount}, {"dropped_bytes", droppedBytes},
			{"dropped_pps", round2(float64(droppedCount) / secs)}, {"dropped_bps", round2(float64(droppedBytes) * 8 / secs)},
		})
	}
	var packets any
	if edgeAvailable {
		packets = totalPackets
	}
	return marshal(obj{{"start_time", isoPy(start)}, {"end_time", isoPy(end)}, {"interval", interval}, {"total_pass", totalPass},
		{"total_drop", totalDrop}, {"total_packets", packets}, {"dropped_packets", droppedPackets}, {"edge_available", edgeAvailable}, {"buckets", buckets}})
}

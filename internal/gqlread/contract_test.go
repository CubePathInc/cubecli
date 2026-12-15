package gqlread

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Contract tests: for every route cubecli moved from REST to GraphQL, the recorded GraphQL answer
// (internal/testdata/restshape/<id>/graphql.response.json, copied from cubepath-graphql) goes through the Shape*
// function and must give the recorded REST body (rest.response.json). The request side is checked too: the REST
// parameters of rest.request.json must give the variables of graphql.variables.json.
//
// `omit` lists the keys of the REST body that GraphQL has no field for (see docs/graphql-reads.md); a test fails if
// a key not listed there differs.

const fixtures = "../testdata/restshape"

func readJSON(t *testing.T, path string) any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func readRaw(t *testing.T, id, name string) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtures, id, name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func fixtureData(t *testing.T, id string) json.RawMessage {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(readRaw(t, id, "graphql.response.json"), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}

// request is rest.request.json.
type request struct {
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Query  map[string]any `json:"query"`
	Body   map[string]any `json:"body"`
}

func readRequest(t *testing.T, id string) request {
	t.Helper()
	var r request
	if err := json.Unmarshal(readRaw(t, id, "rest.request.json"), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r request) intq(k string) int {
	if v, ok := r.Query[k].(float64); ok {
		return int(v)
	}
	return 0
}

func (r request) strq(k string) string {
	v, _ := r.Query[k].(string)
	return v
}

var uuidInPath = regexp.MustCompile(`^/(?:cdn/zones|kubernetes|object-storage/event-destinations)/([^/]+)`)

func (r request) uuid(t *testing.T) string {
	t.Helper()
	m := uuidInPath.FindStringSubmatch(r.Path)
	if m == nil {
		t.Fatalf("no uuid in %s", r.Path)
	}
	return m[1]
}

// stripNull drops null members (a variable sent as null is not sent).
func stripNull(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if e != nil {
				out[k] = stripNull(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = stripNull(e)
		}
		return out
	}
	return v
}

// jsonOf round-trips v so numbers become float64 like the decoded fixture.
func jsonOf(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertVars(t *testing.T, id string, got map[string]any, drop ...string) {
	t.Helper()
	want := stripNull(readJSON(t, filepath.Join(fixtures, id, "graphql.variables.json"))).(map[string]any)
	for _, k := range drop {
		delete(want, k)
	}
	if g := jsonOf(t, got); !reflect.DeepEqual(g, want) {
		t.Errorf("%s: variables\n got  %v\n want %v", id, g, want)
	}
}

func normalize(s string) string { return strings.Join(strings.Fields(s), " ") }

// assertQuery checks that the query of the command is the one the fixture was recorded with.
func assertQuery(t *testing.T, id, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join(fixtures, id, "graphql.query.graphql"))
	if err != nil {
		t.Fatal(err)
	}
	if normalize(got) != normalize(string(want)) {
		t.Errorf("%s: query differs from the fixture\n got  %s\n want %s", id, normalize(got), normalize(string(want)))
	}
}

// selection is the selection set of the root field of a query, normalized: what the answer carries, whatever the
// name of the operation and the variables it declares.
func selection(t *testing.T, query, field string) string {
	t.Helper()
	q := normalize(query)
	i := strings.Index(q, field+"(")
	if i < 0 {
		t.Fatalf("no field %s in %s", field, q)
	}
	j := strings.Index(q[i:], ") {")
	if j < 0 {
		t.Fatalf("no selection after %s in %s", field, q)
	}
	return q[i+j+2:]
}

// assertSelection checks that the query of the command selects what the fixture's query selects, for a command whose
// query declares more variables than the recorded one.
func assertSelection(t *testing.T, id, field, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join(fixtures, id, "graphql.query.graphql"))
	if err != nil {
		t.Fatal(err)
	}
	if g, w := selection(t, got, field), selection(t, string(want), field); g != w {
		t.Errorf("%s: selection differs from the fixture\n got  %s\n want %s", id, g, w)
	}
}

// assertBody compares the shaped body with the REST body without the omitted keys, and after tweak.
func assertBody(t *testing.T, id string, got json.RawMessage, omit []string, tweak func(rest map[string]any)) {
	t.Helper()
	rest := readJSON(t, filepath.Join(fixtures, id, "rest.response.json"))
	var gotV any
	if err := json.Unmarshal(got, &gotV); err != nil {
		t.Fatalf("%s: output is not JSON: %v\n%s", id, err, got)
	}
	if m, ok := rest.(map[string]any); ok {
		for _, k := range omit {
			if _, there := m[k]; !there {
				t.Errorf("%s: omit lists %q, which the REST body does not have", id, k)
			}
			delete(m, k)
		}
		if tweak != nil {
			tweak(m)
		}
	}
	if !reflect.DeepEqual(gotV, rest) {
		g, _ := json.MarshalIndent(gotV, "", " ")
		w, _ := json.MarshalIndent(rest, "", " ")
		t.Errorf("%s: body differs\n got:\n%s\n want:\n%s", id, g, w)
	}
}

var windowKeys = []string{"domain", "from", "to"}

func TestContractCDNMetrics(t *testing.T) {
	t.Run("summary", func(t *testing.T) {
		id := "cdn-metrics-summary"
		r := readRequest(t, id)
		zone, minutes := r.uuid(t), r.intq("minutes")
		assertVars(t, id, SummaryVars(zone, minutes), "compare")
		got, err := ShapeSummary(fixtureData(t, id), zone, minutes)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, []string{"domain"}, nil)
	})
	t.Run("requests", func(t *testing.T) {
		id := "cdn-metrics-requests"
		r := readRequest(t, id)
		zone, minutes, interval := r.uuid(t), r.intq("minutes"), r.intq("interval_seconds")
		assertQuery(t, id, queryRequests)
		assertVars(t, id, zoneIntervalVars(zone, minutes, interval))
		got, err := ShapeRequests(fixtureData(t, id), zone, minutes, interval)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, windowKeys, nil)
	})
	t.Run("bandwidth-time", func(t *testing.T) {
		id := "cdn-metrics-bandwidth-time"
		r := readRequest(t, id)
		zone, minutes, interval := r.uuid(t), r.intq("minutes"), r.intq("interval_seconds")
		assertQuery(t, id, queryBandwidthTime)
		assertVars(t, id, zoneIntervalVars(zone, minutes, interval))
		got, err := ShapeBandwidthTime(fixtureData(t, id), zone, minutes, interval)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, windowKeys, nil)
	})
	t.Run("bandwidth-region", func(t *testing.T) {
		id := "cdn-metrics-bandwidth-region"
		r := readRequest(t, id)
		zone, minutes := r.uuid(t), r.intq("minutes")
		assertQuery(t, id, queryBandwidthRegion)
		assertVars(t, id, zoneVars(zone, minutes))
		got, err := ShapeBandwidthRegion(fixtureData(t, id), zone, minutes)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, windowKeys, nil)
	})
	t.Run("cache", func(t *testing.T) {
		id := "cdn-metrics-cache"
		r := readRequest(t, id)
		zone, minutes, interval := r.uuid(t), r.intq("minutes"), r.intq("interval_seconds")
		assertQuery(t, id, queryCache)
		assertVars(t, id, zoneIntervalVars(zone, minutes, interval))
		got, err := ShapeCache(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, []string{"from", "to"}, nil)
	})
	t.Run("status-codes", func(t *testing.T) {
		id := "cdn-metrics-status-codes"
		r := readRequest(t, id)
		zone, minutes := r.uuid(t), r.intq("minutes")
		assertQuery(t, id, queryStatusCodes)
		assertVars(t, id, zoneVars(zone, minutes))
		got, err := ShapeStatusCodes(fixtureData(t, id), zone, minutes)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, windowKeys, nil)
	})
}

func TestContractCDNLists(t *testing.T) {
	cases := []struct {
		kind, id string
		omit     []string
		tweak    func(rest map[string]any)
	}{
		{"top-urls", "cdn-metrics-top-urls", windowKeys, nil},
		{"top-countries", "cdn-metrics-top-countries", windowKeys, func(rest map[string]any) {
			// The fixture names the countries, the REST handler fills country_name with the code
			// (cdn_endpoints.py: "country_name": r["country"]), and so does the client.
			for _, row := range rest["data"].([]any) {
				m := row.(map[string]any)
				m["country_name"] = m["country_code"]
			}
		}},
		{"top-asn", "cdn-metrics-top-asn", windowKeys, nil},
		{"top-user-agents", "cdn-metrics-top-user-agents", windowKeys, nil},
		{"blocked", "cdn-metrics-blocked", windowKeys, nil},
		{"pops", "cdn-metrics-pops", windowKeys, nil},
		{"file-extensions", "cdn-metrics-file-extensions", []string{"from", "to"}, nil},
		{"top-ja4", "cdn-metrics-top-ja4", windowKeys, nil},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			r := readRequest(t, c.id)
			zone, minutes, limit := r.uuid(t), r.intq("minutes"), r.intq("limit")
			assertQuery(t, c.id, ListQuery(c.kind))
			assertVars(t, c.id, ListVars(c.kind, zone, minutes, limit))
			got, err := ShapeList(c.kind, fixtureData(t, c.id), zone, minutes)
			if err != nil {
				t.Fatal(err)
			}
			assertBody(t, c.id, got, c.omit, c.tweak)
		})
	}
	if len(cases) != len(lists) {
		t.Errorf("%d lists, %d contract cases", len(lists), len(cases))
	}
}

func TestContractSecurity(t *testing.T) {
	t.Run("events", func(t *testing.T) {
		id := "cdn-security-events"
		r := readRequest(t, id)
		zone := r.uuid(t)
		vars, err := EventsVars(EventsParams{Zone: zone, Minutes: r.intq("minutes"), Limit: r.intq("limit")}, nil)
		if err != nil {
			t.Fatal(err)
		}
		// The command's query also declares $after and $filter; what it selects is the fixture's selection.
		assertSelection(t, id, "cdnSecurityEvents", queryEvents)
		assertVars(t, id, vars)
		got, err := ShapeEvents(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("top", func(t *testing.T) {
		id := "cdn-security-analytics"
		r := readRequest(t, id)
		zone, minutes := r.uuid(t), r.intq("minutes")
		vars := zoneVars(zone, minutes)
		vars["by"], vars["limit"] = securityTopByEnum[r.strq("by")], r.intq("limit")
		assertQuery(t, id, querySecurityTop)
		assertVars(t, id, vars)
		got, err := ShapeSecurityTop(fixtureData(t, id), zone, minutes, r.strq("by"))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, []string{"domain", "visitor_data_visible"}, nil)
	})
	t.Run("top by rule", func(t *testing.T) {
		id := "cdn-security-analytics-rule"
		r := readRequest(t, id)
		zone, minutes := r.uuid(t), r.intq("minutes")
		vars := zoneVars(zone, minutes)
		vars["by"], vars["limit"] = securityTopByEnum[r.strq("by")], r.intq("limit")
		assertVars(t, id, vars)
		// The fixture's query also asks for resolvedRule, which the REST body has no key for: the command sends the
		// query of every dimension, the same selection without it, and gets the same rows without it.
		const resolvedRule = "resolvedRule { kind uuid name type } "
		want, err := os.ReadFile(filepath.Join(fixtures, id, "graphql.query.graphql"))
		if err != nil {
			t.Fatal(err)
		}
		if g, w := selection(t, querySecurityTop, "cdnSecurityTop"), strings.Replace(selection(t, string(want), "cdnSecurityTop"), resolvedRule, "", 1); g != w {
			t.Errorf("%s: selection without resolvedRule differs\n got  %s\n want %s", id, g, w)
		}
		var top struct {
			Rows []map[string]any `json:"cdnSecurityTop"`
		}
		if err := json.Unmarshal(fixtureData(t, id), &top); err != nil {
			t.Fatal(err)
		}
		for _, row := range top.Rows {
			delete(row, "resolvedRule")
		}
		data, _ := json.Marshal(map[string]any{"cdnSecurityTop": top.Rows})
		got, err := ShapeSecurityTop(data, zone, minutes, r.strq("by"))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, []string{"domain", "visitor_data_visible"}, nil)
	})
	t.Run("waf", func(t *testing.T) {
		id := "cdn-metrics-waf"
		r := readRequest(t, id)
		assertQuery(t, id, queryWaf)
		assertVars(t, id, zoneVars(r.uuid(t), r.intq("minutes")))
		got, err := ShapeWaf(fixtureData(t, id), r.intq("minutes"))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("waf-events", func(t *testing.T) {
		id := "cdn-metrics-waf-events"
		r := readRequest(t, id)
		assertVars(t, id, WafEventsVars(r.uuid(t), r.intq("minutes"), r.intq("limit"), r.intq("min_score"), ""))
		got, err := ShapeWafEvents(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, []string{"visitor_data_visible"}, nil)
	})
}

func parseTime(t *testing.T, v any) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, v.(string))
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestContractDDoS(t *testing.T) {
	t.Run("capture", func(t *testing.T) {
		id := "ddos-traffic-capture"
		r := readRequest(t, id)
		f := CaptureFilter{Start: parseTime(t, r.Body["start_time"]), End: parseTime(t, r.Body["end_time"]),
			DestinationIP: r.Body["destination_ip"].(string), IncludeProtocols: []string{"UDP", "TCP"}, Limit: int(r.Body["limit"].(float64))}
		assertQuery(t, id, queryDdosCapture)
		assertVars(t, id, CaptureVars(f))
		got, err := ShapeCapture(fixtureData(t, id), f.Start, f.End)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("stats", func(t *testing.T) {
		id := "ddos-traffic-stats"
		r := readRequest(t, id)
		start, end := parseTime(t, r.Body["start_time"]), parseTime(t, r.Body["end_time"])
		interval := r.Body["interval"].(string)
		vars, err := StatsVars(start, end, []string{"192.0.2.50"}, interval)
		if err != nil {
			t.Fatal(err)
		}
		assertQuery(t, id, queryDdosStats)
		assertVars(t, id, vars)
		got, err := ShapeStats(fixtureData(t, id), start, end, interval)
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
}

func TestContractKubernetes(t *testing.T) {
	t.Run("cluster", func(t *testing.T) {
		id := "kubernetes-metrics"
		r := readRequest(t, id)
		enum, err := TimeRangeEnum(r.strq("time_range"))
		if err != nil {
			t.Fatal(err)
		}
		assertQuery(t, id, queryK8sCluster)
		assertVars(t, id, map[string]any{"uuid": r.uuid(t), "range": enum})
		got, err := ShapeClusterMetrics(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("node", func(t *testing.T) {
		id := "kubernetes-node-metrics"
		r := readRequest(t, id)
		enum, _ := TimeRangeEnum(r.strq("time_range"))
		assertVars(t, id, map[string]any{"uuid": r.uuid(t), "range": enum})
		// The fixture does not select allocatable (its note says cpu_m is cpu_usage * 2000, the node having 2000 m):
		// the command asks for it, so the answer is the fixture with it added.
		var top map[string]any
		if err := json.Unmarshal(fixtureData(t, id), &top); err != nil {
			t.Fatal(err)
		}
		node := top["kubernetesCluster"].(map[string]any)["nodes"].([]any)[0].(map[string]any)
		node["allocatable"] = map[string]any{"cpuM": 2000}
		withAllocatable, _ := json.Marshal(top)
		got, err := ShapeNodeMetrics(withAllocatable, "worker-1")
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
		if _, err := ShapeNodeMetrics(withAllocatable, "no-such-node"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("a node that does not exist must be a 404, got %v", err)
		}
	})
}

func TestContractManagedDatabase(t *testing.T) {
	t.Run("metrics", func(t *testing.T) {
		id := "managed-database-metrics"
		r := readRequest(t, id)
		vars, err := MDBMetricsVars("5b4a3928-1716-4504-b3a2-918273645546", r.strq("time_range"), strings.Split(r.strq("metrics"), ","))
		if err != nil {
			t.Fatal(err)
		}
		assertQuery(t, id, queryMDBMetrics)
		assertVars(t, id, vars)
		got, err := ShapeMDBMetrics(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("detail", func(t *testing.T) {
		id := "managed-database-detail"
		assertQuery(t, id, queryMDBState)
		assertVars(t, id, map[string]any{"uuid": "5b4a3928-1716-4504-b3a2-918273645546"})
		got, err := ShapeMDBState(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("merge keeps the order and the rest of the detail", func(t *testing.T) {
		got, err := MergeDetail(json.RawMessage(`{"uuid":"u","engine_version":"x","name":"n","nodes":[1]}`), json.RawMessage(`{"engine_version":"8.4.1","health":null,"nodes":[]}`))
		if err != nil || string(got) != `{"uuid":"u","engine_version":"8.4.1","name":"n","nodes":[],"health":null}` {
			t.Fatalf("%s %v", got, err)
		}
	})
	t.Run("not found and the store down", func(t *testing.T) {
		if _, err := ShapeMDBMetrics(json.RawMessage(`{"managedDatabase":null}`)); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("err %v", err)
		}
		got, err := ShapeMDBState(json.RawMessage(`{"managedDatabase":{"engineVersion":null,"metricsAvailable":false,"health":null,"nodes":[]}}`))
		if err != nil || string(got) != `{"engine_version":null,"health":null,"metrics_available":false,"nodes":[]}` {
			t.Errorf("%s %v", got, err)
		}
	})
	t.Run("details of the other engines", func(t *testing.T) {
		got, err := ShapeMDBState(json.RawMessage(`{"managedDatabase":{"engineVersion":"25.8","metricsAvailable":true,"nodes":[],"health":{"polledAt":5,"up":true,"role":null,"version":"25.8","uptimeS":1,"connections":4,"maxConnections":10,"threadsRunning":0,"dataBytes":9,"latencyMs":1,"errorKind":"","nodesTotal":null,"nodesUp":null,"details":{"queriesRunning":2,"mergesRunning":0,"rdbBgsaveOk":null,"aofWriteOk":true}}}}`))
		if err != nil || !strings.Contains(string(got), `"role":null`) || !strings.Contains(string(got), `"nodes_total":null`) ||
			!strings.Contains(string(got), `"details":{"aof_write_ok":true,"queries_running":2,"merges_running":0}`) {
			t.Errorf("%s %v", got, err)
		}
	})
}

func TestContractObjectStorage(t *testing.T) {
	t.Run("usage", func(t *testing.T) {
		id := "object-storage-usage"
		r := readRequest(t, id)
		assertQuery(t, id, queryUsage)
		assertVars(t, id, UsageVars(UsageParams{Period: r.strq("period")}))
		got, err := ShapeUsage(fixtureData(t, id))
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
	t.Run("deliveries", func(t *testing.T) {
		id := "object-storage-event-deliveries"
		r := readRequest(t, id)
		p := DeliveriesParams{Destination: r.uuid(t), Limit: r.intq("limit")}
		assertQuery(t, id, queryDeliveries)
		assertVars(t, id, DeliveriesVars(p))
		got, err := ShapeDeliveries(fixtureData(t, id), p.Limit, map[string]string{"a1b2c3d4-0000-4000-8000-00000000b001": "assets-prod"})
		if err != nil {
			t.Fatal(err)
		}
		assertBody(t, id, got, nil, nil)
	})
}

// TestEveryRouteOfCubecliHasACase fails when a route of the index with cubecli as a consumer is neither tested
// above nor listed as not used by a command.
func TestEveryRouteOfCubecliHasACase(t *testing.T) {
	covered := map[string]string{
		"cdn-metrics-summary": "", "cdn-metrics-requests": "", "cdn-metrics-bandwidth-time": "", "cdn-metrics-bandwidth-region": "",
		"cdn-metrics-cache": "", "cdn-metrics-status-codes": "", "cdn-metrics-top-urls": "", "cdn-metrics-top-countries": "",
		"cdn-metrics-top-asn": "", "cdn-metrics-top-user-agents": "", "cdn-metrics-blocked": "", "cdn-metrics-pops": "",
		"cdn-metrics-file-extensions": "", "cdn-metrics-top-ja4": "", "cdn-metrics-waf": "", "cdn-metrics-waf-events": "",
		"cdn-security-events": "", "cdn-security-analytics": "", "cdn-security-analytics-rule": "", "ddos-traffic-capture": "", "ddos-traffic-stats": "",
		"kubernetes-metrics": "", "kubernetes-node-metrics": "", "object-storage-usage": "", "object-storage-event-deliveries": "",
		"cdn-security-timeline":    "cubecli has no command for the security timeline",
		"managed-database-metrics": "", "managed-database-detail": "",
	}
	var index struct {
		Routes []struct {
			ID string `json:"id"`
		} `json:"routes"`
	}
	raw, err := os.ReadFile(filepath.Join(fixtures, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	for _, r := range index.Routes {
		if _, ok := covered[r.ID]; !ok {
			t.Errorf("route %s has no contract case", r.ID)
		}
	}
	if len(index.Routes) != len(covered) {
		t.Errorf("index has %d routes, the test knows %d", len(index.Routes), len(covered))
	}
}

// The four matcher names of a rule and the action of a reason, as matcher_names and action_for_reason of cubepath-api
// (tests/api/test_cdn_security.py). The rule an event names is resolved by the service (resolvedRule).
func TestMatcherNamesAndAction(t *testing.T) {
	const rule = "aaaaaaaa-1111-4222-8333-444444444444"
	if got := MatcherNames(rule); !reflect.DeepEqual(got, []string{"raaaaaaaa", "raaaaaaaa111142228333444444444444", "raaaaaaaa_blk", "raaaaaaaa111142228333444444444444_blk"}) {
		t.Errorf("MatcherNames = %v", got)
	}
	if got := MatcherNames("AAAAAAAA-1111-4222-8333-444444444444"); got[0] != "raaaaaaaa" {
		t.Errorf("MatcherNames lower-cases the uuid: %v", got)
	}
	for reason, want := range map[string]string{"js_challenge": "challenged", "rate_limit": "rate_limited", "connection_limit": "rate_limited",
		"bandwidth_limit": "rate_limited", "blocked_ip": "blocked", "": "blocked"} {
		if got := actionForReason(reason, ""); got != want {
			t.Errorf("actionForReason(%q) = %s", reason, got)
		}
	}
	if got := actionForReason("", "would_x"); got != "monitored" {
		t.Errorf("monitored: %s", got)
	}
	if got := actionForReason("blocked_ip", "would_x"); got != "blocked" {
		t.Errorf("a refused request is not monitored: %s", got)
	}
}

// A monitored event is told by its would reason; its rule is the resolvedRule the service gives (the would rule).
func TestShapeEventsMonitored(t *testing.T) {
	data := json.RawMessage(`{"cdnSecurityEvents":{"events":[{"timestampMs":1795600800000,"clientIp":null,"country":"ES","asn":1,"asnOrg":"x","host":"a.example.com","method":"GET","path":"/","status":200,"userAgent":null,"blockReason":"","rule":"","requestId":"r1","pop":"BCN","ja4":"","wouldRule":"raaaaaaaa","wouldReason":"blocked_ua","botScore":null,"resolvedRule":{"kind":"customer","uuid":"aaaaaaaa-1111-4222-8333-444444444444","name":"","type":"firewall_ua"}}],"nextCursor":null,"visitorDataVisible":false}}`)
	got, err := ShapeEvents(data)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(got, &page); err != nil || len(page.Events) != 1 {
		t.Fatalf("%s %v", got, err)
	}
	e := page.Events[0]
	want := map[string]any{"action": "monitored", "reason": "blocked_ua", "rule_kind": "customer", "rule_uuid": "aaaaaaaa-1111-4222-8333-444444444444",
		"rule_name": "", "rule_type": "firewall_ua", "ja4": nil}
	for k, v := range want {
		if e[k] != v {
			t.Errorf("%s = %v, want %v", k, e[k], v)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	// The cursor of the fixture cdn-security-events.
	const fixture = "eyJ0IjoxNzk2MTE4MDAxMTIwLCJpIjoicmVxLTAwMDItYiJ9"
	ts, id, err := DecodeCursor(fixture)
	if err != nil || ts != 1796118001120 || id != "req-0002-b" {
		t.Fatalf("DecodeCursor = %d %q %v", ts, id, err)
	}
	if got := EncodeCursor(ts, id); got != fixture {
		t.Errorf("EncodeCursor = %s", got)
	}
	for _, bad := range []string{"", "not base64!", "e30", EncodeCursor(1, "bad id with spaces")} {
		if _, _, err := DecodeCursor(bad); err == nil {
			t.Errorf("cursor %q must be refused", bad)
		}
	}
}

func TestEventsVarsFilters(t *testing.T) {
	const rule = "aaaaaaaa-1111-4222-8333-444444444444"
	var checked []string
	rules := func(ruleUUID string) error {
		checked = append(checked, ruleUUID)
		if ruleUUID != rule {
			return errors.New("Rule not found")
		}
		return nil
	}
	vars, err := EventsVars(EventsParams{Zone: "z", Minutes: 60, Limit: 50, Reason: "js_challenge", RuleUUID: rule, Country: "es",
		ASN: 64496, ClientIP: "::ffff:192.0.2.1", PathPrefix: "/admin", Status: 403, RequestID: "req-1"}, rules)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"actions": []string{"blocked", "rate_limited", "challenged"}, "reason": "js_challenge", "ruleNames": MatcherNames(rule),
		"country": "ES", "asn": 64496, "clientIp": "192.0.2.1", "pathPrefix": "/admin", "status": 403, "requestId": "req-1",
	}
	if g, w := jsonOf(t, vars["filter"]), jsonOf(t, want); !reflect.DeepEqual(g, w) {
		t.Errorf("filter\n got  %v\n want %v", g, w)
	}
	for name, p := range map[string]EventsParams{
		"action":  {Zone: "z", Action: "nope"},
		"rule":    {Zone: "z", RuleUUID: "cccccccc-1111-4222-8333-444444444444"},
		"ip":      {Zone: "z", ClientIP: "not an ip"},
		"cursor":  {Zone: "z", Cursor: "garbage"},
		"country": {Zone: "z", Country: "ESP"},
		// The REST route wanted letters too (country.isalpha()).
		"country digits": {Zone: "z", Country: "E1"},
		"country one":    {Zone: "z", Country: "E"},
	} {
		if _, err := EventsVars(p, rules); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	// Two letters are two characters, as len() of Python counts them.
	if v, err := EventsVars(EventsParams{Zone: "z", Country: "ñe"}, nil); err != nil || v["filter"].(map[string]any)["country"] != "ÑE" {
		t.Errorf("two letters: %v %v", v, err)
	}
	if v, _ := EventsVars(EventsParams{Zone: "z", Minutes: 1, Limit: 1}, rules); v["filter"] != nil || v["after"] != nil {
		t.Errorf("no filter, no cursor: %v", v)
	}
	// Among the checks made here, the rule is where the REST route checked it: after the address, before the country and
	// the cursor.
	checked = nil
	if _, err := EventsVars(EventsParams{Zone: "z", ClientIP: "not an ip", RuleUUID: "cccccccc-1111-4222-8333-444444444444"}, rules); err == nil ||
		!strings.Contains(err.Error(), "client IP") || len(checked) != 0 {
		t.Errorf("a bad address is refused before the rule is looked up: %v %v", err, checked)
	}
	if _, err := EventsVars(EventsParams{Zone: "z", Country: "ESP", Cursor: "garbage", RuleUUID: "cccccccc-1111-4222-8333-444444444444"}, rules); err == nil ||
		err.Error() != "Rule not found" {
		t.Errorf("the rule is refused before the country and the cursor: %v", err)
	}
	// Without a check (the pages after the first) the rule only becomes its names.
	checked = nil
	v, err := EventsVars(EventsParams{Zone: "z", RuleUUID: rule}, nil)
	if f, _ := v["filter"].(map[string]any); err != nil || len(checked) != 0 || !reflect.DeepEqual(f["ruleNames"], MatcherNames(rule)) {
		t.Errorf("no check: %v %v %v", v, err, checked)
	}
}

package gqlread

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/CubePathInc/cubecli/internal/api"
)

// `cubecli managed-database metrics` and the health and nodes blocks of `managed-database show`:
// GET /managed-databases/{uuid}/metrics became ManagedDatabase.metrics, and the blocks engine_version, health,
// metrics_available and nodes of GET /managed-databases/{uuid} became the fields of the same name of ManagedDatabase.

const (
	queryMDBMetrics = `query ManagedDatabaseMetrics($uuid: ID!, $range: TimeRange!, $metrics: [String!]) {
  managedDatabase(uuid: $uuid) {
    metrics(range: $range, metrics: $metrics) { start end step series { name unit points { ts value } } }
  }
}`
	queryMDBState = `query ManagedDatabaseState($uuid: ID!) {
  managedDatabase(uuid: $uuid) {
    engineVersion
    metricsAvailable
    health {
      polledAt up role version uptimeS connections maxConnections threadsRunning dataBytes latencyMs errorKind nodesTotal nodesUp
      details { idleInTx lockWaiters longestTxS xidAge walArchiveReady slotRetainedBytes lastArchivedTs memoryUsed memoryMax blockedClients keys connectedReplicas rdbChanges rdbLastSaveTs rdbBgsaveOk aofWriteOk masterLinkOk queriesRunning mergesRunning maxPartsPerPartition memoryTracking memoryResident topics partitions groups lagMax lagTotal logBytes }
    }
    nodes { ordinal status version role up replicationState lagSeconds lagBytes polledAt }
  }
}`
)

// MDBMetricsVars are the variables of the metrics query: the range as the enum, the metric names as a list (none
// is the default list of the engine, so the variable is not sent).
func MDBMetricsVars(uuid, rng string, names []string) (map[string]any, error) {
	enum, err := TimeRangeEnum(rng)
	if err != nil {
		return nil, err
	}
	vars := map[string]any{"uuid": uuid, "range": enum}
	if len(names) > 0 {
		vars["metrics"] = names
	}
	return vars, nil
}

// ManagedDatabaseMetrics reads GET /managed-databases/{uuid}/metrics.
func ManagedDatabaseMetrics(ctx context.Context, c *api.Client, uuid, timeRange string, names []string) (json.RawMessage, error) {
	vars, err := MDBMetricsVars(uuid, timeRange, names)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryMDBMetrics, vars)
	if err != nil {
		return nil, err
	}
	return ShapeMDBMetrics(data)
}

// ShapeMDBMetrics is the REST body: {start, end, step, metrics: {name: [[ts, value], ...]}}.
func ShapeMDBMetrics(data json.RawMessage) (json.RawMessage, error) {
	db, err := managedDatabaseOf(data)
	if err != nil {
		return nil, err
	}
	return envelope(db.obj("metrics"), nil)
}

// ManagedDatabaseState reads the blocks of GET /managed-databases/{uuid} that live in the metrics store.
func ManagedDatabaseState(ctx context.Context, c *api.Client, uuid string) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryMDBState, map[string]any{"uuid": uuid})
	if err != nil {
		return nil, err
	}
	return ShapeMDBState(data)
}

// mdbDetailsKeys are the keys of ManagedDatabaseDetails in schema order, with the key of the REST dict.
var mdbDetailsKeys = [][2]string{
	{"idleInTx", "idle_in_tx"}, {"lockWaiters", "lock_waiters"}, {"longestTxS", "longest_tx_s"}, {"xidAge", "xid_age"},
	{"walArchiveReady", "wal_archive_ready"}, {"slotRetainedBytes", "slot_retained_bytes"}, {"lastArchivedTs", "last_archived_ts"},
	{"memoryUsed", "memory_used"}, {"memoryMax", "memory_max"}, {"blockedClients", "blocked_clients"}, {"keys", "keys"},
	{"connectedReplicas", "connected_replicas"}, {"rdbChanges", "rdb_changes"}, {"rdbLastSaveTs", "rdb_last_save_ts"},
	{"rdbBgsaveOk", "rdb_bgsave_ok"}, {"aofWriteOk", "aof_write_ok"}, {"masterLinkOk", "master_link_ok"},
	{"queriesRunning", "queries_running"}, {"mergesRunning", "merges_running"}, {"maxPartsPerPartition", "max_parts_per_partition"},
	{"memoryTracking", "memory_tracking"}, {"memoryResident", "memory_resident"}, {"topics", "topics"}, {"partitions", "partitions"},
	{"groups", "groups"}, {"lagMax", "lag_max"}, {"lagTotal", "lag_total"}, {"logBytes", "log_bytes"},
}

var mdbHealthKeys = [][2]string{
	{"polledAt", "polled_at"}, {"up", "up"}, {"role", "role"}, {"version", "version"}, {"uptimeS", "uptime_s"},
	{"connections", "connections"}, {"maxConnections", "max_connections"}, {"threadsRunning", "threads_running"},
	{"dataBytes", "data_bytes"}, {"latencyMs", "latency_ms"}, {"errorKind", "error_kind"}, {"nodesTotal", "nodes_total"},
	{"nodesUp", "nodes_up"},
}

var mdbNodeKeys = [][2]string{
	{"ordinal", "ordinal"}, {"status", "status"}, {"version", "version"}, {"role", "role"}, {"up", "up"},
	{"replicationState", "replication_state"}, {"lagSeconds", "lag_seconds"}, {"lagBytes", "lag_bytes"}, {"polledAt", "polled_at"},
}

// ShapeMDBState is the part of the REST detail that GraphQL carries: {engine_version, health, metrics_available, nodes}
// with the keys and types of ManagedDatabaseOut. `details` is a dict of the keys the engine has (the null ones of the
// flat GraphQL type are left out); health is null while the instance was never polled or the metrics are down.
func ShapeMDBState(data json.RawMessage) (json.RawMessage, error) {
	db, err := managedDatabaseOf(data)
	if err != nil {
		return nil, err
	}
	var health any
	if h, ok := db["health"].(map[string]any); ok {
		hr := row(h)
		o := obj{}
		for _, k := range mdbHealthKeys {
			o = append(o, kv{k[1], hr.nullable(k[0])})
		}
		var details any
		if d, ok := hr["details"].(map[string]any); ok {
			do := obj{}
			for _, k := range mdbDetailsKeys {
				if v := d[k[0]]; v != nil {
					do = append(do, kv{k[1], v})
				}
			}
			details = do
		}
		health = append(o, kv{"details", details})
	}
	nodes := make([]any, 0)
	for _, n := range db.list("nodes") {
		o := obj{}
		for _, k := range mdbNodeKeys {
			o = append(o, kv{k[1], n.nullable(k[0])})
		}
		nodes = append(nodes, o)
	}
	available := true
	if b, ok := db["metricsAvailable"].(bool); ok {
		available = b
	}
	return marshal(obj{
		{"engine_version", db.nullable("engineVersion")},
		{"health", health},
		{"metrics_available", available},
		{"nodes", nodes},
	})
}

// managedDatabaseOf is the instance of the answer; null is the 404 of the REST route.
func managedDatabaseOf(data json.RawMessage) (row, error) {
	var top map[string]any
	if err := decode(data, &top); err != nil {
		return nil, err
	}
	db, ok := top["managedDatabase"].(map[string]any)
	if !ok {
		return nil, &api.APIError{StatusCode: 404, Detail: "Managed database not found"}
	}
	return row(db), nil
}

// MergeDetail puts the blocks of ShapeMDBState into the REST detail: a key the detail already has keeps its place, the
// others go at the end. The rest of the detail (name, plan, endpoint, backups...) is not touched.
func MergeDetail(detail, state json.RawMessage) (json.RawMessage, error) {
	keys, vals, err := topLevel(detail)
	if err != nil {
		return nil, err
	}
	skeys, svals, err := topLevel(state)
	if err != nil {
		return nil, err
	}
	for i, k := range skeys {
		at := -1
		for j, have := range keys {
			if have == k {
				at = j
				break
			}
		}
		if at >= 0 {
			vals[at] = svals[i]
		} else {
			keys, vals = append(keys, k), append(vals, svals[i])
		}
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		out.Write(kb)
		out.WriteByte(':')
		out.Write(vals[i])
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// topLevel splits a JSON object into its keys, in order, and their raw values.
func topLevel(raw json.RawMessage) ([]string, []json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, &api.APIError{StatusCode: 502, Detail: "unexpected answer: " + strings.TrimSpace(string(raw))}
	}
	var keys []string
	var vals []json.RawMessage
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		keys, vals = append(keys, t.(string)), append(vals, v)
	}
	return keys, vals, nil
}

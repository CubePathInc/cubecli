package manageddatabase

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func ok(status int, body string) cmdtest.Responder {
	return func(m, p string) (int, string) { return status, body }
}

func TestEngines(t *testing.T) {
	body := `[{"engine":"clickhouse","label":"ClickHouse","versions":["25.8"],"topology":"replication","node_counts":[1,3],"default_port":9440,"object_types":["database","user"],"features":{"point_in_time":false,"allowed_cidrs":true}},
{"engine":"kafka","label":"Apache Kafka","versions":["4.0"],"topology":"cluster","node_counts":[1,3],"default_port":9093,"object_types":["user","topic","acl"],"features":{"point_in_time":true,"allowed_cidrs":true}}]`
	out, reqs, err := cmdtest.Run(t, NewCmd(), ok(200, body), "engines")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/managed-databases/engines" {
		t.Fatalf("got %+v", r)
	}
	for _, want := range []string{"clickhouse", "kafka", "topic, acl", "9440"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

func TestPlansEngineFlagIsNotLimited(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(200, `[]`), "plans", "--engine", "clickhouse")
	if err != nil {
		t.Fatal(err)
	}
	if got := cmdtest.Last(reqs).Path; got != "/managed-database-plans/?engine=clickhouse" {
		t.Fatalf("got %s", got)
	}
}

func TestCreateAllowedCIDRs(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-1","status":"provisioning"}`),
		"create", "--name", "events", "--engine", "kafka", "--version", "4.0", "--plan", "p", "--project", "1", "--allowed-cidrs", "203.0.113.0/24,198.51.100.7/32")
	if err != nil {
		t.Fatal(err)
	}
	got := cmdtest.Last(reqs).Obj()["allowed_cidrs"]
	if !reflect.DeepEqual(got, []interface{}{"203.0.113.0/24", "198.51.100.7/32"}) {
		t.Fatalf("allowed_cidrs %v", got)
	}
	_, reqs, _ = cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-1","status":"provisioning"}`),
		"create", "--name", "events", "--engine", "kafka", "--version", "4.0", "--plan", "p", "--project", "1")
	if _, has := cmdtest.Last(reqs).Obj()["allowed_cidrs"]; has {
		t.Fatal("allowed_cidrs sent without the flag")
	}
}

func TestUpdateAllowedCIDRs(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", "203.0.113.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if got := cmdtest.Last(reqs).Obj()["allowed_cidrs"]; !reflect.DeepEqual(got, []interface{}{"203.0.113.0/24"}) {
		t.Fatalf("got %v", got)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--any-address")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if v, has := b["allowed_cidrs"]; !has || v != nil {
		t.Fatalf("want explicit null, got %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", "1.2.3.0/24", "--any-address"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v", err)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", ""); err == nil || len(reqs) != 0 {
		t.Fatalf("empty list must not be sent, got %v", err)
	}
}

func TestCreateAndUpdateAllowedLists(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-1","status":"provisioning"}`),
		"create", "--name", "db", "--engine", "mysql", "--version", "9.7", "--plan", "p", "--project", "1", "--allowed-lists", "l1,l2")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if !reflect.DeepEqual(b["allowed_cidr_lists"], []interface{}{"l1", "l2"}) {
		t.Fatalf("allowed_cidr_lists %v", b["allowed_cidr_lists"])
	}
	if _, has := b["allowed_cidrs"]; has {
		t.Fatal("allowed_cidrs sent without the flag")
	}
	_, reqs, _ = cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-1"}`),
		"create", "--name", "db", "--engine", "mysql", "--version", "9.7", "--plan", "p", "--project", "1")
	if _, has := cmdtest.Last(reqs).Obj()["allowed_cidr_lists"]; has {
		t.Fatal("allowed_cidr_lists sent without the flag")
	}

	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-lists", "l1")
	if err != nil {
		t.Fatal(err)
	}
	b = cmdtest.Last(reqs).Obj()
	if !reflect.DeepEqual(b["allowed_cidr_lists"], []interface{}{"l1"}) {
		t.Fatalf("got %v", b)
	}
	if _, has := b["allowed_cidrs"]; has {
		t.Fatal("typed networks must stay untouched")
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-lists", "")
	if err != nil {
		t.Fatal(err)
	}
	b = cmdtest.Last(reqs).Obj()
	if v, has := b["allowed_cidr_lists"]; !has || v != nil {
		t.Fatalf("want explicit null for the lists, got %v", b)
	}
	if _, has := b["allowed_cidrs"]; has {
		t.Fatal("detaching the lists must keep the typed networks")
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--any-address")
	if err != nil {
		t.Fatal(err)
	}
	b = cmdtest.Last(reqs).Obj()
	if v, has := b["allowed_cidr_lists"]; !has || v != nil {
		t.Fatalf("--any-address must clear the lists too, got %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-lists", "l1", "--any-address"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v", err)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", "203.0.113.0/24", "--allowed-lists", "l1")
	if err != nil {
		t.Fatal(err)
	}
	b = cmdtest.Last(reqs).Obj()
	if len(b) != 2 {
		t.Fatalf("both fields expected, got %v", b)
	}
	// Empty typed networks next to lists drops the typed part and keeps the lists.
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", "", "--allowed-lists", "l1")
	if err != nil {
		t.Fatal(err)
	}
	b = cmdtest.Last(reqs).Obj()
	if v, has := b["allowed_cidrs"]; !has || v != nil || b["allowed_cidr_lists"] == nil {
		t.Fatalf("want typed cleared and lists kept, got %v", b)
	}
	// Clearing both parts this way would open the database: refused.
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--allowed-cidrs", "", "--allowed-lists", ""); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v", err)
	}
}

func TestShowAllowedLists(t *testing.T) {
	body := `{"uuid":"md-1","project_id":1,"name":"k","engine":"mysql","version":"9.7","topology":"single","replicas":1,"status":"active",
"plan":{"name":"p"},"location":{"location_name":"bcn-1"},"allowed_cidrs":null,"allowed_cidr_lists":["list-uuid-1"],"allowed_cidrs_effective":["198.51.100.0/24"]}`
	state := `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":true,"health":null,"nodes":[]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"list-uuid-1", "198.51.100.0/24", "Allowed (effective)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "any address") {
		t.Fatalf("a database restricted by a list is not open: %s", out)
	}
}

func TestScaleConfirm(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "scale", "md-1", "--replicas", "1", "--confirm-data-redundancy-loss")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if b["replicas"] != 1.0 || b["confirm_data_redundancy_loss"] != true {
		t.Fatalf("body %v", b)
	}
	_, reqs, _ = cmdtest.Run(t, NewCmd(), nil, "scale", "md-1", "--replicas", "1")
	if _, has := cmdtest.Last(reqs).Obj()["confirm_data_redundancy_loss"]; has {
		t.Fatal("confirmation sent without the flag")
	}
}

func TestShowClickHouseService(t *testing.T) {
	body := `{"uuid":"md-1","project_id":12,"name":"ch","label":null,"engine":"clickhouse","version":"25.8","topology":"replication","replicas":3,"status":"active",
"endpoint_host":"abcd.cubemdb.io","endpoint_port":9440,
"plan":{"uuid":"p","name":"mdb-1","cpu":2,"memory_gb":4,"storage_gb":50,"price_per_hour":0.01},
"location":{"location_name":"bcn-1"},"backup_retention_days":7,"billing_type":"hourly","protected":false,"updated_at":"2026-12-10T10:00:00",
"allowed_cidrs":["203.0.113.0/24"]}`
	// The nodes and the health come from GraphQL (ManagedDatabase), not from the REST detail.
	state := `{"data":{"managedDatabase":{"engineVersion":"25.8.1","metricsAvailable":true,
"health":{"polledAt":1,"up":true,"role":null,"version":"25.8.1","uptimeS":10,"connections":12,"maxConnections":null,"threadsRunning":0,"dataBytes":null,"latencyMs":3,"errorKind":"","nodesTotal":null,"nodesUp":null,"details":null},
"nodes":[{"ordinal":0,"status":"active","version":"25.8.1","role":null,"up":true,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":null},
{"ordinal":1,"status":"active","version":"25.8.1","role":null,"up":true,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":null},
{"ordinal":2,"status":"active","version":"25.8.1","role":null,"up":true,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":null}]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"up, 12 connections, 3 ms", "203.0.113.0/24", "25.8.1", "n2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "nodes up") || strings.Contains(out, "primary") {
		t.Fatalf("a service without node health must not print node counts: %s", out)
	}
}

func TestShowOpenToAnyAddressAndDown(t *testing.T) {
	body := `{"uuid":"md-1","project_id":1,"name":"k","engine":"kafka","version":"4.0","topology":"cluster","replicas":1,"status":"active",
"plan":{"name":"p"},"location":{"location_name":"bcn-1"},"allowed_cidrs":null}`
	state := `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":true,
"health":{"polledAt":1,"up":false,"role":null,"version":null,"uptimeS":0,"connections":null,"maxConnections":null,"threadsRunning":0,"dataBytes":null,"latencyMs":0,"errorKind":"tcp","nodesTotal":null,"nodesUp":null,"details":null},
"nodes":[]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "any address") || !strings.Contains(out, "down (tcp)") {
		t.Fatalf("got %s", out)
	}
}

func TestShowRestoreReport(t *testing.T) {
	body := `{"uuid":"md-1","project_id":1,"name":"k","engine":"kafka","version":"4.0","topology":"cluster","replicas":1,"status":"active",
"plan":{"name":"p"},"location":{"location_name":"bcn-1"},
"restore_report":{"summary":"2 topics restored","topics":[{"name":"orders","records":10,"retention_ms_final":2592000000,"retention_extended":true,"gaps":[{"partition":0,"from_offset":1,"to_offset":2}]}],"warnings":["orders has a gap"]}}`
	state := `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":true,"health":null,"nodes":[]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2 topics restored", "orders", "30 d (extended)", "orders has a gap"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

func TestCredentialsEndpoints(t *testing.T) {
	body := `{"host":"abcd.cubemdb.io","read_host":null,"port":9093,"username":"admin","password":"pw","uri":"abcd.cubemdb.io:9093",
"endpoints":[{"name":"bootstrap","role":"bootstrap","protocol":"kafka","host":"abcd.cubemdb.io","port":9093,"tls":true},{"name":"broker-0","role":"broker","protocol":"kafka","host":"abcd-0.cubemdb.io","port":9093,"tls":true},{"name":"schema-registry","role":"schema_registry","protocol":"https","host":"abcd.cubemdb.io","port":8081,"tls":true}],
"connection_options":{"security_protocol":"SASL_SSL","sasl_mechanism":"SCRAM-SHA-512"}}`
	out, _, err := cmdtest.Run(t, NewCmd(), ok(200, body), "credentials", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bootstrap", "abcd-0.cubemdb.io", "security_protocol", "SCRAM-SHA-512", "https://abcd.cubemdb.io:8081"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

func TestUserCreateLevelAndScope(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"u1","username":"rep","password":"secret-pass","status":"pending","notice":"No access until rules."}`),
		"user", "create", "md-1", "rep", "--access-level", "read", "--database-scope", "sales,logs")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if b["access_level"] != "read" || !reflect.DeepEqual(b["database_scope"], []interface{}{"sales", "logs"}) {
		t.Fatalf("body %v", b)
	}
	if !strings.Contains(out, "No access until rules.") {
		t.Fatalf("notice not shown: %s", out)
	}
	_, reqs, _ = cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"u1","username":"rep","password":"x","status":"pending"}`), "user", "create", "md-1", "rep")
	b = cmdtest.Last(reqs).Obj()
	if _, has := b["access_level"]; has {
		t.Fatalf("level sent without flag: %v", b)
	}
	if _, has := b["database_scope"]; has {
		t.Fatalf("scope sent without flag: %v", b)
	}
}

func TestUserUpdate(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "user", "update", "md-1", "u1", "--access-level", "admin", "--database-scope", "sales")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPatch || r.Path != "/managed-databases/md-1/users/u1" || r.Obj()["access_level"] != "admin" || !reflect.DeepEqual(r.Obj()["database_scope"], []interface{}{"sales"}) {
		t.Fatalf("got %+v", r)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "user", "update", "md-1", "u1", "--all-databases")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if v, has := b["database_scope"]; !has || v != nil || len(b) != 1 {
		t.Fatalf("want only explicit null, got %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "user", "update", "md-1", "u1"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v", err)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "user", "update", "md-1", "u1", "--database-scope", "a", "--all-databases"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v", err)
	}
}

// byPath answers each path with its body, and 404 any other.
func byPath(bodies map[string]string) cmdtest.Responder {
	return func(_, p string) (int, string) {
		if b, has := bodies[p]; has {
			return 200, b
		}
		return 404, `{"detail":"Not found"}`
	}
}

func TestUserListShowsLevel(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), byPath(map[string]string{
		"/managed-databases/md-1/users": `[{"uuid":"u1","username":"rep","status":"active","access_level":"read","database_scope":["sales"]},{"uuid":"u2","username":"everyone","status":"active","access_level":"write","database_scope":null}]`,
		"/managed-databases/md-1":       `{"uuid":"md-1","engine":"clickhouse"}`,
	}), "user", "list", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Access", "read", "sales", "write", "all"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

// The API answers `write` and every database for the users of the engines without levels: the CLI does not show them.
func TestUserListOfAnotherEngineShowsNoLevel(t *testing.T) {
	users := `[{"uuid":"u1","username":"producer","status":"active","access_level":"write","database_scope":null}]`
	for _, detail := range []string{`{"uuid":"md-1","engine":"kafka"}`, ""} {
		bodies := map[string]string{"/managed-databases/md-1/users": users}
		if detail != "" {
			bodies["/managed-databases/md-1"] = detail
		}
		out, _, err := cmdtest.Run(t, NewCmd(), byPath(bodies), "user", "list", "md-1")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "producer") {
			t.Fatalf("missing the user in %s", out)
		}
		for _, not := range []string{"Access", "write", "all"} {
			if strings.Contains(out, not) {
				t.Fatalf("detail %q: %q shown in %s", detail, not, out)
			}
		}
	}
}

func TestTopicCreate(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"detail":"ok","uuid":"t1","name":"orders","status":"pending"}`),
		"topic", "create", "md-1", "orders", "--partitions", "6", "--retention-ms", "86400000", "--cleanup-policy", "compact")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	b := r.Obj()
	if r.Method != http.MethodPost || r.Path != "/managed-databases/md-1/topics" || b["name"] != "orders" || b["partitions"] != 6.0 || b["retention_ms"] != 86400000.0 || b["cleanup_policy"] != "compact" {
		t.Fatalf("got %+v", r)
	}
	if _, has := b["retention_bytes"]; has {
		t.Fatalf("unset setting sent: %v", b)
	}
	if _, has := b["max_message_bytes"]; has {
		t.Fatalf("unset setting sent: %v", b)
	}
	if !strings.Contains(out, "t1") {
		t.Fatalf("uuid not shown: %s", out)
	}
}

func TestTopicUpdate(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "topic", "update", "md-1", "t1", "--partitions", "12", "--reset", "retention_ms,max_message_bytes")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	b := r.Obj()
	if r.Method != http.MethodPatch || r.Path != "/managed-databases/md-1/topics/t1" || b["partitions"] != 12.0 || len(b) != 3 {
		t.Fatalf("got %+v", r)
	}
	for _, k := range []string{"retention_ms", "max_message_bytes"} {
		if v, has := b[k]; !has || v != nil {
			t.Fatalf("%s must be an explicit null: %v", k, b)
		}
	}
	for _, args := range [][]string{
		{"topic", "update", "md-1", "t1"},
		{"topic", "update", "md-1", "t1", "--reset", "cleanup_policy"},
		{"topic", "update", "md-1", "t1", "--retention-ms", "3600000", "--reset", "retention_ms"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: want error, got %v", args, err)
		}
	}
}

func TestTopicListAndDelete(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), ok(200, `[{"uuid":"t1","name":"orders","partitions":6,"replication_factor":3,"retention_ms":86400000,"retention_bytes":null,"cleanup_policy":"delete","max_message_bytes":null,"source":"external","status":"active"}]`), "topic", "list", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"orders", "1 d", "external", "default"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(200, `{"detail":"ok","uuid":"t1","name":"orders","status":"deleting"}`), "topic", "delete", "md-1", "t1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/managed-databases/md-1/topics/t1" {
		t.Fatalf("got %+v", r)
	}
}

func TestACLCreate(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"detail":"ok","uuid":"a1","status":"pending"}`),
		"acl", "create", "md-1", "--user", "u1", "--role", "consumer", "--topic-pattern-type", "prefixed", "--topic-pattern", "events-", "--group-pattern-type", "literal", "--group-pattern", "workers")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	want := map[string]interface{}{"user_uuid": "u1", "role": "consumer", "topic_pattern_type": "prefixed", "topic_pattern": "events-", "group_pattern_type": "literal", "group_pattern": "workers"}
	if r.Method != http.MethodPost || r.Path != "/managed-databases/md-1/acls" || !reflect.DeepEqual(r.Obj(), want) {
		t.Fatalf("got %+v", r)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), ok(201, `{"detail":"ok","uuid":"a1","status":"pending"}`), "acl", "create", "md-1", "--user", "u1", "--role", "producer", "--topic-pattern", "orders")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if b["topic_pattern_type"] != "literal" || len(b) != 4 {
		t.Fatalf("body %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "acl", "create", "md-1", "--user", "u1", "--role", "consumer", "--topic-pattern", "a", "--group-pattern", "g"); err == nil || len(reqs) != 0 {
		t.Fatalf("group pattern without type must fail, got %v", err)
	}
}

func TestACLListAndDelete(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), ok(200, `[{"uuid":"a1","user_uuid":"u1","role":"consumer","topic_pattern_type":"prefixed","topic_pattern":"events-","group_pattern_type":null,"group_pattern":null,"status":"active"}]`), "acl", "list", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prefixed events-", "same as topics", "consumer"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "acl", "delete", "md-1", "a1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/managed-databases/md-1/acls/a1" {
		t.Fatalf("got %+v", r)
	}
}

func TestBackup(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok(202, `{"detail":"ok","uuid":"md-1"}`), "backup", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodPost || r.Path != "/managed-databases/md-1/backups" {
		t.Fatalf("got %+v", r)
	}
}

func TestRestore(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-2","status":"provisioning"}`),
		"restore", "md-1", "--name", "events-copy", "--to-time", "2026-12-09T14:30:00", "--topics", "orders,payments", "--plan", "p2", "--project", "7")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	want := map[string]interface{}{"name": "events-copy", "restore_to_time": "2026-12-09T14:30:00", "restore_topics": []interface{}{"orders", "payments"}, "plan_uuid": "p2", "project_id": 7.0}
	if r.Method != http.MethodPost || r.Path != "/managed-databases/md-1/restore" || !reflect.DeepEqual(r.Obj(), want) {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(out, "md-2") {
		t.Fatalf("new uuid not shown: %s", out)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), ok(201, `{"uuid":"md-2","status":"provisioning"}`), "restore", "md-1", "--name", "copy")
	if err != nil {
		t.Fatal(err)
	}
	if b := cmdtest.Last(reqs).Obj(); len(b) != 1 || b["name"] != "copy" {
		t.Fatalf("only the name must be sent: %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "restore", "md-1"); err == nil || len(reqs) != 0 {
		t.Fatalf("--name is required, got %v", err)
	}
}

func TestACLAndTopicHelpSayWhatTheyDo(t *testing.T) {
	cmd := NewCmd()
	acl, _, err := cmd.Find([]string{"acl"})
	if err != nil {
		t.Fatal(err)
	}
	aclHelp := strings.Join(strings.Fields(acl.Long), " ")
	if strings.Contains(aclHelp, "also creates") || !strings.Contains(aclHelp, "does not create, change or delete topics") || !strings.Contains(aclHelp, "prefixed pattern") {
		t.Fatalf("acl help: %s", acl.Long)
	}
	create, _, err := cmd.Find([]string{"topic", "create"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(create.Long), " "), "6000 topics") {
		t.Fatalf("topic create help: %s", create.Long)
	}
}

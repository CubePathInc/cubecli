package manageddatabase

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

func TestCreateBody(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"uuid":"md-1","status":"provisioning"}`
	}, "create", "--name", "app-db", "--engine", "mysql", "--version", "8.4", "--plan", "plan-1", "--project", "12", "--backup-hour", "0", "--backup-retention", "14")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/managed-databases/" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	b := r.Obj()
	if b["project_id"] != 12.0 || b["plan_uuid"] != "plan-1" || b["engine"] != "mysql" {
		t.Fatalf("body %v", b)
	}
	if _, ok := b["replicas"]; ok {
		t.Fatal("replicas sent without --replicas")
	}
	if backup, _ := b["backup"].(map[string]interface{}); backup["hour_utc"] != 0.0 || backup["retention_days"] != 14.0 || len(backup) != 2 {
		t.Fatalf("backup %v", b["backup"])
	}
}

func TestCreateWithoutBackupFlags(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"uuid":"md-1","status":"provisioning"}`
	}, "create", "--name", "app-db", "--engine", "mysql", "--version", "8.4", "--plan", "plan-1", "--project", "12")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if _, ok := b["backup"]; ok {
		t.Fatalf("backup sent without flags: %v", b)
	}
	if _, ok := b["replicas"]; ok {
		t.Fatal("replicas sent without --replicas")
	}
}

func TestUpdateBackup(t *testing.T) {
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v %v", err, reqs)
	}
	for _, old := range []string{"--backup-schedule", "--backup-enabled"} {
		if _, _, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", old, "x"); err == nil {
			t.Fatalf("%s should not exist", old)
		}
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "md-1", "--backup-hour", "0")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	backup, _ := r.Obj()["backup"].(map[string]interface{})
	if r.Method != http.MethodPatch || r.Path != "/managed-databases/md-1" || backup["hour_utc"] != 0.0 || len(backup) != 1 {
		t.Fatalf("got %+v", r)
	}
}

// answers serves the REST detail and, to /graphql, the state of the instance (the blocks of the metrics store).
func answers(rest, graphql string) cmdtest.RequestResponder {
	return func(r cmdtest.Request) (int, string) {
		if r.Path == "/graphql" {
			return 200, graphql
		}
		return 200, rest
	}
}

func TestShowNewResponse(t *testing.T) {
	body := `{"uuid":"md-1","project_id":12,"name":"app-db","label":null,"engine":"mysql","version":"8.4","topology":"replication","replicas":1,"status":"active",
"endpoint_host":"abcd1234.cubemdb.io","endpoint_port":3306,
"plan":{"uuid":"p","name":"mdb-1","description":null,"engine":"mysql","cpu":2,"memory_gb":4,"storage_gb":50,"max_replicas":1,"price_per_hour":0.01},
"location":{"id":1,"location_name":"bcn-1","description":null},
"backup_enabled":true,"backup_schedule_cron":"0 5 * * *","backup_hour_utc":5,"backup_retention_days":9,"billing_type":"hourly","protected":false,"updated_at":"2026-10-17T10:00:00"}`
	state := `{"data":{"managedDatabase":{"engineVersion":"8.4.11","metricsAvailable":true,
"health":{"polledAt":1,"up":true,"role":"primary","version":"8.4.11","uptimeS":10,"connections":3,"maxConnections":150,"threadsRunning":1,"dataBytes":null,"latencyMs":2,"errorKind":"","nodesTotal":1,"nodesUp":1,"details":null},
"nodes":[]}}}`
	out, reqs, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"daily at 05:00 UTC, kept 9 days", "abcd1234.cubemdb.io:3306", "1/1 nodes up"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if len(reqs) != 2 || reqs[0].Path != "/managed-databases/md-1" || reqs[1].Path != "/graphql" || reqs[1].Vars()["uuid"] != "md-1" {
		t.Fatalf("requests %+v", reqs)
	}
	// No health yet (not measured) must not fail.
	out, _, err = cmdtest.RunR(t, NewCmd(), answers(body, `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":true,"health":null,"nodes":[]}}}`), "show", "md-1")
	if err != nil || !strings.Contains(out, "not measured yet") {
		t.Fatalf("err %v out %s", err, out)
	}
	// The metrics store is down: said so, the inventory is still shown.
	out, _, err = cmdtest.RunR(t, NewCmd(), answers(body, `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":false,"health":null,"nodes":[]}}}`), "show", "md-1")
	if err != nil || !strings.Contains(out, "unavailable (metrics database unreachable)") {
		t.Fatalf("err %v out %s", err, out)
	}
	// A REST detail that is not there is still the error of the command, without a GraphQL request.
	_, reqs, err = cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) { return 404, `{"detail":"Managed database not found"}` }, "show", "md-1")
	if err == nil || len(reqs) != 1 || reqs[0].Path != "/managed-databases/md-1" {
		t.Fatalf("err %v requests %+v", err, reqs)
	}
}

// When the GraphQL read of the four blocks fails (unknown to GraphQL, an error, a 429, a 5xx), show still prints the
// inventory and keeps the blocks of the REST detail as they came.
func TestShowKeepsTheRESTBlocksWhenGraphQLFails(t *testing.T) {
	rest := `{"uuid":"md-1","name":"app-db","engine":"postgresql","version":"17","replicas":1,"status":"active","engine_version":"17.6","health":{"up":true},"nodes":[],"metrics_available":true,"protected":false}`
	for name, respond := range map[string]func() (int, string){
		"null": func() (int, string) { return 200, `{"data":{"managedDatabase":null}}` },
		"not found": func() (int, string) {
			return 200, `{"data":null,"errors":[{"message":"nope","extensions":{"code":"NOT_FOUND"}}]}`
		},
		"forbidden": func() (int, string) {
			return 200, `{"data":null,"errors":[{"message":"no","extensions":{"code":"FORBIDDEN"}}]}`
		},
		"429": func() (int, string) {
			return 429, `{"errors":[{"message":"slow down","extensions":{"code":"RATE_LIMITED"}}]}`
		},
		"502": func() (int, string) { return 502, `bad gateway` },
	} {
		t.Run(name, func(t *testing.T) {
			out, reqs, err := cmdtest.RunR(t, NewCmd(), func(r cmdtest.Request) (int, string) {
				if r.Path == "/graphql" {
					return respond()
				}
				return 200, rest
			}, "show", "md-1", "--json")
			if err != nil {
				t.Fatalf("err %v", err)
			}
			if len(reqs) < 2 || reqs[0].Path != "/managed-databases/md-1" || cmdtest.Last(reqs).Path != "/graphql" {
				t.Fatalf("requests %+v", reqs)
			}
			var got, want map[string]any
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("stdout is not the JSON detail: %v\n%s", err, out)
			}
			_ = json.Unmarshal([]byte(rest), &want)
			if !restfix.EqualValues(got, want) {
				t.Errorf("got %v want the REST detail %v", got, want)
			}
		})
	}
}

func TestShowGivesTheRESTBlocksFromGraphQL(t *testing.T) {
	fx := restfix.Load(t, "managed-database-detail")
	rest := `{"uuid":"md-1","name":"app-db","engine":"postgresql","version":"17","replicas":3,"status":"active","engine_version":"STALE","health":{"up":false},"nodes":[],"metrics_available":false,"protected":false}`
	out, reqs, err := cmdtest.RunR(t, NewCmd(), answers(rest, fx.GraphQL), "show", "md-1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if v := cmdtest.Last(reqs).Vars(); v["uuid"] != "md-1" || len(v) != 1 {
		t.Fatalf("variables %v", v)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := fx.RestObject(t)
	for _, k := range []string{"engine_version", "health", "metrics_available", "nodes"} {
		if !restfix.EqualValues(got[k], want[k]) {
			t.Errorf("%s: got %v want %v", k, got[k], want[k])
		}
	}
	if got["name"] != "app-db" || got["protected"] != false {
		t.Errorf("the inventory of the detail was touched: %v", got)
	}
	// Same key order as the REST body: the keys it had keep their place.
	if i, j := strings.Index(out, `"engine_version"`), strings.Index(out, `"protected"`); i < 0 || j < 0 || i > j {
		t.Errorf("key order: %s", out)
	}
}

func TestMetricsGiveTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "managed-database-metrics")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), func(cmdtest.Request) (int, string) { return 200, fx.GraphQL },
		"metrics", "5b4a3928-1716-4504-b3a2-918273645546", "--metric", "cpu,connections", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Path != "/graphql" {
		t.Fatalf("requests %+v", reqs)
	}
	if v := reqs[0].Vars(); !restfix.EqualValues(v, fx.Variables) {
		t.Errorf("variables %v, want %v", v, fx.Variables)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)
}

func TestMetricsRangesAndErrors(t *testing.T) {
	ok := func(cmdtest.Request) (int, string) {
		return 200, `{"data":{"managedDatabase":{"metrics":{"start":1,"end":2,"step":30,"series":[{"name":"up","unit":"RATIO","points":[]}]}}}}`
	}
	out, reqs, err := cmdtest.RunR(t, NewCmd(), ok, "metrics", "md-1", "--range", "7d", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if v := cmdtest.Last(reqs).Vars(); v["range"] != "D7" || v["metrics"] != nil || !strings.Contains(out, `"up": []`) {
		t.Fatalf("got %v %s", v, out)
	}
	// A range GraphQL has no enum for fails before any request.
	if _, reqs, err = cmdtest.RunR(t, NewCmd(), nil, "metrics", "md-1", "--range", "2h"); err == nil || len(reqs) != 0 {
		t.Fatalf("err %v reqs %d", err, len(reqs))
	}
	_, _, err = cmdtest.RunR(t, NewCmd(), func(cmdtest.Request) (int, string) { return 200, `{"data":{"managedDatabase":null}}` }, "metrics", "md-1")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err %v", err)
	}
	_, _, err = cmdtest.RunR(t, NewCmd(), func(cmdtest.Request) (int, string) {
		return 200, `{"data":null,"errors":[{"message":"Metric 'x' is not supported.","extensions":{"code":"BAD_USER_INPUT"}}]}`
	}, "metrics", "md-1", "--metric", "x")
	var a *api.APIError
	if !errors.As(err, &a) || a.StatusCode != 400 {
		t.Fatalf("err %T %v", err, err)
	}
}

func TestCredentialsTLSHint(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"host":"abcd1234.cubemdb.io","port":3306,"username":"admin","password":"pw","uri":"mysql://admin:pw@abcd1234.cubemdb.io:3306"}`
	}, "credentials", "md-1")
	if err != nil || !strings.Contains(out, "--ssl-mode=VERIFY_IDENTITY") {
		t.Fatalf("err %v out %s", err, out)
	}
}

func TestScaleNeedsExactlyOne(t *testing.T) {
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "scale", "md-1"); err == nil || len(reqs) != 0 {
		t.Fatalf("want error, got %v %v", err, reqs)
	}
	if _, _, err := cmdtest.Run(t, NewCmd(), nil, "scale", "md-1", "--replicas", "3", "--plan", "p"); err == nil {
		t.Fatal("want error with both flags")
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "scale", "md-1", "--replicas", "5")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/managed-databases/md-1/scale" || r.Obj()["replicas"] != 5.0 {
		t.Fatalf("got %+v", r)
	}
}

func TestParseParams(t *testing.T) {
	got, err := parseParams([]string{"max_connections=500", "long_query_time=1.5", "slow_query_log=ON", "flag=true"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"max_connections": int64(500), "long_query_time": 1.5, "slow_query_log": "ON", "flag": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	if _, err := parseParams([]string{"novalue"}); err == nil {
		t.Fatal("want error")
	}
}

func TestConfigSetSendsParams(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "config", "set", "md-1", "max_connections=500")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	params, _ := r.Obj()["params"].(map[string]interface{})
	if r.Method != http.MethodPatch || r.Path != "/managed-databases/md-1/config" || params["max_connections"] != 500.0 {
		t.Fatalf("got %+v", r)
	}
}

func TestUserCreateShowsPassword(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"uuid":"u1","username":"app","password":"s3cretPassw0rd","status":"pending"}`
	}, "user", "create", "md-1", "app")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Path != "/managed-databases/md-1/users" || r.Obj()["username"] != "app" {
		t.Fatalf("got %+v", r)
	}
	if _, ok := r.Obj()["password"]; ok {
		t.Fatal("password sent without --password")
	}
	if !strings.Contains(out, "s3cretPassw0rd") {
		t.Fatalf("password not printed: %s", out)
	}
}

func TestProtectionAndPlans(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "protection", "md-1", "--enable")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/managed-databases/md-1/protection" || r.Obj()["enabled"] != true {
		t.Fatalf("got %+v", r)
	}
	if _, _, err := cmdtest.Run(t, NewCmd(), nil, "protection", "md-1"); err == nil {
		t.Fatal("want error without --enable/--disable")
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `[]` }, "plans", "--engine", "valkey")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/managed-database-plans/?engine=valkey" {
		t.Fatalf("got %s", r.Path)
	}
}

func TestPlansShowTheEngineVersions(t *testing.T) {
	body := `[{"location_name":"eu-bcn-1","plans":[{"uuid":"plan-1","name":"mysql.micro","engine":"mysql","cpu":2,"memory_gb":4,
"storage_gb":60,"max_replicas":3,"price_per_hour":0.02778,"versions":["9.7","8.4"]}]}]`
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, body }, "plans")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "9.7, 8.4") || !strings.Contains(out, "Versions") {
		t.Fatalf("the versions of the plan are not in the table:\n%s", out)
	}
}

func TestShowHighAvailability(t *testing.T) {
	body := `{"uuid":"md-1","project_id":12,"name":"app-db","engine":"mysql","version":"8.4","topology":"mgr","replicas":3,"status":"active",
"endpoint_host":"abcd1234.cubemdb.io","read_host":"abcd1234-ro.cubemdb.io","endpoint_port":3306,
"plan":{"name":"mdb-1","cpu":2,"memory_gb":4,"storage_gb":50,"price_per_hour":0.01},
"location":{"location_name":"bcn-1"},"backup_hour_utc":5,"backup_retention_days":9,"billing_type":"hourly","protected":false,"updated_at":"2026-10-17T10:00:00"}`
	state := `{"data":{"managedDatabase":{"engineVersion":"8.4.11","metricsAvailable":true,"health":null,"nodes":[
{"ordinal":0,"status":"active","version":"8.4.11","role":"primary","up":true,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":1},
{"ordinal":1,"status":"active","version":"8.4.11","role":"replica","up":true,"replicationState":"lagging","lagSeconds":12.5,"lagBytes":null,"polledAt":1},
{"ordinal":2,"status":"active","version":null,"role":null,"up":false,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":null}]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"abcd1234-ro.cubemdb.io:3306", "n1", "lagging", "12.5 s", "down", "$0.03000 total"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

func TestShowSingleNodeHasNoReadEndpointNorNodeTable(t *testing.T) {
	body := `{"uuid":"md-1","name":"app-db","engine":"mysql","version":"8.4","replicas":1,"status":"active",
"endpoint_host":"abcd1234.cubemdb.io","read_host":"abcd1234-ro.cubemdb.io","endpoint_port":3306,"plan":{"name":"mdb-1"},"location":{}}`
	state := `{"data":{"managedDatabase":{"engineVersion":null,"metricsAvailable":true,"health":null,"nodes":[{"ordinal":0,"status":"active","version":null,"role":"primary","up":true,"replicationState":null,"lagSeconds":null,"lagBytes":null,"polledAt":1}]}}}`
	out, _, err := cmdtest.RunR(t, NewCmd(), answers(body, state), "show", "md-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Read endpoint") || strings.Contains(out, "Nodes") {
		t.Fatalf("one node shows HA fields: %s", out)
	}
}

func TestCreateThreeNodes(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"uuid":"md-1","status":"provisioning"}`
	}, "create", "--name", "app-db", "--engine", "mysql", "--version", "8.4", "--plan", "plan-1", "--project", "12", "--replicas", "3")
	if err != nil {
		t.Fatal(err)
	}
	if b := cmdtest.Last(reqs).Obj(); b["replicas"] != 3.0 {
		t.Fatalf("body %v", b)
	}
}

func TestScaleToThreeNodes(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "scale", "md-1", "--replicas", "3")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/managed-databases/md-1/scale" || r.Obj()["replicas"] != 3.0 || len(r.Obj()) != 1 {
		t.Fatalf("got %+v", r)
	}
}

func TestCredentialsShowReadHost(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"host":"abcd1234.cubemdb.io","read_host":"abcd1234-ro.cubemdb.io","port":3306,"username":"admin","password":"pw","uri":"mysql://admin:pw@abcd1234.cubemdb.io:3306"}`
	}, "credentials", "md-1")
	if err != nil || !strings.Contains(out, "abcd1234-ro.cubemdb.io") {
		t.Fatalf("err %v out %s", err, out)
	}
}

func TestFailovers(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"time_range":"7d","failovers":[{"at":"2026-10-18T10:04:12Z","event":"primary_elected","node_ordinal":1},{"at":"2026-10-18T10:04:02Z","event":"primary_lost","node_ordinal":0}]}`
	}, "failovers", "md-1", "--range", "7d")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/managed-databases/md-1/failovers?time_range=7d" {
		t.Fatalf("got %s", r.Path)
	}
	for _, want := range []string{"primary_elected", "primary_lost", "n1", "n0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	out, _, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"time_range":"24h","failovers":[]}`
	}, "failovers", "md-1")
	if err != nil || !strings.Contains(out, "No change of primary") {
		t.Fatalf("err %v out %s", err, out)
	}
}

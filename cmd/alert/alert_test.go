package alert

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

const alertJSON = `{"id":"a1","project_id":12,"name":"cpu","target_type":"vps","target_id":"345","metric_type":"cpu","operator":"gt","threshold":90,"duration_seconds":300,"cooldown_seconds":600,"status":"enabled","actions":[{"id":"x","action_type":"notify","notificator_id":"n1","enabled":true}]}`

func TestCreateBody(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 201, alertJSON },
		"create", "--project", "12", "--name", "cpu", "--target-type", "availability-group", "--target", "ag-1",
		"--metric", "CPU", "--operator", ">=", "--threshold", "90", "--notify", "n1", "--notify", "n2")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/triggers/" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	b := r.Obj()
	if b["target_type"] != "availability_group" || b["operator"] != "gte" || b["metric_type"] != "cpu" || b["threshold"] != 90.0 {
		t.Fatalf("body %v", b)
	}
	if _, ok := b["duration_seconds"]; ok {
		t.Fatal("duration sent without --duration")
	}
	actions, _ := b["actions"].([]interface{})
	if len(actions) != 2 {
		t.Fatalf("actions %v", b["actions"])
	}
	second, _ := actions[1].(map[string]interface{})
	if second["action_type"] != "notify" || second["notificator_id"] != "n2" || second["order"] != 1.0 {
		t.Fatalf("action %v", second)
	}
}

func TestCreateRejectsUnknownOperator(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "create", "--project", "1", "--name", "x", "--target", "1",
		"--metric", "cpu", "--operator", "~", "--threshold", "1", "--notify", "n1")
	if err == nil || len(reqs) != 0 {
		t.Fatalf("got %v %v", err, reqs)
	}
}

func TestUpdateOnlySendsChanged(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, alertJSON },
		"update", "a1", "--status", "disabled", "--threshold", "0")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	b := r.Obj()
	if r.Method != http.MethodPut || r.Path != "/triggers/a1" || len(b) != 2 || b["status"] != "disabled" || b["threshold"] != 0.0 {
		t.Fatalf("got %s %s %v", r.Method, r.Path, b)
	}
}

func TestNotificatorCreate(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"id":"n1","name":"me","type":"email","config":{"email":"a@b.c"},"enabled":true}`
	}, "notificator", "create", "--name", "me", "--type", "email")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	b := r.Obj()
	if r.Path != "/triggers/notificators/" || b["type"] != "email" || b["enabled"] != true {
		t.Fatalf("got %+v", r)
	}
	if _, ok := b["config"]; ok {
		t.Fatal("email channels must not send a config")
	}
}

func TestHistoryAndDelete(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `[]` }, "history", "a1", "--limit", "10")
	if err != nil {
		t.Fatal(err)
	}
	if p := cmdtest.Last(reqs).Path; p != "/triggers/a1/history?limit=10" {
		t.Fatalf("got %s", p)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 204, " " }, "delete", "a1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/triggers/a1" {
		t.Fatalf("got %+v", r)
	}
}

// A baremetal target is the server uuid, sent in lower case; a number is refused
// before any request, on create and on update when the type changes.
func TestBaremetalTargetIsUUID(t *testing.T) {
	const u = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	ok := func(m, p string) (int, string) { return 201, alertJSON }
	base := []string{"create", "--project", "12", "--name", "net", "--target-type", "baremetal", "--metric", "network_in", "--threshold", "90", "--notify", "n1"}
	_, reqs, err := cmdtest.Run(t, NewCmd(), ok, append(base, "--target", "3F2504E0-4F89-41D3-9A0C-0305E82C3301")...)
	if err != nil || cmdtest.Last(reqs).Obj()["target_id"] != u {
		t.Fatalf("create: %v %v", err, cmdtest.Last(reqs).Obj())
	}
	for _, args := range [][]string{
		append(base, "--target", "12"),
		{"update", "a1", "--target-type", "baremetal", "--target", "12"},
	} {
		_, reqs, err := cmdtest.Run(t, NewCmd(), ok, args...)
		if err == nil || len(reqs) != 0 {
			t.Fatalf("%v: got %v, %d requests", args, err, len(reqs))
		}
	}
}

// A state signal has nothing to compare: no operator and no threshold are sent, and the
// target type is not checked against a list (the API does that).
func TestCreateStateRuleSendsNoCondition(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 201, alertJSON },
		"create", "--project", "12", "--name", "mem", "--target-type", "kubernetes-cluster", "--target", "c-1",
		"--metric", "node_memory_pressure", "--notify", "n1")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if b["target_type"] != "kubernetes_cluster" || b["metric_type"] != "node_memory_pressure" {
		t.Fatalf("body %v", b)
	}
	if _, ok := b["operator"]; ok {
		t.Fatal("operator sent without --operator")
	}
	if _, ok := b["threshold"]; ok {
		t.Fatal("threshold sent without --threshold")
	}
}

func TestCreateThresholdZeroIsSent(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 201, alertJSON },
		"create", "--project", "12", "--name", "x", "--target", "1", "--metric", "cpu", "--operator", "lt",
		"--threshold", "0", "--notify", "n1")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if v, ok := b["threshold"]; !ok || v != 0.0 || b["operator"] != "lt" {
		t.Fatalf("body %v", b)
	}
}

func TestStateAlertShowsOnlyItsSignal(t *testing.T) {
	a := alertOut{MetricType: "node_memory_pressure", RuleKind: "state", Operator: "eq", Threshold: 1}
	if got := a.condition(); got != "node_memory_pressure" {
		t.Fatalf("got %q", got)
	}
	a = alertOut{MetricType: "cpu", RuleKind: "threshold", Operator: "gt", Threshold: 90}
	if got := a.condition(); got != "cpu > 90" {
		t.Fatalf("got %q", got)
	}
}

func TestCatalog(t *testing.T) {
	const cat = `{"version":9,"limits":{},"targets":[{"type":"kubernetes_cluster","id_kind":"kubernetes_cluster_uuid","signals":[
		{"key":"node_memory_pressure","kind":"state","unit":"state","range":[1,1],"operators":["eq"],"defaults":{"operator":"eq","threshold":1}},
		{"key":"pods_pending","kind":"threshold","unit":"pods","range":[0,1000],"operators":["gt","gte"],"defaults":{"operator":"gt","threshold":null}}]}]}`
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, cat }, "catalog")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/triggers/catalog" {
		t.Fatalf("got %+v", r)
	}
	for _, want := range []string{"kubernetes_cluster_uuid", "node_memory_pressure", "state", "pods_pending", "0 to 1000"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestNotificatorCreateConfigAndSecretFile(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key.txt")
	if err := os.WriteFile(keyFile, []byte("R0UTINGKEYR0UTINGKEYR0UTINGKEY12\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"id":"n1","name":"oncall","type":"pagerduty","config":{"routing_key":"****Y12","region":"eu"},"enabled":true}`
	}, "channel", "create", "--name", "oncall", "--type", "pagerduty",
		"--config", "region=eu", "--config", "severity=critical", "--secret-file", "routing_key="+keyFile)
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	cfg, _ := r.Obj()["config"].(map[string]interface{})
	if r.Path != "/triggers/notificators/" || cfg["region"] != "eu" || cfg["severity"] != "critical" ||
		cfg["routing_key"] != "R0UTINGKEYR0UTINGKEYR0UTINGKEY12" || len(cfg) != 3 {
		t.Fatalf("got %s %v", r.Path, cfg)
	}
}

func TestNotificatorSecretFileFromStdin(t *testing.T) {
	cmd := NewCmd()
	cmd.SetIn(strings.NewReader("123456:bot-token\n"))
	_, reqs, err := cmdtest.Run(t, cmd, func(m, p string) (int, string) { return 201, `{"id":"n1","type":"telegram","config":{}}` },
		"notificator", "create", "--name", "tg", "--type", "telegram", "--config", "chat_id=-100", "--secret-file", "bot_token=-")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := cmdtest.Last(reqs).Obj()["config"].(map[string]interface{})
	if cfg["bot_token"] != "123456:bot-token" || cfg["chat_id"] != "-100" {
		t.Fatalf("got %v", cfg)
	}
}

func TestNotificatorRefusesSecretAsArgument(t *testing.T) {
	for _, field := range []string{"routing_key", "bot_token", "signing_secret", "auth_token", "webhook_url"} {
		_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "notificator", "create", "--name", "x", "--type", "pagerduty",
			"--config", field+"=abc")
		if err == nil || len(reqs) != 0 || !strings.Contains(err.Error(), "--secret-file") {
			t.Fatalf("%s: got %v %v", field, err, reqs)
		}
	}
}

func TestNotificatorSecretFileErrors(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"routing_key=" + empty, "routing_key=/nonexistent/file", "routing_key", "=x"} {
		_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "notificator", "create", "--name", "x", "--type", "pagerduty", "--secret-file", arg)
		if err == nil || len(reqs) != 0 {
			t.Fatalf("%s: got %v %v", arg, err, reqs)
		}
	}
}

func TestNotificatorUpdateOnlySendsGivenConfig(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `{"id":"n1"}` },
		"notificator", "update", "n1", "--config", "severity=warning")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	cfg, _ := r.Obj()["config"].(map[string]interface{})
	if r.Method != http.MethodPut || len(r.Obj()) != 1 || len(cfg) != 1 || cfg["severity"] != "warning" {
		t.Fatalf("got %s %v", r.Method, r.Obj())
	}
}

func TestChannelTypes(t *testing.T) {
	const types = `{"version":1,"types":[{"id":"pagerduty","label":{"en":"PagerDuty"},"group":"oncall","supports_resolve":true,"test":{"steps":2,"may_notify_oncall":true},"fields":[{"name":"routing_key","secret":true,"required":true,"kind":"text"},{"name":"region","secret":false,"required":false,"kind":"enum","enum":["us","eu"]}]}]}`
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, types }, "channel", "types")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodGet || r.Path != "/triggers/notificators/types" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if !strings.Contains(out, "pagerduty") || !strings.Contains(out, "routing_key*") {
		t.Fatalf("output %q", out)
	}
}

func TestNotificatorRotateSecret(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"id":"n1","type":"signed_webhook","config":{},"signing_secret":"whsec_abc"}`
	}, "notificator", "rotate-secret", "n1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/triggers/notificators/n1/rotate-secret" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if !strings.Contains(out, "whsec_abc") {
		t.Fatalf("output %q", out)
	}
}

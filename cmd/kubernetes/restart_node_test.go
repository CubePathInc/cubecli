package kubernetes

import (
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

const restartPath = "/kubernetes/c1/node-pools/p1/nodes/901/restart"

func restartServer(m, p string) (int, string) {
	if m == "POST" && p == restartPath {
		return 200, `{"detail":"Worker restart initiated"}`
	}
	return 404, `{"detail":"nope"}`
}

func TestRestartNodeDrainsByDefault(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), restartServer, "node-pool", "restart-node", "c1", "p1", "901", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Method != "POST" || reqs[0].Path != restartPath {
		t.Fatalf("requests %+v", reqs)
	}
	if got := reqs[0].Obj()["force"]; got != false {
		t.Fatalf("force %v, want false", got)
	}
}

func TestRestartNodeNoDrainSendsForce(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), restartServer,
		"np", "restart-node", "c1", "p1", "901", "--no-drain", "-f")
	if err != nil {
		t.Fatal(err)
	}
	if got := cmdtest.Last(reqs).Obj()["force"]; got != true {
		t.Fatalf("force %v, want true", got)
	}
}

func TestRestartNodeDeclinedSendsNothing(t *testing.T) {
	withStdin(t, "n\n")
	_, reqs, err := cmdtest.Run(t, NewCmd(), restartServer, "node-pool", "restart-node", "c1", "p1", "901")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 0 {
		t.Fatalf("a declined restart sent %+v", reqs)
	}
}

func TestRestartNodeJSONPrintsTheAnswer(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), restartServer, "node-pool", "restart-node", "c1", "p1", "901", "-f", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Worker restart initiated") {
		t.Fatalf("stdout %q", out)
	}
}

func TestRestartNodeAPIErrorIsReturned(t *testing.T) {
	busy := func(m, p string) (int, string) {
		return 409, `{"detail":"Another operation is in progress on this cluster (adding workers). Try again when it finishes."}`
	}
	_, _, err := cmdtest.Run(t, NewCmd(), busy, "node-pool", "restart-node", "c1", "p1", "901", "-f")
	if err == nil || !strings.Contains(err.Error(), "Another operation is in progress") {
		t.Fatalf("err %v", err)
	}
}

func TestShowListsTheVPSIDAndARestartingNode(t *testing.T) {
	cluster := `{"uuid":"c1","name":"prod","status":"active","node_pools":[{"uuid":"p1","name":"default",` +
		`"plan":{"name":"gp.micro"},"nodes":[` +
		`{"vps_id":901,"vps_name":"k8s-prod-default-1","vps_status":"active","k8s_status":"Ready","restarting":true},` +
		`{"vps_id":902,"vps_name":"k8s-prod-default-2","vps_status":"active","k8s_status":"Ready","restarting":false}]}]}`
	srv := func(m, p string) (int, string) {
		if m == "GET" && p == "/kubernetes/c1" {
			return 200, cluster
		}
		return 404, `{"detail":"nope"}`
	}
	out, _, err := cmdtest.Run(t, NewCmd(), srv, "show", "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"VPS ID", "901", "902", "(restarting)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show output lacks %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "(restarting)") != 1 {
		t.Fatalf("only node 901 is restarting:\n%s", out)
	}
}

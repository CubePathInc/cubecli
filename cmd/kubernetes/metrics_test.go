package kubernetes

import (
	"regexp"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/restfix"
)

func answer(body string) cmdtest.RequestResponder {
	return func(r cmdtest.Request) (int, string) { return 200, body }
}

func TestMetrics(t *testing.T) {
	out, reqs, err := cmdtest.RunR(t, NewCmd(), answer(`{"data":{"kubernetesCluster":{"metrics":{"start":1,"end":2,"step":60,"series":[
		{"name":"nodes_ready","unit":"COUNT","points":[{"ts":1,"value":3},{"ts":2,"value":2}]},{"name":"pods_failed","unit":"COUNT","points":[]}]}}}}`),
		"metrics", "c1", "--range", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/graphql" || r.Vars()["uuid"] != "c1" || r.Vars()["range"] != "H24" {
		t.Fatalf("got %s %v", r.Path, r.Vars())
	}
	if !strings.Contains(out, "nodes_ready") || !strings.Contains(out, "pods_failed") {
		t.Fatalf("out %s", out)
	}

	out, reqs, err = cmdtest.RunR(t, NewCmd(), answer(`{"data":{"kubernetesCluster":{"nodes":[{"name":"k8s-node-1","allocatable":{"cpuM":2000},
		"metrics":{"start":1,"end":2,"step":60,"series":[{"name":"cpu_usage","unit":"RATIO","points":[{"ts":1,"value":0.5}]}]},"vps":null}]}}}`),
		"metrics", "c1", "--node", "k8s-node-1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Vars()["range"] != "H1" || !regexp.MustCompile(`"cpu_m": \[\s*\[\s*1,\s*1000\s*\]\s*\]`).MatchString(out) {
		t.Fatalf("got %v %s", r.Vars(), out)
	}
	if _, _, err = cmdtest.RunR(t, NewCmd(), answer(`{"data":{"kubernetesCluster":{"nodes":[]}}}`), "metrics", "c1", "--node", "nope"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("a node that is not in the cluster: %v", err)
	}
	if _, reqs, err = cmdtest.RunR(t, NewCmd(), nil, "metrics", "c1", "--range", "2h"); err == nil || len(reqs) != 0 {
		t.Fatalf("a range that does not exist must fail before any request: %v", err)
	}
}

func TestMetricsGiveTheRESTOutput(t *testing.T) {
	fx := restfix.Load(t, "kubernetes-metrics")
	out, reqs, err := cmdtest.RunR(t, NewCmd(), answer(fx.GraphQL), "metrics", "9e8d7c6b-5a49-4382-9a1b-0c1d2e3f4a5b", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if v := cmdtest.Last(reqs).Vars(); !restfix.EqualValues(v, fx.Variables) {
		t.Errorf("variables %v, want %v", v, fx.Variables)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)

	// The fixture of the node does not select allocatable; the command does.
	fx = restfix.Load(t, "kubernetes-node-metrics")
	graphql := strings.Replace(fx.GraphQL, `"name": "worker-1",`, `"name": "worker-1", "allocatable": {"cpuM": 2000},`, 1)
	if graphql == fx.GraphQL {
		t.Fatal("the fixture changed shape: allocatable was not added")
	}
	out, _, err = cmdtest.RunR(t, NewCmd(), answer(graphql), "metrics", "9e8d7c6b-5a49-4382-9a1b-0c1d2e3f4a5b", "--node", "worker-1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	restfix.Equal(t, fx.ID, out, fx.Rest)
}

func TestProtectionStillGoesThroughREST(t *testing.T) {
	_, reqs, _ := cmdtest.Run(t, NewCmd(), nil, "protection", "c1", "--disable")
	if r := cmdtest.Last(reqs); r.Path != "/kubernetes/c1/protection" || r.Obj()["enabled"] != false {
		t.Fatalf("got %+v", r)
	}
}

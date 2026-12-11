package gqlread

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/CubePathInc/cubecli/internal/api"
)

// `cubecli kubernetes metrics`: GET /kubernetes/{uuid}/metrics and /kubernetes/{uuid}/nodes/{name}/metrics became
// KubernetesCluster.metrics and KubernetesNode.metrics.

const (
	queryK8sCluster = `query KubernetesMetrics($uuid: ID!, $range: TimeRange!) {
  kubernetesCluster(uuid: $uuid) {
    metrics(range: $range) { start end step series { name unit points { ts value } } }
  }
}`
	// The node is one element of nodes; allocatable.cpuM turns the cpu_usage ratio back into millicores.
	queryK8sNode = `query KubernetesNodeMetrics($uuid: ID!, $range: TimeRange!) {
  kubernetesCluster(uuid: $uuid) {
    nodes {
      name
      allocatable { cpuM }
      metrics(range: $range) { start end step series { name unit points { ts value } } }
      vps { metrics(range: $range) { series { name unit points { ts value } } } }
    }
  }
}`
)

var timeRanges = map[string]string{"1h": "H1", "3h": "H3", "6h": "H6", "12h": "H12", "24h": "H24", "3d": "D3", "7d": "D7", "30d": "D30"}

// TimeRangeEnum maps the --range of the command (1h ... 30d) to the TimeRange enum.
func TimeRangeEnum(r string) (string, error) {
	if e, ok := timeRanges[r]; ok {
		return e, nil
	}
	return "", badInput("invalid time_range %q: use 1h, 3h, 6h, 12h, 24h, 3d, 7d or 30d", r)
}

// ClusterMetrics reads GET /kubernetes/{uuid}/metrics.
func ClusterMetrics(ctx context.Context, c *api.Client, cluster, timeRange string) (json.RawMessage, error) {
	enum, err := TimeRangeEnum(timeRange)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryK8sCluster, map[string]any{"uuid": cluster, "range": enum})
	if err != nil {
		return nil, err
	}
	return ShapeClusterMetrics(data)
}

// ShapeClusterMetrics is the REST body: {start, end, step, metrics: {name: [[ts, value], ...]}}.
func ShapeClusterMetrics(data json.RawMessage) (json.RawMessage, error) {
	cl, err := clusterOf(data)
	if err != nil {
		return nil, err
	}
	return envelope(cl.obj("metrics"), nil)
}

// NodeMetrics reads GET /kubernetes/{uuid}/nodes/{name}/metrics.
func NodeMetrics(ctx context.Context, c *api.Client, cluster, node, timeRange string) (json.RawMessage, error) {
	enum, err := TimeRangeEnum(timeRange)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryK8sNode, map[string]any{"uuid": cluster, "range": enum})
	if err != nil {
		return nil, err
	}
	return ShapeNodeMetrics(data, node)
}

// ShapeNodeMetrics is the REST body of a node: the kubelet series ready, cpu_m and mem_bytes, and the series of its
// server as vps_<name>. GraphQL names the usage series cpu_usage (a ratio of the allocatable CPU) and
// memory_usage (bytes): cpu_m is the ratio times allocatable.cpuM.
func ShapeNodeMetrics(data json.RawMessage, node string) (json.RawMessage, error) {
	cl, err := clusterOf(data)
	if err != nil {
		return nil, err
	}
	for _, n := range cl.list("nodes") {
		if n.str("name") != node {
			continue
		}
		cpuM := n.obj("allocatable").f64("cpuM")
		rename := func(name string) (string, func(float64) float64) {
			switch name {
			case "cpu_usage":
				return "cpu_m", func(v float64) float64 { return math.Round(v*cpuM*1000) / 1000 }
			case "memory_usage":
				return "mem_bytes", nil
			}
			return name, nil
		}
		m := n.obj("metrics")
		extra := obj{}
		for _, s := range n.obj("vps").obj("metrics").list("series") {
			extra = append(extra, kv{"vps_" + s.str("name"), pairs(s, nil)})
		}
		return envelopeWith(m, rename, extra)
	}
	return nil, &api.APIError{StatusCode: 404, Detail: fmt.Sprintf("Node %s not found", strings.TrimSpace(node))}
}

// clusterOf is the cluster of the answer; null is the 404 of the REST route.
func clusterOf(data json.RawMessage) (row, error) {
	var top map[string]any
	if err := decode(data, &top); err != nil {
		return nil, err
	}
	cl, ok := top["kubernetesCluster"].(map[string]any)
	if !ok {
		return nil, &api.APIError{StatusCode: 404, Detail: "Cluster not found"}
	}
	return row(cl), nil
}

func envelope(m row, rename func(string) (string, func(float64) float64)) (json.RawMessage, error) {
	return envelopeWith(m, rename, nil)
}

func envelopeWith(m row, rename func(string) (string, func(float64) float64), extra obj) (json.RawMessage, error) {
	series := obj{}
	for _, s := range m.list("series") {
		name, conv := s.str("name"), (func(float64) float64)(nil)
		if rename != nil {
			name, conv = rename(name)
		}
		series = append(series, kv{name, pairs(s, conv)})
	}
	series = append(series, extra...)
	return marshal(obj{{"start", m.num("start")}, {"end", m.num("end")}, {"step", m.num("step")}, {"metrics", series}})
}

// pairs is a series as [[ts, value], ...].
func pairs(s row, conv func(float64) float64) [][2]any {
	out := make([][2]any, 0)
	for _, p := range s.list("points") {
		var v any = p.num("value")
		if conv != nil {
			v = conv(p.f64("value"))
		}
		out = append(out, [2]any{p.num("ts"), v})
	}
	return out
}

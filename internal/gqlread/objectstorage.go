package gqlread

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/api"
)

// `cubecli s3 usage` and `s3 events destination deliveries`: GET /object-storage/usage and
// GET /object-storage/event-destinations/{uuid}/deliveries.

const (
	queryUsage = `query ObjectStorageUsage($period: String, $projectId: ID, $tier: String, $tag: [String!]) {
  objectStorageUsage(period: $period, projectId: $projectId, tier: $tier, tag: $tag) {
    period since until metricsAvailable totalCost projectedCost availableMonths
    tiers {
      tier { uuid slug name media }
      storageGibHours storageGibMonth egressBytes cdnBytes classARequests classBRequests classBCdnRequests
      replicationEgressBytes cost projectedCost
      freeTier {
        storageGbMonth { included used }
        egressGb { included used }
        requests { included used }
      }
    }
    buckets {
      uuid name status projectId tierUuid storageGibHours storageGibMonth egressBytes cdnBytes classARequests
      classBRequests classBCdnRequests replicationEgressBytes cost tags { key value }
    }
  }
}`
	queryDeliveries = `query ObjectStorageEventDeliveries($destinationUuid: ID!, $status: DeliveryStatus, $limit: Int!, $before: Count) {
  objectStorageEventDeliveries(destinationUuid: $destinationUuid, status: $status, limit: $limit, before: $before) {
    available
    deliveries {
      tsMs eventId deliveryId eventType bucketUuid ruleUuid objectKey attempt
      status httpStatus latencyMs error
    }
  }
}`
)

// UsageParams are the filters of `s3 usage`; zero values are not sent.
type UsageParams struct {
	Period    string
	ProjectID int
	Tier      string
	Tags      []string // key or key=value, all must match
}

// UsageVars builds the variables of the usage query.
func UsageVars(p UsageParams) map[string]any {
	vars := map[string]any{}
	if p.Period != "" {
		vars["period"] = p.Period
	}
	if p.ProjectID > 0 {
		vars["projectId"] = strconv.Itoa(p.ProjectID)
	}
	if p.Tier != "" {
		vars["tier"] = p.Tier
	}
	if len(p.Tags) > 0 {
		vars["tag"] = p.Tags
	}
	return vars
}

// Usage reads GET /object-storage/usage.
func Usage(ctx context.Context, c *api.Client, p UsageParams) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryUsage, UsageVars(p))
	if err != nil {
		return nil, err
	}
	return ShapeUsage(data)
}

func quantities(r row) obj {
	return obj{{"storage_gib_hours", r.nullable("storageGibHours")}, {"storage_gib_month", r.nullable("storageGibMonth")},
		{"egress_bytes", r.nullable("egressBytes")}, {"cdn_bytes", r.nullable("cdnBytes")},
		{"class_a_requests", r.nullable("classARequests")}, {"class_b_requests", r.nullable("classBRequests")},
		{"class_b_cdn_requests", r.nullable("classBCdnRequests")}, {"replication_egress_bytes", r.nullable("replicationEgressBytes")}}
}

func freeItem(r row) obj {
	return obj{{"included", r.num("included")}, {"used", r.nullable("used")}}
}

// ShapeUsage is the REST body. since and until are UTC times without offset; the tags of a bucket are an object.
func ShapeUsage(data json.RawMessage) (json.RawMessage, error) {
	u, err := objOf(data, "objectStorageUsage")
	if err != nil {
		return nil, err
	}
	tiers := make([]obj, 0)
	for _, t := range u.list("tiers") {
		ti := t.obj("tier")
		ft := t.obj("freeTier")
		o := obj{{"tier", obj{{"uuid", ti.str("uuid")}, {"slug", ti.str("slug")}, {"name", ti.str("name")}, {"media", ti.str("media")}}}}
		o = append(o, quantities(t)...)
		o = append(o, kv{"cost", t.num("cost")}, kv{"projected_cost", t.num("projectedCost")},
			kv{"free_tier", obj{{"storage_gb_month", freeItem(ft.obj("storageGbMonth"))}, {"egress_gb", freeItem(ft.obj("egressGb"))},
				{"requests", freeItem(ft.obj("requests"))}}})
		tiers = append(tiers, o)
	}
	buckets := make([]obj, 0)
	for _, b := range u.list("buckets") {
		var project any
		if s, ok := b["projectId"].(string); ok {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				project = n
			} else {
				project = s
			}
		}
		tags := obj{}
		for _, t := range b.list("tags") {
			tags = append(tags, kv{t.str("key"), t.str("value")})
		}
		o := obj{{"uuid", b.str("uuid")}, {"name", b.str("name")}, {"status", b.str("status")}, {"project_id", project}, {"tier_uuid", b.str("tierUuid")}}
		o = append(o, quantities(b)...)
		o = append(o, kv{"cost", b.num("cost")}, kv{"tags", tags})
		buckets = append(buckets, o)
	}
	months, _ := u["availableMonths"].([]any)
	if months == nil {
		months = []any{}
	}
	return marshal(obj{{"period", u.str("period")}, {"since", tsNaive(u.i64("since"))}, {"until", tsNaive(u.i64("until"))},
		{"metrics_available", u["metricsAvailable"]}, {"total_cost", u.num("totalCost")}, {"projected_cost", u.num("projectedCost")},
		{"tiers", tiers}, {"buckets", buckets}, {"available_months", months}})
}

// DeliveriesParams are the flags of `s3 events destination deliveries`.
type DeliveriesParams struct {
	Destination string
	Status      string // success, failed or dead; empty is every status
	Limit       int    // 0 is the default, 50
	BeforeMs    int64  // 0 is now
}

// DefaultDeliveriesLimit is the page size of the REST route when none was asked for.
const DefaultDeliveriesLimit = 50

// DeliveriesVars builds the variables of the deliveries query.
func DeliveriesVars(p DeliveriesParams) map[string]any {
	limit := p.Limit
	if limit <= 0 {
		limit = DefaultDeliveriesLimit
	}
	vars := map[string]any{"destinationUuid": p.Destination, "limit": limit}
	if p.Status != "" {
		vars["status"] = strings.ToUpper(p.Status)
	}
	if p.BeforeMs > 0 {
		vars["before"] = p.BeforeMs
	}
	return vars
}

// Deliveries reads GET .../deliveries. bucketNames maps a bucket uuid to its name (the answer has only the uuid).
func Deliveries(ctx context.Context, c *api.Client, p DeliveriesParams, bucketNames map[string]string) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryDeliveries, DeliveriesVars(p))
	if err != nil {
		return nil, err
	}
	return ShapeDeliveries(data, DeliveriesVars(p)["limit"].(int), bucketNames)
}

// ShapeDeliveries is the REST body. next_before is the time of the last row when the page is full. `available`
// false (ClickHouse did not answer) was the 503 of the REST route.
func ShapeDeliveries(data json.RawMessage, limit int, bucketNames map[string]string) (json.RawMessage, error) {
	d, err := objOf(data, "objectStorageEventDeliveries")
	if err != nil {
		return nil, err
	}
	if ok, _ := d["available"].(bool); !ok {
		return nil, &api.APIError{StatusCode: 503, Detail: "The delivery history is temporarily unavailable"}
	}
	rows := d.list("deliveries")
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		var name any
		if n, ok := bucketNames[r.str("bucketUuid")]; ok {
			name = n
		}
		out = append(out, obj{{"ts", tsMsNaive(r.i64("tsMs"))}, {"ts_ms", r.num("tsMs")}, {"event_id", r.str("eventId")},
			{"delivery_id", r.str("deliveryId")}, {"event_type", r.str("eventType")}, {"bucket_uuid", r.str("bucketUuid")},
			{"bucket_name", name}, {"rule_uuid", r.str("ruleUuid")}, {"object_key", r.str("objectKey")}, {"attempt", r.num("attempt")},
			{"status", strings.ToLower(r.str("status"))}, {"http_status", r.num("httpStatus")}, {"latency_ms", r.num("latencyMs")},
			{"error", r.str("error")}})
	}
	var next any
	if len(rows) > 0 && len(rows) >= limit {
		next = rows[len(rows)-1].num("tsMs")
	}
	return marshal(obj{{"deliveries", out}, {"next_before", next}})
}

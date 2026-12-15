# REST shape fixtures (CDN Log Explorer, F11)

Recorded REST answers and their GraphQL equivalents for the REST routes that have an external consumer (the
CLI, the four SDKs, terraform, ansible, the skills, web-v2 and the dashboard). A client that moves a route from REST to
GraphQL translates the same input to the query below, gets the answer below and must give the same output as it gave
for the REST answer. All data is synthetic: documentation addresses (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24,
2001:db8::/32), `*.example` domains, ASN 64496-64511 and made-up identifiers. No secret, no customer data.

The REST shapes are those of cubepath-api on `origin/main` (response models, handlers and tests). The GraphQL side
is the public schema plus the frozen contract (`docs/contract/cdn-logs/`): the query validates against both, and
every answer carries exactly the selected fields (`internal/restshape`).

## Files of a route

Each route has a directory `<id>/`:

| File | What |
|---|---|
| `rest.request.json` | `method`, `path`, `query` (parameters) or `body`, and the HTTP `status` of the answer |
| `rest.response.json` | the REST answer body |
| `graphql.query.graphql` | the equivalent query (one operation, variables only for what changes) |
| `graphql.variables.json` | its variables |
| `graphql.response.json` | the GraphQL answer, `{"data": ...}`, with the same numbers as the REST one |

`index.json` lists every route: id, REST method and path (`{zone}`, `{destination}`, `{cluster}`, `{database}` stand for
the identifiers of the fixtures), consumers, GraphQL fields, a note about what the client has to translate, and
`derived_numbers` (numbers GraphQL carries that REST does not, because the client computes them in one of the two).

Conventions that hold for every route: REST `snake_case` is GraphQL `camelCase`; REST timestamps are strings
(`YYYY-MM-DD HH:MM:SS` or RFC 3339), GraphQL `Timestamp` is Unix seconds and `Count` fields named `...Ms` or `...Us` are
Unix milliseconds or microseconds; the analytics window is `minutes` (30 here) in both. Everything the REST route
derived that has no GraphQL field is in the note of the route.

## Routes

| REST route | GraphQL field(s) | Directory | Consumers |
|---|---|---|---|
| `GET /cdn/zones/{zone}/metrics/bandwidth` | `cdnBandwidthByRegion` | `cdn-metrics-bandwidth-region/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/bandwidth` | `cdnBandwidth` | `cdn-metrics-bandwidth-time/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/blocked` | `cdnBlocked` | `cdn-metrics-blocked/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/cache` | `cdnCache` | `cdn-metrics-cache/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/file-extensions` | `cdnFileExtensions` | `cdn-metrics-file-extensions/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/latency` | `cdnLatency` | `cdn-metrics-latency/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/latency-timeseries` | `cdnLatencySeries` | `cdn-metrics-latency-timeseries/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/origin` | `cdnOriginSummary` | `cdn-metrics-origin/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/origin-servers` | `cdnOriginServers` | `cdn-metrics-origin-servers/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/origin-timeseries` | `cdnOriginSeries` | `cdn-metrics-origin-timeseries/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/pops` | `cdnPops` | `cdn-metrics-pops/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/requests` | `cdnRequests` | `cdn-metrics-requests/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/status-codes` | `cdnStatusCodes` | `cdn-metrics-status-codes/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/status-series` | `cdnStatusSeries` | `cdn-metrics-status-series/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/summary` | `cdnSummary` | `cdn-metrics-summary/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-asn` | `cdnTopAsns` | `cdn-metrics-top-asn/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-cached-urls` | `cdnTopCachedUrls` | `cdn-metrics-top-cached-urls/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-countries` | `cdnTopCountries` | `cdn-metrics-top-countries/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-ips` | `cdnTopIps` | `cdn-metrics-top-ips/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-ja4` | `cdnTopJa4` | `cdn-metrics-top-ja4/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills |
| `GET /cdn/zones/{zone}/metrics/top-referers` | `cdnTopReferers` | `cdn-metrics-top-referers/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-uncached-urls` | `cdnTopUncachedUrls` | `cdn-metrics-top-uncached-urls/` | go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-urls` | `cdnTopUrls` | `cdn-metrics-top-urls/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/top-user-agents` | `cdnTopUserAgents` | `cdn-metrics-top-user-agents/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/waf` | `cdnWafSummary`, `cdnWafRules`, `cdnWafPaths`, `cdnWafCountries` | `cdn-metrics-waf/` | cubecli, skills, dashboard |
| `GET /cdn/zones/{zone}/metrics/waf/events` | `cdnWafEvents` | `cdn-metrics-waf-events/` | cubecli, skills |
| `GET /cdn/zones/{zone}/security-analytics` | `cdnSecurityTop` | `cdn-security-analytics/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/security-analytics` | `cdnSecurityTop` | `cdn-security-analytics-rule/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /cdn/zones/{zone}/security-events` | `cdnSecurityEvents` | `cdn-security-events/` | cubecli, dashboard |
| `GET /cdn/zones/{zone}/security-analytics/timeline` | `cdnSecurityTimeline` | `cdn-security-timeline/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `POST /ddos-mitigation/traffic-capture` | `ddosTrafficCapture` | `ddos-traffic-capture/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, dashboard |
| `POST /ddos-mitigation/traffic-capture/stats` | `ddosTrafficStats` | `ddos-traffic-stats/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible, dashboard |
| `GET /kubernetes/{cluster}/metrics` | `kubernetesCluster` | `kubernetes-metrics/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible |
| `GET /kubernetes/{cluster}/nodes/worker-1/metrics` | `kubernetesCluster` | `kubernetes-node-metrics/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible |
| `GET /managed-databases/{database}/metrics` | `managedDatabase` | `managed-database-metrics/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, ansible |
| `GET /managed-databases/{database}` | `managedDatabase` | `managed-database-detail/` | cubecli, ansible |
| `GET /object-storage/event-destinations/{destination}/deliveries` | `objectStorageEventDeliveries` | `object-storage-event-deliveries/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, dashboard |
| `GET /object-storage/usage` | `objectStorageUsage` | `object-storage-usage/` | cubecli, go-sdk, node-sdk, php-sdk, python-sdk, terraform, ansible, skills, dashboard |
| `GET /tools/network-latency` | `networkLatency` | `tools-network-latency/` | web-v2 |

Routes of annex B that have no external consumer (`rule-impact`, `attack-incidents`, the five DNS `metrics/*`,
`protected-ips`) are not here: only the dashboard and the MCP read them and they have their own tests.
`managed-database-metrics` and `managed-database-detail` (F15) are not in the frozen F4-F6 contract: they are the public type
`ManagedDatabase` of cubepath-graphql `cdnlogs-f15-graphql`. `managed-database-detail` has only the blocks that type replaces.

## How to copy them

`scripts/sync-restshape.sh` copies the fixtures to the public repos under `--repos-root DIR` (and the
two private ones that use them) at the path each uses, keeping only the routes whose consumers include that repo. It
never commits and does nothing without `--apply`. The two private repos (dashboard, web-v2) are only written when
`--private-root DIR` says where they live (no default, so the main checkouts are never touched by accident); without
it they are skipped with a message:

```
scripts/sync-restshape.sh                 # shows what it would copy
scripts/sync-restshape.sh --apply         # copies
scripts/sync-restshape.sh --repos-root DIR --private-root DIR --apply
```

Regenerate nothing by hand: a fixture is edited in this directory and synced again. The test
`go test ./internal/restshape/` checks them.

A sync that changes a query or adds a route breaks the contract tests of the clients until each one follows: they compare
their query with `graphql.query.graphql` byte for byte and pin the routes (node-sdk counts them in
`src/restshape_contract.test.ts`, cubecli wants a contract case for every route id in `internal/gqlread/contract_test.go`).
The sync of 2026-12-15 (`resolvedRule` and `displayLabel`) changes the queries of `cdn-security-events` and
`cdn-security-analytics` and adds `cdn-security-analytics-rule`: sync it together with the change of each client, and the
dashboard vendors `schema/schema.graphql` again. Release those clients only once this image serves `/graphql`: before
that, a query that asks for `resolvedRule` or `displayLabel` fails validation (`data: null`, `GRAPHQL_VALIDATION_FAILED`).

## What the client translates

### `cdn-metrics-bandwidth-region`

group_by=region is the separate field cdnBandwidthByRegion.

### `cdn-metrics-bandwidth-time`

group_by=time. Bytes per second, same unit.

### `cdn-metrics-cache`

REST gives one point per bucket with hits and misses side by side plus the totals; GraphQL gives one row per (bucket, cache status). Totals and rates are summed by the client (or read from cdnSummary).

### `cdn-metrics-file-extensions`

The REST response has no zone_uuid, domain or period_minutes.

### `cdn-metrics-latency`

ttfb.<kind>.p50_ms is <kind>.p50 (GraphQL percentiles are 0 when samples is 0; REST gives null).

### `cdn-metrics-origin`

error_rate ((failed + status5xx) * 100 / originRequests) and the two offload percentages are derived by the REST route; GraphQL returns the counters and the client computes them. bytes_from_origin is bytesRead; edge_requests and edge_bytes_sent are edgeRequests and edgeBytes (null in REST and 0 in GraphQL when edgeIncluded is false).

### `cdn-metrics-origin-servers`

share_pct (one decimal, as the handler rounds it) and error_rate are derived by REST; the origin_uuid/origin_name/priority/weight/health_* fields are joined from MySQL by REST (match_servers) and null here: GraphQL cdnOriginServers has no such fields in the contract (it is an impossible 1:1 until a match is added). last_seen (RFC 3339 to the second, no milliseconds) is lastSeenMs (Unix ms). answered is origin_requests - failed.

### `cdn-metrics-origin-timeseries`

answered is origin_requests - failed.

### `cdn-metrics-requests`

REST timestamp is 'YYYY-MM-DD HH:MM:SS' UTC; GraphQL ts is Unix seconds.

### `cdn-metrics-status-codes`

snake_case status_2xx becomes camelCase status2xx.

### `cdn-metrics-summary`

REST window from/to are RFC 3339 strings; GraphQL from/to are Unix seconds. compare=previous_period is compare: PREVIOUS_PERIOD. REST domain and period_minutes have no GraphQL field (the caller knows both).

### `cdn-metrics-top-asn`

asn_name is organization. REST falls back to 'AS<n>' for an empty name; GraphQL returns the stored text.

### `cdn-metrics-top-countries`

country_code is country (ISO alpha-2); country_name has no GraphQL field and the REST route fills it with the same code (country_name = country in cubepath-api), so there is no name to recover: a client that wants a display name maps the code itself (Intl.DisplayNames or its own table) and must not expect the REST one.

### `cdn-metrics-top-ips`

country_code is country, asn_name is organization. Needs cdn_visitors:view; window at most 360 minutes.

### `cdn-metrics-top-ja4`

user_agent_sample is userAgent (nullable in GraphQL). Needs cdn_visitors:view.

### `cdn-metrics-top-referers`

referer_host is referer ('' no referer, '(other)' no host).

### `cdn-metrics-top-user-agents`

Needs cdn_visitors:view in both: REST 403, GraphQL FORBIDDEN reason visitor_permission.

### `cdn-metrics-waf`

One REST route is four GraphQL fields in one document (aliases summary, rules, paths, countries); the REST limit is fixed at 20 and is the argument limit. ruleset null in REST is '' in GraphQL.

### `cdn-metrics-waf-events`

timestamp (RFC 3339 with ms) is timestampMs (Unix ms). The REST envelope has visitor_data_visible; GraphQL returns clientIp null without the permission and no flag.

### `cdn-security-analytics`

by is lower case in REST and the enum CdnSecurityTopBy in GraphQL. domain, period_minutes, retention_days and visitor_data_visible have no GraphQL field. The REST label is displayLabel (since 2026-12-15): by=reason the readable name of rep_firehol, bot_js_score, bot_ja4_mismatch and bot_no_score (REASON_LABELS), by=rule the name of the rule (fixture cdn-security-analytics-rule), label for the rest. label stays what it was: the key, the organization for asn. No reason of this fixture has a readable name, so displayLabel is label here.

### `cdn-security-analytics-rule`

by=rule. The REST label is displayLabel: the name of the rule the key stands for, resolved by the service against the rules of the zone (cdn_rules, the WAF rules included) and the managed protections (MANAGED_RULES), and the key when it has no name (allow_methods, waf, a rule deleted since). label is the key as the edge wrote it. resolvedRule (kind, uuid, name, type) is the rule of the key, resolved as the events resolve theirs with no reason (waf, which the edge writes only for the managed WAF, is system like its events); REST has only the label. The rule of the zone behind this fixture is 3c2d1e0f-7a8b-4c9d-8e1f-2a3b4c5d6e7f, Block scanners (firewall_ua); r0b0c0d0e names a rule deleted since. domain, period_minutes, retention_days and visitor_data_visible have no GraphQL field.

### `cdn-security-events`

REST rule_kind, rule_uuid, rule_name and rule_type are resolvedRule.kind, uuid, name and type (since 2026-12-15): the service resolves the rule against the rules of the zone (cdn_rules, the WAF rules included) and the managed protections as the route did (RuleResolver), the would rule for a monitored event, and null is null. REST action and reason are derived by the client from blockReason and wouldReason (action_for_reason: monitored when blockReason is empty and wouldReason is not, and then reason is wouldReason, otherwise blockReason); rule and wouldRule are the matchers the edge wrote. In these fixtures both events have an empty rule and a reason that is not a system one, so resolvedRule is kind unknown (system is only for waf, the managed rules and empty_ua without a rule). REST bot_score (1 to 99, null when the request had no browser signals) is botScore, an additive field of CdnSecurityEvent since 2026-12-12: the same number, null for the same requests, and like the REST field it is not visitor data (cdn:read is enough). next_cursor (opaque string) is nextCursor (timestampMs, requestId) passed as `after`. retention_days has no GraphQL field. REST ja4 null is '' in GraphQL for a row with no fingerprint. The cursor of this fixture is the base64url of {t,i} the REST route builds.

### `cdn-security-timeline`

The REST body is a bare JSON array. bucket is bucketSeconds. ts: RFC 3339 string vs Unix seconds.

### `ddos-traffic-capture`

REST body fields are snake_case lists (include_protocols) and the GraphQL filter is the input DdosCaptureFilter with camelCase names, DdosProtocol enums and Unix-seconds startTime/endTime. REST timestamp (ISO, microseconds) is tsUs (Unix microseconds); total_logs, start_time, end_time, action (derive from isDrop) have no GraphQL field. src_country null is '' in GraphQL. REST limit may go to 100000, GraphQL to 20000 (D28).

### `ddos-traffic-stats`

interval '1m' is the enum M1 (10s S10, 30s S30, 5m M5, 15m M15, 1h H1). The per-second rates (pass_pps, pass_bps...) and the totals (total_pass, total_drop, total_packets, dropped_packets, edge_available) are derived by the client from the buckets and intervalSeconds (edge null = edge_available false). dropped = max(total - pass, drop) is already in buckets.

### `kubernetes-metrics`

The REST `metrics` object (name -> [[ts, value]]) is series[] ({name, unit, points}); time_range 1h is TimeRange H1. Same series names. B.2: the route is deleted after F15.

### `kubernetes-node-metrics`

The node is one element of KubernetesCluster.nodes (filter by name in the client). Kubelet series are renamed: cpu_m (millicores) becomes cpu_usage (RATIO of the allocatable CPU: cpu_m / 2000 in this fixture, 2000 m being the node's allocatable), mem_bytes becomes memory_usage (same bytes), ready is the same. The REST route always returns the six vps_* series (VPS_METRICS: cpu_usage, disk_read_usage, disk_write_usage, network_receive_usage, network_transmit_usage, memory_usage) next to the kubelet ones; they come from nodes.vps.metrics (names without the vps_ prefix). GraphQL returns only what `metrics:` lists, so a client that must give the same output as REST asks for all six VPSMetric values (CPU_USAGE, DISK_READ, DISK_WRITE, NETWORK_RECEIVE, NETWORK_TRANSMIT, MEMORY_USAGE), as this query does; asking only for [CPU_USAGE] drops five series.

### `managed-database-metrics`

The REST `metrics` object (name -> [[ts, value]]) is series[] ({name, unit, points}) of ManagedDatabase.metrics; time_range 1h is TimeRange H1 (only 1h 3h 6h 12h 24h 3d 7d 30d exist) and the `metrics` list is the `metrics` argument (null = the default list of the engine). Same series names. start, end and step are the same. B.2: the route is deleted after F15.

### `managed-database-detail`

Only the blocks F15 replaces: engine_version, health, metrics_available and nodes (the rest of the detail stays REST: name, plan, endpoint, backups...). camelCase becomes snake_case, polledAt, lastArchivedTs and the other timestamps stay Unix seconds, `details` is a dict in REST holding only the keys the engine has (the null ones of the flat GraphQL type are left out). In ClickHouse and Kafka the fields are the service's, as REST.

### `object-storage-event-deliveries`

status is lower case in REST and the enum DeliveryStatus in GraphQL. ts (naive ISO, ms) is derived from tsMs; bucket_name is not in GraphQL (the client resolves it with the bucket list). next_before is the tsMs of the last row when the page is full: the client passes it as `before`. GraphQL available=false (ClickHouse down) replaces the REST 503.

### `object-storage-usage`

Parity to the cent is the condition of D32: every figure here is the same number in both. since/until are 'YYYY-MM-DDTHH:MM:SS' (UTC, no offset) in REST and Unix seconds in GraphQL. Bucket tags are a JSON object in REST and a list of {key, value} in GraphQL. project_id (REST query) is projectId (ID); tag is repeated `key` or `key=value`. The terraform data source keeps its own schema and maps these fields.

### `tools-network-latency`

Anonymous in both. stats (avg/min/max/samples), ip_version, target_label, generated_at, the per-target country filter, the sort (global zone first, then average) and the dropping of probes with average 0 stay in web-v2 (lib/networkFilters.ts). time_series[].timestamp is points[].ts and latency_ms is latencyMs. 'Unknown' country/ASN of REST is '' and null in GraphQL. The country filter of REST drops probes: GraphQL returns every probe.


# Reads over GraphQL (`internal/gqlread`)

The commands that used the REST analytics routes read the same numbers from the public GraphQL endpoint through the
transport of `graphql-transport.md`. Flags, tables and `--json` output keep their names and shape: `internal/gqlread`
sends the query and turns the answer back into the body the REST route returned (`Fetch` and `Shape*` are separate, the
second is pure).

| Command | REST route it replaced | GraphQL field(s) |
|---|---|---|
| `cdn metrics summary` | `GET /cdn/zones/{z}/metrics/summary` | `cdnSummary` |
| `cdn metrics requests` | `.../metrics/requests` | `cdnRequests` |
| `cdn metrics bandwidth` (`--group-by time\|region`) | `.../metrics/bandwidth` | `cdnBandwidth`, `cdnBandwidthByRegion` |
| `cdn metrics cache` | `.../metrics/cache` | `cdnCache` |
| `cdn metrics status-codes` | `.../metrics/status-codes` | `cdnStatusCodes` |
| `cdn metrics top-urls`, `top-countries`, `top-asn`, `top-user-agents`, `top-ja4` | `.../metrics/top-*` | `cdnTopUrls`, `cdnTopCountries`, `cdnTopAsns`, `cdnTopUserAgents`, `cdnTopJa4` |
| `cdn metrics blocked`, `pops`, `file-extensions` | `.../metrics/blocked`, `pops`, `file-extensions` | `cdnBlocked`, `cdnPops`, `cdnFileExtensions` |
| `cdn metrics waf` | `.../metrics/waf` | `cdnWafSummary`, `cdnWafRules`, `cdnWafPaths`, `cdnWafCountries` in one document |
| `cdn metrics waf-events` | `.../metrics/waf/events` | `cdnWafEvents` |
| `cdn events` | `.../security-events` | `cdnSecurityEvents` |
| `cdn security-top` | `.../security-analytics` | `cdnSecurityTop` |
| `ddos-mitigation traffic capture` | `POST /ddos-mitigation/traffic-capture` | `ddosTrafficCapture` |
| `ddos-mitigation traffic stats` | `POST /ddos-mitigation/traffic-capture/stats` | `ddosTrafficStats` |
| `kubernetes metrics [--node]` | `GET /kubernetes/{c}/metrics`, `.../nodes/{n}/metrics` | `KubernetesCluster.metrics`, `KubernetesNode.metrics` |
| `managed-database metrics` | `GET /managed-databases/{uuid}/metrics` | `ManagedDatabase.metrics` |
| `managed-database show` (health, nodes) | the blocks `engine_version`, `health`, `metrics_available`, `nodes` of `GET /managed-databases/{uuid}` | `ManagedDatabase.engineVersion`, `health`, `metricsAvailable`, `nodes` |
| `s3 usage` | `GET /object-storage/usage` | `objectStorageUsage` |
| `s3 events destination deliveries` | `.../event-destinations/{d}/deliveries` | `objectStorageEventDeliveries` |

There is no fallback to the REST route: if the GraphQL read fails, the command fails with the error of the server
(`extensions.code` and `reason`, see `graphql-transport.md`). `managed-database show` still reads the inventory (name, plan,
endpoint, backups) from `GET /managed-databases/{uuid}` and puts the four blocks of the metrics store, read from GraphQL, over
the REST body (same keys, same place; `--json` prints the merge). If that GraphQL read fails, `show` keeps the four blocks
of the REST body as they came and prints a warning on stderr: the inventory never depends on GraphQL. The protected IPs of DDoS capture and the rules of a zone are
configuration, not analytics, and stay on REST.

## What the output keeps and what it loses

The tests of `internal/gqlread` (`contract_test.go`) run each `Shape*` on the recorded GraphQL answers of
`internal/testdata/restshape` and compare the result with the recorded REST body. The commands' tests do the same
end to end with `--json`. They pass with these differences, which are fields GraphQL has no equivalent for:

- `domain`, and `from` and `to` of the routes that snap the window on the server (everything but the summary): left
  out. `zone_uuid`, `period_minutes`, `interval_seconds` and `group_by` are what the command sent.
- `visitor_data_visible` of `cdn metrics waf-events` and `cdn security-top`: left out. Without the permission the visitor
  fields are `null`, as the table of `cdn events` already shows with `-`. `cdn events --json` prints `events` and
  `next_cursor` only, without the `retention_days` and `visitor_data_visible` of the REST page, as it did before.
- `top-countries` `country_name` is the country code, as the REST handler filled it (the recorded fixture, which
  spells the names, is wrong on this point).
- `cdn events`: GraphQL returns the matcher the edge wrote (`rule`) and the block reason, not the action and the rule
  name. The client resolves `action`, `rule_kind`, `rule_uuid`, `rule_name` and `rule_type` as the API did
  (`RuleResolver`, `action_for_reason`), with the rules of the zone read once with `GET /cdn/zones/{z}/rules`. `--rule`
  is turned into the four matcher names the edge can use. An event whose rule name is empty is `unknown`, unless the
  reason is `waf` or `empty_ua`.
- `cdn security-top`: `by=rule` gets the name of the rule from the zone's rules and `by=reason` the readable label of
  the few reasons that have one, as REST did. `retention_days` is 30.
- `cdn events`: `bot_score` is `botScore` of the event (1 to 99, null when the request had no score), as the REST route
  gave it.
- `ddos-mitigation traffic capture|stats`: `endTime` is the end of the window rounded up to the second, `startTime` is cut.
- `ddos-mitigation traffic stats`: the per-second rates and the totals are computed from the buckets and
  `intervalSeconds`, as `merge_traffic_buckets` did (`count / interval`, `bytes * 8 / interval`, two decimals). The
  server caps a capture at 20 000 packets (`--limit`), not 100 000.
- `kubernetes metrics --node`: `cpu_usage` (a ratio of the allocatable CPU) becomes `cpu_m` with
  `allocatable.cpuM`, `memory_usage` becomes `mem_bytes`, and the series of the node's server are `vps_<name>`.
- `managed-database metrics`: `--range` is one of `1h 3h 6h 12h 24h 3d 7d 30d` (the REST route took any `<n>h` or `<n>d`);
  another value fails before any request. The metrics store being down is a `METRICS_UNAVAILABLE` error (REST answered 200
  with empty series); an unknown metric name is a 400 from the server. Series the instance has no data for come back empty.
- `managed-database show`: `health.details` holds the keys the engine has (PostgreSQL, Valkey, ClickHouse, Kafka), the
  null ones of the flat GraphQL type are left out; for PostgreSQL and Valkey the row keys outside the schema are not served.
  An instance the REST route does not know is its 404, without a GraphQL request. When GraphQL does not know the instance
  or its read fails, `show` keeps the four blocks of the REST body and warns on stderr (see above).
- `s3 events destination deliveries`: the bucket name is looked up in the bucket list; `available: false` is the 503 it
  used to be.
- Numbers come back as the server wrote them; a float that was `12980100.0` in the REST body is `12980100`.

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
of the REST body as they came and prints a warning on stderr: the inventory never depends on GraphQL. The protected IPs of
DDoS capture are configuration, not analytics, and stay on REST, as does the check of `cdn events --rule` (below).

`resolvedRule` (events) and `displayLabel` (ranking) are fields of cubepath-graphql `174929e`, newer than the server
deployed when they were adopted here. Against a server without them `cdn events` and `cdn security-top` fail for every
user: the document does not validate (`Cannot query field "resolvedRule" on type "CdnSecurityEvent"`, `data` null).
`internal/gqlschema/schema.graphql` is the schema the client needs (its README says which commit): the tests validate
every GraphQL document of the client against it, and `make release-check`, which the release workflow runs before
GoReleaser, sends every document to api.cubepath.com without a credential and fails when the API refuses one. So a
release fails until the server it needs is deployed.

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
- `cdn events`: `rule_kind`, `rule_uuid`, `rule_name` and `rule_type` are `resolvedRule` of the event (`kind`, `uuid`,
  `name`, `type`). The service resolves the rule the edge wrote against every rule the zone has now (the WAF rules and the
  edge rules, disabled or expired ones too) and the protections of the platform, as `RuleResolver` of the REST route did,
  and for a `monitored` event it resolves the rule in monitor mode. The client keeps no copy of the rule names and reads no
  rules to name them. `action` and `reason` have no field: the client derives them from `blockReason` and `wouldReason`
  as `action_for_reason` did (`monitored` when only `wouldReason` is set, and then `reason` is `wouldReason`).
- `cdn events --rule <uuid>`: the filter is the four matcher names the edge can give the rule (`ruleNames`). GraphQL does
  not check that the uuid is a rule of the zone, and the REST route answered 404 `Rule not found` when it was not. So the
  command reads that one rule once, before the first page, with `GET /cdn/zones/{z}/rules/{uuid}` (which answers for a rule
  of any type, the WAF ones too, and checks the zone first as the REST route did), and a 404 there stops it before any
  GraphQL read. Neither argument becomes another path: a zone no zone id can be (anything but letters, digits and `-`) is
  the 404 of the zone, `CDN zone not found`, without a request (the REST route never translated that text), and rule text
  no rule id can have is asked as the nil uuid, which no rule has, so the API answers what the REST route did (the 404 of
  the zone, else `Rule not found`). The uuid must match the stored one as written, as the REST route compared it; a
  spelling the database matches otherwise (upper case) prints the English `Rule not found`. The other 404s come from the
  API in the language of the account, as the REST route's did.
- `cdn events`, which error comes first when two things are wrong. The REST route checked the zone, then `minutes`,
  `limit` and `action`, the visitor permission of `client_ip`, its syntax, the rule, the country and the cursor. The
  command checks the flags it can before any request (`--minutes`, `--limit`, `--action`, the syntax of `--client-ip`,
  `--country`, `--cursor`, and with `--rule` the text of the zone and of the rule), reads the rule of `--rule` in the
  place of the REST check, and the server checks the zone and the visitor permission when it reads the events. With one
  thing wrong the same check refuses the command. With two the first error can differ: a wrong flag is reported before a
  zone that does not exist (REST: the zone; with `--rule` the zone is checked with the rule, after `--minutes`,
  `--limit`, `--action` and `--client-ip` only), and a member without `cdn_visitors:view` who passes `--client-ip` gets
  a wrong `--client-ip` or a `--rule` that is not a rule of the zone reported before the missing permission (REST: `403`
  for the permission first).
- `cdn security-top`: `label` is `displayLabel` of the row, the label the REST route gave: `by=rule` the name of the rule
  (the key when it has none: `allow_methods`, `waf`, a rule deleted since or a short name two rules share), `by=reason` the
  readable text of the four reasons that have one, the key or the organization (ASN) otherwise. No rules are read.
  `retention_days` is 30.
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

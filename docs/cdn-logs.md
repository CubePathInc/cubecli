# cubecli cdn logs

Search the request logs of a CDN zone from the terminal. It is the command-line side of the Log Explorer of the
dashboard: same data, same query language, same permissions, same limits. It only reads.

```
cubecli cdn logs <zone_uuid|all> [flags]
cubecli cdn logs export <zone_uuid|all> [flags]
```

`<zone_uuid>` is the UUID of the zone (`cubecli cdn zone list`). The word `all` reads every zone of the
organization that is not deleted; a `host = "..."` condition narrows it to one hostname.

## Flags

| Flag | Meaning |
|---|---|
| `--q` | The query (below). Without it, every row of the window. |
| `--since` | Window that ends now: `90s`, `15m`, `2h`, `7d`, `1d12h`. Default `1h`; at most `30d`. |
| `--from`, `--to` | An absolute window: RFC 3339 (`2026-12-10T10:00:00Z`) or Unix milliseconds. `--to` defaults to now. Not together with `--since`. |
| `--dataset` | `requests` (default), `origin_requests` (the attempts of the edge against your origin) or `security_events`. |
| `--fields` | Columns to return, comma separated, camelCase (`host,path,status,cacheStatus,totalTimeMs`). Default: the server set. |
| `--limit` | Rows in total (default 100, at most 5 000), read in pages of 200 by cursor. |
| `--cursor` | Continue after a cursor (`<timestampMs>:<requestId>`) printed as `More rows: --cursor ...`. |
| `--follow` | Poll for new rows until Ctrl-C (below). |
| `--output` | `table` (default) or `json`. The global `--json` is the same as `--output json`. |

`export` takes the same selection flags plus `--format csv\|ndjson` (default `csv`), `--out <file>` and `--force`.

## Query language

Fields are the camelCase names of the log catalog: `status`, `method`, `host`, `path`, `country`, `cacheStatus`,
`outcome`, `totalTimeMs`, `requestId`... The server tells you when a name is unknown and suggests the closest one.

```
status >= 500 AND cacheStatus = "MISS" AND host = "static.example.com"
outcome = "mitigated" AND NOT country in ("ES", "FR")
path startsWith "/api/" AND method in ("POST", "PUT")
requestId = "3f9c2e..."
```

- Operators: `=`, `!=`, `>`, `>=`, `<`, `<=` (numbers only), `:` (contains), `in (...)`, `NOT in (...)`, and the calls
  `startsWith(field, "x")`, `endsWith(field, "x")`, `contains(field, "x")`, `exists(field)`. `AND`, `OR`, `NOT` and
  parentheses combine them (any case).
- A 32 character hex value alone is `requestId = ...`. A quoted string alone is "path contains" (slow).
- Limits: 1 500 characters, 10 conditions, 50 values per `in`, depth 4. Values are never patterns: `%`, `_` and `\` mean
  themselves.
- A syntax error prints the query with a `^` under the position:

```
✗ unexpected end of query (at position 15)
  status >= 5 AND
                 ^
```

## Windows that are too large

The server estimates the rows a query reads. If it is too many it refuses the read and says the longest window that
would be admitted (`maxMinutes`) and the fields whose condition would make it cheaper (`suggestedFilters`); the command
prints both. Shorten `--since` or add a condition on those fields.

## Pagination

`--limit 500` reads three pages (200, 200, 100). If there are more rows than `--limit`, stderr says
`More rows: --cursor <value>`; pass it back with the same query and window. With `--output json` the cursor is the
`next` field of the result. The listing stops 15 seconds before now: the ingest needs that long to land a row.

## --follow

```
cubecli cdn logs <zone_uuid> --follow --q 'status >= 500'
```

Prints the last 15 minutes (`--since` changes it; `--limit` is how many rows of it, at most 200), then polls every 5 s
and prints new rows oldest first, one line each (`time  field=value ...`), or one JSON object per line with
`--output json`. Each poll re-reads the last 30 s and drops the repeats by request id, because a row can land after one
with a later time. More than 200 new rows in 5 s shows the 200 most recent and says so: narrow the query.

It ends with Ctrl-C (exit 0), when the 60 minute session of the server ends (run it again), or on an error that waiting
does not fix (permission, syntax). A short `RATE_LIMITED` or an unavailable backend is retried; after 5 failed polls in a
row it gives up. An organization has at most 2 live sessions.

## Export

```
cubecli cdn logs export <zone_uuid> --format csv --since 24h --q 'status >= 500' --out errors.csv
cubecli cdn logs export <zone_uuid> --format ndjson --fields host,path,status | jq .
```

At most 5 000 rows and 8 MiB (whichever comes first; stderr says when the export was cut) and a window of 7 days. The
file is created with mode 0600 (an existing one is refused without `--force`, which also sets it to 0600; a symbolic
link is always refused). With `--json` and `--out` the file is written and the summary is printed. The server prefixes a CSV cell that
starts with `= + - @` with `'` so a spreadsheet does not run it as a formula.

## Third-party text

Paths, hostnames, User-Agent, referers and every other text the visitors control are untrusted. The table, the
`--follow` lines, error messages and exports print them with control characters escaped (`\n`, `\r`, `\t`, `\x1b`,
`\u{202e}` for bidirectional overrides); a backslash in a field the server marks as untrusted is doubled so the output is
unambiguous. `--output json` and the NDJSON export keep the values as the server sent them but write DEL, C1, bidi and the other
invisible characters as `\uXXXX` JSON escapes, so the output stays valid JSON and never carries them raw. In CSV they
are `\xNN` / `\u{XXXX}`.

## Permissions and visitor data

Needs `cdn:read`. The fields that identify the visitor (`clientIp`, `userAgent`, `ja4`, `ja4s`, `referer`, `queryKeys`,
`acceptLanguage`, and for now `hasQuery`, `refererHost`, `serverHost`) need `cdn_visitors:view` too, also as a condition.
Every read of them is audited by the server and has its own, lower, budget; the command warns when `--fields` names one.
Without the permission the server omits them from the rows (`visitorDataVisible: false`) and refuses them in `--q`
(`FORBIDDEN`, reason `visitor_permission`).

## Errors

| Code / reason | What the command shows |
|---|---|
| `BAD_USER_INPUT` `syntax` | The server text and the query with a caret at `position`. |
| `BAD_USER_INPUT` `filter` | The field and, if there is one, the closest field name. |
| `BAD_USER_INPUT` `range` | `maxMinutes` and `suggestedFilters`. |
| `BAD_USER_INPUT` `window`, `limit`, `cursor` | The server text. |
| `FORBIDDEN` `visitor_permission` | The field and the permission it needs. |
| `NOT_FOUND` `zone_not_found`, `host_unverified` | The server text. |
| `RATE_LIMITED` `budget`, `visitor_budget`, `org_busy` | Waits and retries up to 3 times when `retryAfterMs` is 10 s or less; otherwise fails and says how long to wait. |
| `METRICS_UNAVAILABLE` | The server text; `--follow` retries. |

The exit code is 1 on any error.

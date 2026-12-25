# CubeCLI

The official command-line interface for [CubePath Cloud](https://cubepath.com).

Built in Go — single binary, no dependencies, blazing fast.

## Installation

### Quick install (Linux / macOS)

```bash
curl -fsSL https://raw.githubusercontent.com/CubePathInc/cubecli/main/install.sh | sh
```

### Manual download

Download the latest release for your platform from the [Releases](https://github.com/CubePathInc/cubecli/releases) page.

### From source

```bash
go install github.com/CubePathInc/cubecli@latest
```

### Self-update

Once installed, CubeCLI can update itself:

```bash
cubecli update
```

## Quick Start

```bash
# Log in (asks for an API token)
cubecli login

# List your projects
cubecli project list

# List VPS instances
cubecli vps list

# Get help on any command
cubecli <command> --help
```

## Authentication

`cubecli login` stores your credentials in a profile. It asks for an API
token, which you create in the dashboard at
https://my.cubepath.com/organization/tokens. Once the CubePath API supports
browser sign-in, the same command opens your browser instead, with no update
needed.

```bash
# Log in the active profile ('default' if there is none)
cubecli login

# Log in a named profile
cubecli login work

# See how every profile is authenticated (and the active organization's plan)
cubecli auth status

# Remove the stored credentials
cubecli logout work
cubecli logout --all
```

### CI and scripts

For non-interactive use, store a token in a profile or pass it through the
environment:

```bash
# Store a token in a profile (prompts for it and validates it)
cubecli login ci --token

# Or use an environment variable, which overrides every profile
export CUBE_API_TOKEN="your-api-token"

# Optionally override the API URL
export CUBE_API_URL="https://api.cubepath.com"
```

`cubecli profile add` and `cubecli config setup` still read a token from stdin
when it is piped, so existing scripts keep working.

A token limited to some projects works the same way in `CUBE_API_TOKEN` (for CI): `login --token` and
`cubecli auth status` print "Access: limited to N projects" for it. See [docs/limited-tokens.md](docs/limited-tokens.md).

CubeCLI reads credentials from (in order):

1. `CUBE_API_TOKEN` environment variable
2. Active profile in `~/.cubecli/config.json`

## AI agent skills

The [CubePath skills](https://github.com/CubePathInc/skills) teach AI coding
agents (Claude Code, Codex, Gemini CLI, Cursor) to manage CubePath with
cubecli. After your first `cubecli login`, CubeCLI offers to install them for
the agents it finds on your machine (skip with `--skip-skills`).

```bash
cubecli skills install                  # detected agents
cubecli skills install --agent claude   # ~/.claude/skills (Claude Code)
cubecli skills install --agent agents   # ~/.agents/skills (Codex, Gemini CLI, Cursor)
cubecli skills install --project        # ./.claude/skills or ./.agents/skills, to commit with a repo
cubecli skills list                     # installed versions, updates available
cubecli skills update
cubecli skills uninstall
```

Downloads are checked against the release's SHA256SUMS. CubeCLI only touches
skill folders it installed itself, and leaves alone any you have edited unless
you pass `--force`. In Claude Code you can install them as a plugin instead:
`/plugin marketplace add CubePathInc/skills`.

## MCP server

The CubePath MCP server (`https://mcp.cubepath.com/mcp`) gives AI agents
direct access to your infrastructure through tools. `cubecli login` also offers
to add it to the agents on your machine (skip with `--skip-mcp`).

```bash
cubecli mcp install                     # every agent found on this machine
cubecli mcp install --agent claude      # claude, codex, gemini, cursor or vscode
cubecli mcp status
cubecli mcp uninstall
```

Only the server URL is written to each agent's configuration. The first time
an agent connects, it opens your browser to approve the access, where you
choose the organizations (one or several) and the permissions. With several
organizations the write permissions are ticked by hand and apply to the
organization each request names. Disconnect agents at any time at
https://my.cubepath.com/account/connections.

## Profiles (multiple accounts and organizations)

Each profile holds the credentials of one organization. Log in once per
organization and switch between them.

```bash
# Log in a new profile (one API token per organization)
cubecli login work
cubecli login personal

# Point a profile at a different API URL (e.g. staging)
cubecli login staging --api-url https://api.staging.cubepath.com

# Log in and make it the active profile
cubecli login work --use

# List configured profiles (active marked with *)
cubecli profile list

# Switch the active profile
cubecli profile use work

# Show the active profile
cubecli profile current

# Override per invocation without changing the active profile
cubecli --profile personal vps list
CUBE_PROFILE=personal cubecli vps list

# Remove a profile
cubecli profile delete work

# Rename a profile
cubecli profile rename work corp
```

Legacy configs with a single `api_token` field are migrated automatically into
a profile called `default` the first time you run CubeCLI.

## Commands

### Account

| Command | Description |
|---------|-------------|
| `cubecli org plan` | Organization plan (Free, Pro, Business, Enterprise): status, interval, price in USD, current period, renewal, scheduled change or cancellation, monthly credit and plan invoices. Read only |
| `cubecli project list\|show\|create\|update\|delete` | Projects |
| `cubecli ssh-key list\|create\|update\|delete` | SSH keys |
| `cubecli feedback [message...]` | Send feedback to the CubePath team (`--topic`, `--sentiment`; the message can also be piped in) |

`cubecli auth status` also shows the plan of the active profile's organization
(`Free`, `Pro, renews 2026-11-01`, `Pro, ends 2026-11-01` when a cancellation is
scheduled). In `--json` the active profile carries the `plan` block of
`/account/me` (`null` on Free). Plans are bought, changed, cancelled and
resumed from the dashboard Plan page (https://my.cubepath.com/organization/plan),
not from cubecli.

Send feedback (3 per hour per IP address; the message is read from stdin when no words are given):

```bash
cubecli feedback "Creating a VPS from the CLI is great"
cubecli feedback --topic billing --sentiment negative the invoice page is confusing
echo "Please add a dark theme" | cubecli feedback --topic dashboard
```

### Compute

| Command | Description |
|---------|-------------|
| `cubecli vps create` | Create a new VPS instance (`--template <name>` or `--snapshot <uuid>`; `--addon vps-port-10g` for the 10 Gbps port, hourly projects in Barcelona, Houston and Miami) |
| `cubecli vps list` | List all VPS instances |
| `cubecli vps show <id>` | Show VPS details |
| `cubecli vps destroy <id>` | Destroy a VPS instance |
| `cubecli vps addon remove <id> <slug\|uuid>` | Remove a billing add-on, for example the 10 Gbps port (`vps-port-10g`). Billing stops at once |
| `cubecli vps power start\|stop\|restart\|reset <id>` | Power management |
| `cubecli vps resize <id> --plan <name> [--grow-disk]` | Resize a VPS (CPU and RAM; the disk stays unless `--grow-disk`, which is permanent) |
| `cubecli vps change-password <id>` | Change root password |
| `cubecli vps reinstall <id>` | Reinstall OS |
| `cubecli vps backup list\|create\|restore\|delete <id>` | Backup management |
| `cubecli vps backup settings\|configure <id>` | Auto-backup settings |
| `cubecli snapshot list\|get\|quota` | VPS snapshots of the organization, limits and price |
| `cubecli snapshot create --vps <id> --name <name> [--backup <id>]` | Take a snapshot of a VPS now, or convert one of its completed backups |
| `cubecli snapshot update\|rename\|move-project <uuid>` | Rename, describe or move a snapshot |
| `cubecli snapshot delete <uuid>` | Delete a snapshot and stop its billing |
| `cubecli vps iso list\|mount\|unmount <id>` | ISO management |
| `cubecli vps plan list` | List available plans |
| `cubecli vps template list` | List OS templates |
| `cubecli vps protection <id> --enable\|--disable` | Destruction protection |
| `cubecli vps move-project <id> --project <id>` | Move to another project |
| `cubecli vps spot <id>` | Spot block of a spot VPS: interruption notice with countdown and risk. Exits 3 while a notice is open |
| `cubecli vps ssh-key add\|remove <id> <key_id>` | SSH keys of a VPS |
| `cubecli vps network attach\|detach <id>` | Private network |
| `cubecli vps console <id>` | Console session (use it from the CubePath panel) |
| `cubecli spot interruptions [--state notified\|completed\|completed_by_customer\|cancelled] [--project <id> --vps <id> --since <iso> --before <iso> --limit N]` | Spot interruptions of the organization, newest first |
| `cubecli spot capacity [--location <code>] [--plan <name>]` | Spot plans that can be ordered and their 30-day interruption band |
| `cubecli spot rules list\|create\|update\|delete` | Send spot events (`notice`, `interrupted`, `risk`, `cancelled`) to a signed webhook or channel |
| `cubecli availability-group list\|show\|create\|delete\|add-vps\|remove-vps\|move-project` | Availability groups |

VPS snapshots are permanent copies of a VPS disk, taken directly from the server (backups do not need to be enabled) or converted from a completed backup. They do not expire with the backup retention, survive the source VPS and are billed per GB actually stored per month (compressed, never more than the full disk) until deleted; `snapshot list` and `snapshot get` show the disk and the stored size (`-` and an "up to" cost, the full disk, until the snapshot is available). Deploy one in any location on a plan with at least the same disk:

```bash
cubecli snapshot create --vps 20467 --name web-01-golden             # snapshot the VPS now
cubecli vps backup list 20467                                        # or pick a completed backup
cubecli snapshot create --vps 20467 --backup 991 --name web-01-old   # and convert it
cubecli snapshot get <uuid>                                          # wait for status available
cubecli vps create --snapshot <uuid> --name web-02 --plan gp.small \
  --location us-mia-1 --project 655 --ssh 3
```

Custom cloud-init and apps are not available with `--snapshot`. Linux deploys apply the hostname, user, password and SSH keys and regenerate the machine-id; Windows keeps the SID and licence of the source server.

### Baremetal

A server is named by its uuid wherever a command takes `<uuid>` (the ID column of
`cubecli baremetal list`). Server numbers are no longer accepted: the API dropped them,
so a script that passed a number has to pass the uuid instead. The baremetal target of
a route, BGP peer, load balancer or alert is the uuid too.

`baremetal deploy` takes `--billing-period monthly|quarterly|semiannually|yearly` (months paid up
front and renewed at the same period; default `monthly`), `--payment-method card|bank_transfer`
(default `card`) and `--idempotency-key <key>`. A bank transfer order charges nothing: it creates an
unpaid invoice due in 3 days, prints the bank details and the server is delivered when the payment is
received. It always sends an `Idempotency-Key`: yours, or a generated one that is printed so you can
retry the same order safely. Bank transfer cannot be combined with account balance.

```bash
cubecli baremetal deploy -p 1 -l Barcelona -m <model> --hostname srv1 --password '...' \
  --billing-period yearly --payment-method bank_transfer
```

| Command | Description |
|---------|-------------|
| `cubecli baremetal deploy` | Deploy a new baremetal server |
| `cubecli baremetal list` | List all baremetal servers |
| `cubecli baremetal show <uuid>` | Show server details |
| `cubecli baremetal sensors <uuid>` | Show BMC sensor data |
| `cubecli baremetal power start\|stop\|restart <uuid>` | Power management |
| `cubecli baremetal reinstall start\|status\|cancel <uuid>` | OS reinstallation |
| `cubecli baremetal monitoring enable\|disable\|status <uuid>` | Monitoring |
| `cubecli baremetal rescue <uuid>` | Boot into rescue mode |
| `cubecli baremetal reset-bmc <uuid>` | Reset the BMC |
| `cubecli baremetal ipmi <uuid>` | Open the remote console (IPMI or KVM) with a temporary username and password |
| `cubecli baremetal model list` | List available models, with the monthly equivalent and saving of each longer billing period the model sells |
| `cubecli baremetal os <uuid>` | Installable OS and disk layouts |
| `cubecli baremetal protection\|move-project <uuid>` | Protection and project moves |
| `cubecli baremetal ssh-key add\|remove <uuid> <key_id>` | SSH keys of a server |
| `cubecli baremetal network attach\|detach <uuid>` | Private network |

### Networking

| Command | Description |
|---------|-------------|
| `cubecli network create\|list\|update\|delete` | Private networks |
| `cubecli network route list\|create\|delete` | Static routes |
| `cubecli network bgp-peer list\|create\|update\|delete` | BGP sessions (dynamic routes) |
| `cubecli network move-project <id>` | Move a network to another project |
| `cubecli firewall group list\|show\|create\|update\|delete` | VPS firewall groups |
| `cubecli firewall group clone <id> --project <id>` | Copy a group, with its rules, into another project |
| `cubecli firewall assign <vps_id> --group <id>` | Set the firewall groups of a VPS |
| `cubecli nat-gateway plans\|list\|show\|create\|update\|delete\|resize\|move\|protection` | NAT gateways |
| `cubecli floating-ip list\|acquire\|release` | Floating IP management |
| `cubecli floating-ip assign\|unassign <address>` | IP assignment (`--vps <id>` or `--baremetal <uuid>`) |
| `cubecli floating-ip reverse-dns <address>` | Reverse DNS |
| `cubecli location list` | List available locations |
| `cubecli ddos-attack list` | View DDoS attack history |
| `cubecli ddos-attack details\|traffic <id>` | Attack details and traffic |
| `cubecli ddos-mitigation ips` | Premium-protected IPs |
| `cubecli ddos-mitigation profile show\|update\|delete <ip>` | Protection profile of an IP; UDP validation: `--udp-validation-level` (0 off, 1 per-source limit only under a UDP attack, 2 strict, only with Always-On) and `--udp-src-pps` (100-65534, 0 = default) |
| `cubecli ddos-mitigation profile countries\|asns\|prefix-lists <ip>` | Filters of a profile (`set-*` to replace) |
| `cubecli ddos-mitigation rule list\|create\|delete\|delete-matching` | Edge firewall rules |
| `cubecli ddos-mitigation prefix-list list\|create\|delete\|entries\|add-entry\|remove-entry` | Prefix lists (the same lists as `cubecli lists`) |
| `cubecli ddos-mitigation countries\|asns` | Geo and ASN catalogs |
| `cubecli ddos-mitigation traffic protected-ips\|capture\|stats` | Traffic seen at the edge |

### DNS

| Command | Description |
|---------|-------------|
| `cubecli dns zone list\|show\|create\|delete` | Zone management |
| `cubecli dns zone verify\|scan <uuid>` | Zone verification & import |
| `cubecli dns record list\|create\|update\|delete` | Record management |
| `cubecli dns soa show\|update <uuid>` | SOA configuration |
| `cubecli dns zone create <domain> --zone-file <file>\|--scan` | Create and fill a zone |
| `cubecli dns zone import <uuid> <file>` | Import a BIND zone file |
| `cubecli dns zone move-project <uuid>` | Move a zone to another project |
| `cubecli dns healthcheck list\|get\|set\|delete` | Failover health checks (alias `hc`) |
| `cubecli dns hc history <zone> <record> [--range 24h\|7d\|30d\|90d]` | Uptime per location and recent incidents |
| `cubecli dns regions` | GeoDNS regions |

### Load Balancers

| Command | Description |
|---------|-------------|
| `cubecli lb list\|show\|create\|update\|delete` | LB management |
| `cubecli lb resize <uuid>` | Resize a load balancer |
| `cubecli lb listener create\|update\|delete` | Listener management |
| `cubecli lb target add\|update\|remove\|drain` | Target management |
| `cubecli lb health-check configure\|delete` | Health check config |
| `cubecli lb plan list` | List available plans |
| `cubecli lb target add-batch <uuid> <listener>` | Add up to 50 targets at once |
| `cubecli lb protection\|move-project <uuid>` | Protection and project moves |

### Managed Lists

IP and CIDR lists of your organization, used by CDN firewall rules, DDoS protection profiles, API tokens and managed databases (`--allowed-lists`). Countries and ASNs are chosen directly in the rules. Alias: `cubecli list`.

| Command | Description |
|---|---|
| `cubecli lists list [--kind ip] [-q name]` | Your lists and the CubePath ones (`cp-*`) |
| `cubecli lists show <uuid>` | A list and where it is used (CDN rules, DDoS profiles, API tokens, managed databases) |
| `cubecli lists create <name> [values...]` | Create a list, optionally with its first entries (`--file ips.txt` or `-` for stdin, `-d` description) |
| `cubecli lists update <uuid>` | Rename (`--name`) or change the description (`--description`) |
| `cubecli lists delete <uuid>` | Delete a list that nothing uses (`--force` skips the confirmation) |
| `cubecli lists items list <uuid>` | Entries, paged (`--limit`, `--offset`, `-q` prefix) |
| `cubecli lists items add <uuid> [values...]` | Add IPs or prefixes from arguments and/or `--file` (`-` for stdin) |
| `cubecli lists items remove <uuid> [values...]` | Remove entries; nothing is removed if one is not in the list |
| `cubecli lists items replace <uuid> [values...]` | Make the entries exactly the given ones (no values empties it) |

In a `--file`, one value per line; blank lines and `#` lines are skipped and `value # comment` stores a comment.

```bash
cubecli lists create scanners --file ips.txt -d "Known scanners"
cubecli lists items add <uuid> 203.0.113.7 198.51.100.0/24
cubecli lists items remove <uuid> --file gone.txt
```

### CDN

| Command | Description |
|---------|-------------|
| `cubecli cdn zone list\|show\|create\|update\|delete` | Zone management (`update` takes `--waf-mode` (off, log or block), `--waf-threshold`, `--waf-level`, `--waf-exclude-rule-ids`, `--waf-exclude-categories`; HTTPS with `--always-https`, `--min-tls 1.2\|1.3`, `--hsts`, `--hsts-max-age`, `--hsts-include-subdomains`, `--hsts-preload`; `--websockets`, `--image-transform`; JS challenge with `--challenge-ttl` (minutes) and `--challenge-difficulty`; a switch is turned off with `=false`) |
| `cubecli cdn zone pricing <uuid>` | Zone pricing details |
| `cubecli cdn origin list\|create\|update\|delete` | Origin management |
| `cubecli cdn rule list\|show\|create\|update\|delete` | Edge rules |
| `cubecli cdn waf list\|show\|create\|update\|delete` | WAF rules (`--type bypass --action '{"skip":["under_attack"]}' --match ...` skips under attack, managed WAF or rate limit for matching requests) |
| `cubecli cdn metrics summary\|requests\|bandwidth\|cache` | Analytics |
| `cubecli cdn metrics top-urls\|top-countries\|top-asn` | Top analytics |
| `cubecli cdn metrics waf\|waf-events <uuid>` | What the managed WAF (detection, log only) found |
| `cubecli cdn events <uuid>` | Blocked, rate limited and challenged requests (30 days) |
| `cubecli cdn under-attack on\|off\|status <uuid>` | JS challenge for a zone under attack (`on` stays on until `off`; `--duration 30m` sets an end, `--level 2\|3`; exceptions are `waf create --type bypass` rules) |
| `cubecli cdn bot-protection <uuid> --mode off\|log\|challenge\|block [--ai-crawlers allow\|block]` | Bot protection of a zone (`log` only records; the challenge answers 503 to clients without JavaScript, except them with a bypass rule that skips `bot_protection`) |
| `cubecli cdn security-level <uuid> --level off\|low\|medium\|high` | IP reputation level of a zone (except API clients with a bypass rule that skips `reputation`) |
| `cubecli cdn security-top <uuid> --by reason\|rule\|ip\|asn\|country\|path\|user_agent\|pop\|ja4 [--minutes N --limit N]` | Security events grouped by one dimension |
| `cubecli cdn cache limits <uuid>` | Read-only cache limits of a zone and their use |
| `cubecli cdn metrics top-ja4 <uuid>` | Top JA4 TLS fingerprints (needs visitor data permission) |
| `cubecli cdn plan list` | List available plans |
| `cubecli cdn cache purge\|purges <uuid>` | Purge the edge cache and follow it |
| `cubecli cdn token-auth enable\|disable\|rotate-secret\|sign-url` | Signed URLs |
| `cubecli cdn logs <uuid\|all>` | Search the request logs of a zone (or of all zones with `all`), newest first: `--q` query, `--since 1h` or `--from/--to`, `--dataset requests\|origin_requests\|security_events`, `--fields`, `--limit`, `--cursor`, `--follow`, `--output table\|json` (see [docs/cdn-logs.md](docs/cdn-logs.md)) |
| `cubecli cdn logs export <uuid\|all>` | Export the matching rows as CSV or NDJSON (`--format`, `--out`; at most 5 000 rows, 8 MiB and 7 days) |

Project collaborators (members limited to some projects, each with its own level) use the same commands; see
[docs/collaborators.md](docs/collaborators.md) for what changes. An API token can also be limited to some
projects (a collaborator creates theirs, and an owner or administrator can limit one): see
[docs/limited-tokens.md](docs/limited-tokens.md).

CDN analytics (`cdn metrics ...`, `cdn events`, `cdn security-top`), DDoS traffic capture and stats, Kubernetes metrics and
Object Storage usage and event deliveries are read over the GraphQL API with the same flags and the same `--json` output
as before (see [docs/graphql-reads.md](docs/graphql-reads.md)). Every request, REST or GraphQL, sends `User-Agent:
CubeCLI/<version>` and `X-CubePath-Client: cubecli/<version>`.

```bash
# Server errors of the last hour that missed the cache
cubecli cdn logs <zone_uuid> --q 'status >= 500 AND cacheStatus = "MISS"' --since 1h
# Tail what the WAF blocks, like tail -f (Ctrl-C to stop)
cubecli cdn logs <zone_uuid> --follow --q 'outcome = "mitigated"'
# A day of errors to a file
cubecli cdn logs export <zone_uuid> --format csv --since 24h --q 'status >= 500' --out errors.csv
```

### Object Storage

S3-compatible buckets (alias `s3`). Tiers take a slug, a uuid or `ia`; buckets
take their uuid or name.

| Command | Description |
|---------|-------------|
| `cubecli objectstorage tiers` | Tiers with endpoint, prices and free tier |
| `cubecli objectstorage bucket list\|get\|create\|update\|delete` | Bucket management (`create <name> --tier ia`, `delete --purge` also deletes the content) |
| `cubecli objectstorage bucket object-lock set <bucket> --mode governance\|compliance --days N\|--years N` | Change the default retention of a bucket with Object Lock (`--remove` drops a governance rule) |
| `cubecli objectstorage key list\|create\|update\|delete` | Access keys; the secret is shown once (`create --bypass-governance` for keys that may delete governance versions). `update` edits name, permission, buckets (`--bucket` or `--all-buckets`) and bypass in place; the key id and secret stay the same |
| `cubecli objectstorage usage [--period YYYY-MM] [--tag k=v]` | Month usage and cost per tier and bucket |
| `cubecli objectstorage presign <bucket>/<key> [--expires 1h]` | Temporary download link for one object, signed locally with your access key |
| `cubecli objectstorage bucket metrics <bucket> [--range 24h] [--part storage,traffic,responses]` | Stored size, traffic and responses over 1h to 30d (needs an API token: GraphQL) |
| `cubecli objectstorage bucket lifecycle get\|set\|delete <bucket>` | Lifecycle rules: `set --file rules.json` (or `-` for stdin) or `set --expire-days 30 --prefix logs/`; `--wait` until applied |
| `cubecli objectstorage replication list\|get\|create\|update\|delete\|resync <replication>` | Replicate a bucket to another CubePath bucket or to an external S3 bucket (takes the replication uuid or the source bucket name) |
| `cubecli objectstorage replication revoke <uuid>` | Stop a replication from another organization into one of your buckets |
| `cubecli objectstorage replication grant create\|list\|delete` | One use tokens that let another organization replicate into a bucket; the token is shown once |

```bash
cubecli s3 bucket create photos --tier ia --tag env=prod --tag team=web
cubecli s3 bucket list --tag env=prod --tag team     # key=value or just key; all must match
cubecli s3 bucket update photos --tag env=staging    # replaces every tag; --clear-tags removes them
cubecli s3 key create --name backups --tier ia --output env > .env.cubepath-storage   # new file; or rclone, aws
aws s3 ls s3://photos --endpoint-url https://eu.cubestorage.io --region eu
cubecli s3 bucket metrics photos --range 7d --part traffic        # egress, CDN and requests of the week
```

Lifecycle rules delete objects in the background, permanently. They are set through
cubecli, the API and the dashboard (the S3 `PutBucketLifecycleConfiguration` call
answers 403; reading them with S3 works). Setting rules replaces all of them; they are
applied within seconds (up to about 12 minutes after a previous change of the same bucket)
and objects go within 48 hours of their due date. In a versioned bucket an expiration
only adds a delete marker: add a `noncurrent_version_expiration` rule to free the space.
Incomplete multipart uploads are always aborted after 7 days.

```bash
cubecli s3 bucket lifecycle set logs --expire-days 30 --prefix logs/ --wait
cubecli s3 bucket lifecycle set photos --file rules.json    # {"rules": [{"id": "old-versions", "enabled": true,
                                                            #   "noncurrent_version_expiration": {"noncurrent_days": 30}}]}
cubecli s3 bucket lifecycle get photos
cubecli s3 bucket lifecycle delete photos
```

Replication copies every new object version of a bucket, asynchronously, to one
destination: another CubePath bucket of the same tier, or a bucket of an external S3
compatible provider over HTTPS (port 443 only). Versioning must be enabled on both
sides, and buckets with Object Lock cannot be sources. A CubePath destination lives in
the same location as the source, so it is not a disaster recovery copy: use an external
destination for an off site copy. Data sent to an external destination is billed as
egress of the source bucket. The secret of an external destination is never taken from
the command line: pipe it with `--secret-key-stdin` or set `CUBEPATH_REPL_SECRET`.

```bash
cubecli s3 replication create photos --dest-bucket photos-copy          # same organization
printf '%s' "$AWS_SECRET" | cubecli s3 replication create photos --external --provider aws \
  --endpoint s3.eu-west-1.amazonaws.com --region eu-west-1 --bucket acme-photos-backup \
  --access-key AKIA... --secret-key-stdin
cubecli s3 replication get photos                                       # health, initial copy, metrics
cubecli s3 replication update photos --enabled=false                    # pause; --enabled resumes
cubecli s3 replication resync photos --older-than-days 3
cubecli s3 replication grant create photos-backup --note "for Acme"     # another organization: give it the
cubecli s3 replication create photos --dest-bucket <uuid> --grant-token cprg_...   # token and the bucket uuid
```

Buckets are private. To serve one publicly, add it as the origin of a CDN zone:
`cubecli cdn origin create <zone_uuid> --name photos --bucket photos`. Deleting that
origin disconnects the bucket.

Object Lock (WORM) is chosen when the bucket is created and can never be added
later; it keeps versioning enabled and starts the bucket protected. Governance
retention can be bypassed by keys created with `--bypass-governance`; compliance
retention cannot be deleted or shortened by anyone before its date (cubecli asks
for confirmation unless `--yes`). Deleting a bucket keeps the versions still under
retention or legal hold (`bucket get` shows "Locked content kept") and they keep
being billed.

```bash
cubecli s3 bucket create veeam --tier ia --object-lock --accept-object-lock-terms   # Veeam sets retention per object
cubecli s3 bucket create archive --tier ia --object-lock --lock-mode governance --lock-days 30 --accept-object-lock-terms
cubecli s3 bucket object-lock set archive --mode governance --days 90 --accept-object-lock-terms
cubecli s3 key create --name veeam --tier ia --bucket veeam --bypass-governance --output aws
cubecli s3 bucket delete archive --purge --bypass-governance   # also deletes governance versions
```

Every bucket stores its objects encrypted with AES-256 (SSE-S3), at no charge;
there is nothing to configure and it cannot be turned off. `bucket get` shows it in
the "Encryption" row: `AES256 (all objects)`, `AES256 (new objects; older ones are
being encrypted)` while objects uploaded before the bucket default may still be
stored unencrypted, or `not applied yet`. SSE-KMS is not available; SSE-C (your own
key in each request) works through any S3 client.

```bash
cubecli s3 bucket get photos
```

Bucket tags (at most 50 per bucket) are managed with cubecli, the API and the
dashboard; S3 bucket tagging calls (`GetBucketTagging`, `PutBucketTagging`) answer
403. Object tags are standard S3 object tagging and work with any S3 client:

```bash
aws s3api put-object-tagging --bucket photos --key 2026/report.pdf \
  --tagging 'TagSet=[{Key=class,Value=archive}]' \
  --endpoint-url https://eu.cubestorage.io --region eu
```

To share one file for a while, sign a presigned URL. It is signed on your machine
(the secret is never sent), lasts at most 24 hours, always downloads as an
attachment, and every download counts as egress of the bucket. Deleting the access
key that signed it cuts the link before it expires. With `--endpoint` no login is needed:

```bash
export AWS_ACCESS_KEY_ID=CP... AWS_SECRET_ACCESS_KEY=...
cubecli s3 presign photos/2026/report.pdf --expires 6h
cubecli s3 presign photos/2026/report.pdf --endpoint https://eu.cubestorage.io --region eu --json
```

Event notifications send what happens in a bucket (objects created, removed or
tagged) to a signed webhook or to a Slack or Discord channel of Cloud Alerts. The
signing secret of a webhook is printed only by `create` and `rotate-secret`; after a
rotation the previous secret keeps signing for 24 hours. Every delivery carries
`CubePath-Timestamp` and `CubePath-Signature: v1=<hex HMAC-SHA256 of timestamp + "." + raw body>`;
reject deliveries older than 5 minutes.

```bash
cubecli s3 events destination create --name uploads-hook --webhook https://example.com/hooks/storage
cubecli s3 events destination create --name ops --channel <notificator id> --format cubepath
cubecli s3 events rule create --bucket photos --destination uploads-hook --events created,removed --prefix incoming/ --suffix .jpg
cubecli s3 events rule list --bucket photos
cubecli s3 events destination test uploads-hook
cubecli s3 events destination deliveries uploads-hook --status failed
cubecli s3 events destination rotate-secret uploads-hook
cubecli s3 events rule delete on-created-removed --bucket photos
```

### Spot instances

Plans ending in `.spot` use spare capacity at a lower price. A spot server gets an interruption notice
and is then deleted; keep what matters outside the server. `cubecli vps spot <id>` exits with status 3
while a notice is open, so a script can react. `cubecli vps list` has a Spot column (with the notice time or an elevated risk), `cubecli vps show` adds the risk and the interruption, and `cubecli vps plan list` marks the spot plans. Spot events go to the same destinations as the bucket
events (`cubecli s3 events destination ...`) through rules, signed the same way.

```bash
cubecli spot capacity --location us-mia-1
cubecli vps spot 12345 --json > /dev/null; [ $? -eq 3 ] && ./fail-over.sh
cubecli spot interruptions --state notified
cubecli spot rules create --name failover --destination uploads-hook --events notice,interrupted
cubecli spot rules update failover --disable
```

### Kubernetes

| Command | Description |
|---------|-------------|
| `cubecli kubernetes versions\|plans` | Versions and plans |
| `cubecli kubernetes list\|show\|create\|update\|delete` | Cluster management |
| `cubecli kubernetes kubeconfig\|move\|loadbalancers <uuid>` | Access and placement |
| `cubecli kubernetes kubeconfig regenerate <uuid> [--yes] [-o file]` | Issue a new kubeconfig and revoke the current one (see below) |
| `cubecli kubernetes protection <uuid>` | Destruction protection |
| `cubecli kubernetes metrics <uuid> [--node <name>]` | Cluster or node health metrics |
| `cubecli kubernetes node-pool ...` / `addon ...` | Node pools and addons |

`kubeconfig regenerate` issues a new client certificate and revokes the previous one within seconds: the kubeconfig you use today, and every tool or CI job that uses it, stops working, and the organization's owners, admins and members get a security email. Without `--yes` it asks you to type the cluster name. It waits (up to 5 minutes) until the new kubeconfig is active, then saves it to `-o <file>` (permissions 0600, also when the file exists) or prints it to stdout. If it fails, the previous kubeconfig is still valid. The API allows one regeneration per cluster every 10 minutes. `kubernetes show` prints the kubeconfig generation and certificate expiry.

```bash
cubecli kubernetes kubeconfig <uuid> -o kubeconfig.yaml               # download the current one
cubecli kubernetes kubeconfig regenerate <uuid> -o kubeconfig.yaml    # rotate it
```

### Managed Databases

MySQL, PostgreSQL, Valkey, ClickHouse and Apache Kafka, alias `mdb`; `cubecli mdb engines` lists the engines with their versions, node counts and what each supports, and `cubecli mdb plans` the versions each engine can be created with, the newest first. Each instance is one dedicated server per node at `<id>.cubemdb.io`, reached over TLS. Plans are priced per node. With 3 nodes (`--replicas 3`: high availability with automatic failover) `<id>.cubemdb.io` always answers on the primary and `<id>-ro.cubemdb.io` (`read_host` in `show` and `credentials`) on the healthy replicas. Daily backups are always on: choose their hour (UTC) and retention (1-30 days, 1-25 in ClickHouse and Apache Kafka).

| Command | Description |
|---------|-------------|
| `cubecli mdb engines` | Engines with versions, node counts and supported objects |
| `cubecli mdb plans [--engine <engine>]` | Plans per location, with the engine versions |
| `cubecli mdb list\|show\|create\|update\|delete` | Instance management (`--backup-hour`, `--backup-retention` on create and update, `--replicas 3`, `--allowed-cidrs a,b` and `--allowed-lists <list_uuid>,...` (Managed Lists of IPs, up to 10) on create, `--allowed-cidrs`, `--allowed-lists` or `--any-address` on update; `show` includes engine health, the allowed networks, the lists and the effective networks, the read endpoint, the nodes and, after a restore, its report) |
| `cubecli mdb scale <uuid> --replicas 1\|3\|--plan <uuid>` | Nodes (1 to 3 for high availability, 3 to 1) or vertical scaling; going down in nodes in Apache Kafka needs `--confirm-data-redundancy-loss` |
| `cubecli mdb failovers <uuid> [--range 24h\|7d\|30d\|90d]` | Changes of the primary of a 3-node database |
| `cubecli mdb credentials\|rotate-credentials <uuid>` | Admin connection credentials, with every endpoint (Apache Kafka also lists its Schema Registry, `https://<host>:8081`, with the same user and password) and the connection options |
| `cubecli mdb config show\|set <uuid>` | Engine parameters |
| `cubecli mdb metrics <uuid>` | Availability, connections, queries, CPU, memory, network, disk |
| `cubecli mdb database list\|create\|delete` | Logical databases |
| `cubecli mdb user list\|create\|update\|delete` | Database users (the password is shown once); in ClickHouse `--access-level read\|write\|admin` and `--database-scope a,b` (`--all-databases` on update) |
| `cubecli mdb topic list\|create\|update\|delete` | Apache Kafka topics (`--partitions`, `--retention-ms`, `--retention-bytes`, `--cleanup-policy`, `--max-message-bytes`, `--reset` on update) |
| `cubecli mdb acl list\|create\|delete` | Apache Kafka access rules of a user on topics (`--user`, `--role`, `--topic-pattern-type`, `--topic-pattern`) |
| `cubecli mdb backup <uuid>` | Start a backup now |
| `cubecli mdb restore <uuid> --name <name>` | New database from the backups (`--to-time`, `--topics`, `--plan`, `--project`) |
| `cubecli mdb protection <uuid>` | Destruction protection |

```bash
cubecli mdb create --name app-db --engine mysql --version 9.7 --plan <plan_uuid> --project 12 --backup-hour 3 --backup-retention 14
cubecli mdb credentials <uuid>
mysql -h <id>.cubemdb.io -u <user> -p --ssl-mode=VERIFY_IDENTITY
```

### Cloud Alerts

| Command | Description |
|---------|-------------|
| `cubecli alert notificator list\|show\|create\|update\|delete` | Channels: email, Slack, Discord, PagerDuty, Squadcast, signed webhook, Teams or Telegram. Public settings with `--config key=value`, secrets from a file with `--secret-file field=path` (never as an argument) |
| `cubecli alert channel types` | The channel types and the settings each one takes |
| `cubecli alert notificator rotate-secret <id>` | New signing secret for a signed webhook channel (the old one works 24 hours) |
| `cubecli alert list\|show\|create\|update\|delete` | Alerts on a signal of a VPS, baremetal server, Kubernetes cluster, load balancer, NAT gateway, CDN zone, managed database and more (a state signal needs no operator or threshold) |
| `cubecli alert catalog` | What can be watched: target types, signals, units and ranges |
| `cubecli alert history <id>` | When an alert fired and recovered |

Cloud Alerts is a plan feature. Creating alerts or channels, and edits that activate or change what an alert watches or where it notifies, return `403 plan_required:cloud_alerts` on a plan that does not include it; listing, history, disabling and deleting work on every plan.

### Video Transcoder

| Command | Description |
|---------|-------------|
| `cubecli transcoder create` | Submit a job (URL or S3 source, S3 destination) |
| `cubecli transcoder batch --file <json>` | Submit up to 1000 jobs |
| `cubecli transcoder list\|show\|outputs\|cancel` | Follow jobs and their files |

### Video Stream

CubePath Stream is video on demand: upload a file or import it from a URL, it is encoded to HLS in several qualities, and you embed the player page in an iframe. `stream` is also available as `video`. It needs the `video:read` and `video:write` login scopes. A library is `signed` (default, the files are only reachable through the player page) or `public`. Storage and delivery are billed as Object Storage and CDN usage; encoding is free within the monthly quota. See [docs/stream.md](docs/stream.md).

| Command | Description |
|---------|-------------|
| `cubecli stream library list\|show\|create\|update\|delete` | Libraries: protection (`--protection signed\|public`), qualities (`--resolutions 480,720,1080`), project |
| `cubecli stream library domains <library>` | Sites allowed to embed the player (`--set`, `--add`, `--remove`, `--clear`); a soft lock that only browsers honour |
| `cubecli stream library player <library>` | Player appearance: `--color`, `--lang`, `--rates`, `--control pip=false`, `--reset` |
| `cubecli stream library watermark set\|remove` | The image laid over the videos encoded from then on |
| `cubecli stream video upload <library> <file>` | Multipart upload, parts in parallel with retries and a progress bar; `--wait` follows the encoding |
| `cubecli stream video import <library> --url <url>` | Have CubePath download a public URL |
| `cubecli stream video list\|show\|update\|delete\|restore\|reencode\|abort` | Videos; a deleted one stays 7 days in the trash |
| `cubecli stream video wait <library> <video>` | Until the video is ready; fails if it failed |
| `cubecli stream video embed <library> <video>` | The iframe snippet (`--component` for the web component, signed libraries included) |
| `cubecli stream video playback <library> <video>` | The playback link for the `<cubepath-player>` web component (`--html`, `--expires-in`); it expires in signed libraries |
| `cubecli stream video subtitles add\|list\|update\|delete` | VTT or SRT files per language |
| `cubecli stream video chapters show\|set` | Chapters from a JSON or `0:00 Title` text file |
| `cubecli stream video poster show\|set\|reset` | Poster from one of the six stills or your own image |
| `cubecli stream usage` | Encoding, delivery, storage and views per library and month |
| `cubecli stream analytics <library> [video]` | Playback analytics of the last 7 days (up to 30) |

## Global Flags

```
--json           Output in JSON format
--profile        Profile to use (overrides CUBE_PROFILE and the active profile)
-v, --verbose    Enable verbose output
-h, --help       Help for any command
```

Destructive commands (`delete`, `destroy`, etc.) will prompt for confirmation unless `--force` / `-f` is passed.

## JSON Output

Every command supports `--json` for scripting and piping:

```bash
# Get VPS list as JSON
cubecli vps list --json

# Pipe to jq
cubecli vps list --json | jq '.[].vps[].name'

# Use in scripts
VPS_ID=$(cubecli vps list --json | jq -r '.[0].vps[0].id')
```

## Shell Completions

```bash
# Bash
cubecli completion bash > /etc/bash_completion.d/cubecli

# Zsh
cubecli completion zsh > "${fpath[1]}/_cubecli"

# Fish
cubecli completion fish > ~/.config/fish/completions/cubecli.fish

# PowerShell
cubecli completion powershell > cubecli.ps1
```

## Building from Source

```bash
git clone https://github.com/CubePathInc/cubecli.git
cd cubecli
make build
./cubecli version
```

### Build with version info

```bash
make build VERSION=1.0.0
```

## License

Copyright CubePath, Inc. All rights reserved.

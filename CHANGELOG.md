# Changelog

## 2.18.0 (2026-12-23)

- API tokens can be limited to some projects, and project collaborators can create their own. cubecli recognises them from the `X-CubePath-Limited` header the API sends on every answer to such a token.
- `login --token` and `auth status` print "Access: limited to N projects" for a limited token (and `auth status` also for `CUBE_API_TOKEN`). A token without the `account:read` scope reads "limited to some projects": the count needs that scope.
- A 403 or 404 for a limited token ends with "the resource does not exist or is outside this token's projects": a project that is not in the token answers 404, and organization-wide commands (billing, team, API tokens, floating IPs) answer 403.
- `project create`, `update` and `delete` say "A token limited to projects does not manage projects" for a limited token.
- A command that needs a project and got none (`400 Project ID is required`) tells a limited token to pass `--project` with one of the token's projects.
- The messages "collaborator tokens are paused" and "creating tokens is allowed by an organization administrator" come with the next step.
- New page [docs/limited-tokens.md](docs/limited-tokens.md); [docs/collaborators.md](docs/collaborators.md) says a collaborator can use OAuth or a limited token.

## 2.17.1 (2026-12-23)

- `vps plan list` shows "period only" for a plan sold only by period (1, 3, 6 or 12 months), which has no hourly price, instead of "$" or "$0.00". With `--json` the `price_per_hour: null` is passed through untouched.

## 2.17.0 (2026-12-22)

- `login` tells a project collaborator that the session is limited to their projects and their level on each (`cubecli project list` shows them). A collaborator without write permissions is told that writing needs the Editor or Project lead level on one of their projects.
- `project create`, `update` and `delete` say "Projects are managed by an organization administrator." when a project collaborator is refused.
- New page [docs/collaborators.md](docs/collaborators.md): what changes in cubecli for a project collaborator.

## 2.16.0 (2026-12-22)

- `kubernetes node-pool restart-node <cluster_uuid> <pool_uuid> <vps_id>` restarts one worker node: a Ready node is drained first (its pods move to the other workers), then its server restarts and it comes back once Ready. `--no-drain` restarts it without draining, cutting its pods, for when a restart failed because the drain did not finish. It asks for confirmation unless `-f`.
- `kubernetes show` lists the VPS ID of each node (what `restart-node` and `remove-node` take) and marks a node that is restarting.

## 2.15.0 (2026-12-19)

- `alert notificator create` and `update` take `--config key=value` for public settings and `--secret-file field=path` for secrets (a path of `-` reads standard input), so a routing key, bot token or webhook URL never shows as an argument. Secret fields are refused in `--config`.
- New channel types: PagerDuty, Squadcast, signed webhook, Teams and Telegram.
- `alert channel types` lists the channel types and their settings (`GET /triggers/notificators/types`).
- `alert notificator rotate-secret <id>` creates a new signing secret for a signed webhook channel; the previous one stays valid for 24 hours.
- `--webhook-url` still works for Slack and Discord, but `--secret-file webhook_url=<path>` keeps the URL out of the shell history.

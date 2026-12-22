# Changelog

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

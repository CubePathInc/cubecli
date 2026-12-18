# Changelog

## Unreleased

- `alert notificator create` and `update` take `--config key=value` for public settings and `--secret-file field=path` for secrets (a path of `-` reads standard input), so a routing key, bot token or webhook URL never shows as an argument. Secret fields are refused in `--config`.
- New channel types: PagerDuty, Squadcast, Better Stack, signed webhook, Teams and Telegram.
- `alert channel types` lists the channel types and their settings (`GET /triggers/notificators/types`).
- `alert notificator rotate-secret <id>` creates a new signing secret for a signed webhook channel; the previous one stays valid for 24 hours.
- `--webhook-url` still works for Slack and Discord, but `--secret-file webhook_url=<path>` keeps the URL out of the shell history.

# API tokens limited to projects

An API token can be limited to some projects of the organization. Two kinds of people have one:

- An organization **owner or administrator** who limited the token when creating it (for CI that must touch only
  one project).
- A **project collaborator**, who can create tokens only for their own projects, and only when an organization
  owner or administrator allows it (organization setting "Collaborators can create API tokens", off by default).

For a token that is not limited nothing changes in cubecli.

## What a limited token can do

The effective access is the **creator's access right now**, cut to the **scopes of the token** and to the
**projects of the token**:

- A collaborator's token never has more than the level the collaborator holds on each project at that moment. If
  they are made Reader on a project, the next command already behaves that way; if they lose the project, it
  answers 404.
- Projects created after the token do not enter it.
- Organization-wide commands answer 403 with a limited token: billing, team, API tokens, floating IPs, the
  alert channels, tickets. DNS zones follow their project. `cubecli project create`, `update` and `delete` do too.
- A resource of a project outside the token answers 404, the same as one that does not exist.
- `cubecli ssh-key create` works, and the token deletes only the SSH keys its creator created.
- A collaborator's token follows the organization setting. If an owner or administrator turns it off, **every
  collaborator token is paused** (403 "Collaborator tokens are paused") and works again, unchanged, when it is
  turned on.

## Logging in with a limited token

```
$ cubecli login ci --token
...
API token saved in profile "ci"
Access: limited to 2 projects
A token limited to projects reaches only those projects: organization-wide commands (...) answer 403 and other projects' resources 404.
```

cubecli knows the token is limited because the API sends the header `X-CubePath-Limited: projects` on every answer to
it. The number of projects comes from `GET /account/me`, which needs the `account:read` scope; without it cubecli
prints "Access: limited to some projects".

`cubecli auth status` shows the same in the Access column of the active profile and, for `CUBE_API_TOKEN` (CI,
where there is no profile on disk), in a line "CUBE_API_TOKEN access: limited to N projects". With `--json`:
`"limited": true` on the profile, and `"env_token_limited": true` at the top.

## Errors

| You see | It means |
|---|---|
| `... (the resource does not exist or is outside this token's projects ...)` on a 403 or 404 | The id is not in the token's projects, or the command is organization-wide. Check `cubecli project list`. |
| `Project ID is required: pass --project with one of the token's projects` | A limited token has no "default project": commands that create things (`vps create`, ...) need `--project`. |
| `A token limited to projects does not manage projects: ...` | `project create`, `update` and `delete` belong to an owner or administrator. |
| `Collaborator tokens are paused: ...` | The organization setting was turned off. Ask an owner or administrator. |
| `Creating tokens is allowed by an organization administrator.` | The setting is off, so a collaborator cannot create or widen a token. |
| `This API token is limited to projects: update terraform-provider-cubepath to 0.26.0 or later.` | Terraform provider too old for a limited token; cubecli is not affected. |

## In CI

```bash
export CUBE_API_TOKEN="..."   # a token limited to the CI project
cubecli auth status           # CUBE_API_TOKEN access: limited to 1 project
cubecli vps create --project 42 ...
```

The token sits in the CI secrets store like any other. Do not limit the token of software that manages floating IPs
(for example a billing integration): those commands are organization-wide and answer 403.

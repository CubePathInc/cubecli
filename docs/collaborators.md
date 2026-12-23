# cubecli as a project collaborator

A project collaborator is an organization member who reaches only the projects they were added to, each with
its own level. This page is what changes in cubecli for them. For everyone else (owner, admin, member, billing,
viewer and the organization's own roles) nothing changes.

## Logging in

`cubecli login` works the same way. The connection reaches all your projects in that organization: from the
command line you cannot pick a part of them. **The limit is not in the token: the API applies it on every call**,
with your projects and your level at that moment. Take a project away, or lower the level, and the next command
already behaves that way, with no new login.

After the login, if the account is limited to some projects, cubecli says so:

```
Limited to your projects ('cubecli project list') and to your level on each.
```

Write permissions are offered only if you are Editor or Project lead on at least one of your projects. Without
them the login is read only and cubecli says what is missing:

```
Read-only access granted: writing needs the Editor or Project lead level on one of your projects. Once you have it, run 'cubecli login <profile>' again. Limited to your projects ('cubecli project list') and to your level on each.
```

If you lose write access on all your projects, the connection stays read only even when it is given back later:
run `cubecli login` again to recover it. (`cubecli auth status` shows `read-only` or `read/write` for the token,
which is not your level in a project.)

## Levels

| Level | Can |
|---|---|
| Reader (`viewer`) | Look at the project without changing anything. |
| Editor (`editor`) | Power on and off, rename, update and manage the project's resources and use its credentials (kubeconfig, database passwords). Not: delete whole resources or move them, open a console or touch the root access of servers. |
| Project lead (`admin`) | Also delete whole resources and move them between projects. On servers: open the console, change the root password, reinstall, manage SSH keys and turn on rescue mode. Rotate or reset credentials (the CDN token secret, the passwords of database users) and copy or restore resources: restore a database, create a server from a snapshot, replicate a bucket, clone a firewall group. |

On dedicated servers a Project lead has the console, reinstall, rescue and power; an Editor can power them on and
off. Creating anything with a cost, at either level, needs the organization setting "Collaborators can create
resources with a cost" (off by default).

Your levels are in `GET /account/me` (`project_access`), or `cubecli project list`.

## What you will see

- `cubecli project list` and `show` list only your projects. Resources of other projects answer 404, not 403: they
  do not exist for you.
- `cubecli project create`, `update` and `delete` are refused with:

  ```
  Projects are managed by an organization administrator.
  ```

- A write your level does not allow answers 403 with the server's message, such as "This action needs a higher
  level on this project" or "This action needs the Project lead level". Ask an owner or administrator of the
  organization to raise your level or add the project.
- "Creating resources with a cost is allowed by an organization administrator": the spending setting is off.
- API tokens: a collaborator signs in with `cubecli login` (OAuth) **or** uses an API token limited to their
  projects, which they create themselves when an organization owner or administrator allows it (see
  [limited-tokens.md](limited-tokens.md)). A token never reaches more than the projects you hold at that moment.
- Nothing of the whole organization: billing, invoices, balance, team, SSO or organization settings.
- Support tickets: only the ones you opened yourself.

## Connecting an assistant (MCP)

An MCP connection of a collaborator is limited to their projects and levels. There you can choose a subset of your
projects; write permissions are offered only if you are Editor or Project lead in at least one of the chosen
projects, and each tool call is checked against the level you hold at that moment.

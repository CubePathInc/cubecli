# cubecli as a project collaborator

A project collaborator is an organization member who reaches only the projects they were added to, each with
its own level. This page is what changes in cubecli for them. For everyone else (owner, admin, member, billing,
viewer) nothing changes.

## Logging in

`cubecli login` works the same way. The consent screen shows your projects and your level on each, in fixed text:
you cannot narrow the selection for the command line, and cubecli asks for every permission the server supports.
**The limit is not in the token: the API applies it on every call**, with your projects and your level at that
moment. Take a project away, or lower your level, and the next command already behaves that way, with no new login.

After the login, if the account is limited to some projects, cubecli says so:

```
Limited to your projects ('cubecli project list') and to your level on each.
```

If you were not granted write permissions the usual read-only warning comes first, followed by that sentence.
(`cubecli auth status` shows `read-only` or `read/write` for the token, which is not your level in a project.)

## Levels

| Level | Can |
|---|---|
| Reader (`viewer`) | List and read what is in their projects. |
| Editor (`editor`) | Also change and create things in their projects. Anything that costs money needs the organization setting "Collaborators can create resources with cost" (off by default). Deleting a whole resource and moving resources between projects are not Editor actions. |
| Project lead (`admin`) | Also delete whole resources, move resources between projects, use the console of the project's dedicated servers and reinstall or rescue them (an Editor can power them on and off); paid actions, including a deployment paid with balance, still follow the organization setting. |

The levels open in waves as the platform enables them; a command whose wave is not open yet answers as if the
resource did not exist. Your levels are in `GET /account/me` (`project_access`), or `cubecli project list`.

## What you will see

- `cubecli project list` and `show` list only your projects. Resources of other projects answer 404, not 403: they
  do not exist for you.
- `cubecli project create`, `update` and `delete` are refused with:

  ```
  Projects are managed by an organization administrator.
  ```

- A write your level does not allow answers 403 or 404 with the server's message. Ask an owner or administrator
  of the organization to raise your level or add the project.
- No API tokens: a collaborator signs in with `cubecli login` (OAuth). `cubecli login --token` is not for
  collaborators.
- Support tickets: only the ones you opened yourself.

## Connecting an assistant (MCP)

An MCP connection of a collaborator is limited to projects and levels they have: the consent screen offers write
permissions only for projects where they are Editor or above, and the server rejects the rest.

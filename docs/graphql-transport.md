# GraphQL transport (`internal/api/gqlclient.go`)

`cdn logs` reads through the public GraphQL endpoint (`POST <api url>/graphql`). The transport is general: the commands
that move from REST to GraphQL use it as it is.

```go
client := cmdutil.GetClient(cmd)

data, err := client.Query(ctx, `query($z: ID!) { cdnLogsCatalog(dataset: REQUESTS, zoneUuid: $z) { version } }`,
	map[string]any{"z": zone})

var out struct{ CdnLogsCatalog struct{ Version string } }
err = client.QueryInto(ctx, query, vars, &out)
```

What every operation gets:

- The URL, bearer token (with the refresh of OAuth profiles on a 401) and profile of the other commands: `--profile`,
  `CUBE_PROFILE` and the active profile decide the client before the command runs.
- `User-Agent: CubeCLI/<version>` and `X-CubePath-Client: cubecli/<version>` (`api.ClientID()`), the version being the
  injected one or the module version of `go install`.
- A `context.Context`: Ctrl-C and deadlines cancel the HTTP request. (`Client.HTTPClient.Timeout` is still 30 s.)
- Errors from `errors[].extensions`, never from the message text. The first error of the answer becomes a `*api.GQLError`
  with `Code`, `Reason`, `Message` and the parameters of the reason:

  | Field | Reason | Meaning |
  |---|---|---|
  | `Position`, `Line`, `Column` | `syntax`, `filter` | where in `q` (characters from 0; line and column from 1) |
  | `Field`, `Suggestions` | `filter`, `visitor_permission` | the field and close names |
  | `MaxMinutes`, `SuggestedFilters` | `range` | the longest admitted window and cheaper filters |
  | `MaxRows` | `limit` | |
  | `RetryAfterMs` | `RATE_LIMITED` | wait this long |

  `GQLError.Extensions` has everything the server sent. `api.IsGQLError(err, code, reason)` tests a code and a reason.
- `GQLError.Error()` is the message plus the parameters, with control characters escaped (`output.SafeText`), because a
  message can echo what the caller sent. `GQLError.Unwrap()` gives an `*api.APIError`, so `main.go` prints it and
  `errors.As(err, &apiErr)` still works.
- An HTTP failure with no GraphQL body (a 502 from a proxy) is an `*api.APIError`, as with REST.

`Client.GraphQL` (no context, no headers, no extensions) is the older helper that `baremetal` and `object-storage
metrics` use; it is left as it is until they move to `Query`.

Printing text a third party wrote (paths, names, headers, error messages that echo input): use `output.SafeText(s, escapeBackslash)`
or, for a whole CSV/NDJSON document, `output.SafeExport(s)`.

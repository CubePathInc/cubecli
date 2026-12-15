# The public GraphQL schema this client is written against

`schema.graphql` is `schema/schema.graphql` of cubepath-graphql at commit `a6f981f` (the schema change is `174929e`,
`resolvedRule` of `CdnSecurityEvent` and `displayLabel` of `CdnSecurityTopRow`), copied as it is. Two checks use it:

- `go test ./...` validates every GraphQL document of the client against it, as the server validates a document before
  running it. The documents are found in the code: every Go string literal that starts with `query`, `mutation` or
  `subscription` (`Documents`). A literal that only starts a document a function finishes is checked by a test of its
  package (`bucketMetricsQuery` in `cmd/objectstorage`).
- `make release-check`, which the release workflow runs before GoReleaser, sends those documents to
  `https://api.cubepath.com/graphql` without a credential and fails when the API refuses one before running it. The API
  never answers 401: an anonymous caller is validated like any other and its fields then fail one by one with
  `UNAUTHENTICATED`, so nothing is read. An error about the document (parse, validation, variables, limits) comes
  without a `path`, one from a field with it. So a release that asks for a field the deployed server does not have yet
  stops there instead of failing for every user.

The copy is not the deployed schema: it is the one the client needs. Update it when a command starts using a field
of a newer cubepath-graphql, in the same change as the command:

```
git -C <cubepath-graphql> show <commit>:schema/schema.graphql > internal/gqlschema/schema.graphql
```

and name that commit above. Release the client only after that commit is deployed; `make release-check` tells whether
it is.

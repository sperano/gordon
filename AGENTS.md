# AGENTS.md

## Repository purpose

Gordon is a Go service, Hollingsworth's only dispatcher: one durable,
deterministic orchestrator for Kelos tasks. Read `README.md` for the package
contracts and `DEPLOYMENT.md` before changing runtime configuration,
permissions, database roles, or deployment behaviour.

## Development workflow

- Use the Go version declared in `go.mod`.
- Format changed Go files with `gofmt`.
- Keep tests beside their package in sibling `_test.go` files.
- Add regression coverage for every changed branch, error path, default, and
  externally visible message. Prefer exact assertions and deterministic fakes;
  do not use real network services, clocks, sleeps, or unordered output.
- Run the full non-database checks before committing:

  ```sh
  go build ./...
  go vet ./...
  go test ./...
  ```

- After changing `internal/graph/*.graphqls` or `gqlgen.yml`, run
  `go generate ./internal/graph` (gqlgen, pinned as a `tool` in `go.mod`)
  and commit what it rewrites; the resolvers' bodies stay in
  `schema.resolvers.go` and call the readers in `reads.go`.

- Changes under `web/` (the Svelte app and its theme) also require, in `web/`:

  ```sh
  npm ci
  npm run check   # svelte-check and the color lint
  npm test
  npm run build   # writes internal/web/dist, embedded by internal/web
  ```

  Colors live only in `web/src/app.css`, as `light-dark()` tokens; a new
  pair drawn on the page gets a row in `src/lib/tokens.test.ts`.

- Changes under `tui/` (the Rust terminal client) also require, in `tui/`:

  ```sh
  cargo fmt --check
  cargo clippy --all-targets -- -D warnings
  cargo test
  ```

  A changed GraphQL operation rewrites `tui/testdata/operations.graphql`
  (`UPDATE_OPERATIONS=1 cargo test`); commit it, and run `go test
  ./internal/webapi`, which validates it against the schema. A schema
  change that fails that test breaks the terminal client: fix the client
  in the same change.

- `.github/workflows/test.yml` runs `gofmt` and `scripts/test-postgres.sh`
  on every pull request and every push to `main`; its `test` job is meant
  to be the required check (a branch ruleset the owner applies). Its `tui`
  job runs the terminal client's checks.

- Most pull requests edit `README.md`, `DEPLOYMENT.md` and the grant lists,
  so keep them merge-friendly: README's package lists and DEPLOYMENT.md's
  "Database rights" hold one wrapped item per package, clause or table,
  so add an item on its own lines rather than lengthening a neighbour, and
  never re-fill a paragraph you did not otherwise change; the table lists
  in `internal/store/grants*.go` hold one name per line, sorted.

- Every Go change also requires `scripts/test-postgres.sh`, whatever package
  it touches: without a database `go test ./...` skips the store, worker and
  service tests, and a change to `internal/run`, `internal/route` or
  `internal/dispatch` (a run name, a decision, a prompt) breaks them just as
  well. It starts a disposable PostgreSQL instance and accepts additional
  `go test` arguments.

## Design constraints

- Preserve deterministic delivery keys, request keys, task names, branches,
  routing decisions, action keys, and rendered task specifications. Pod hooks
  and running Tasks depend on them.
- Route from fresh upstream state. Treat webhook payloads as notification data,
  not authoritative state.
- Put every external write through the durable action outbox. Give each action
  a stable idempotency key and implement recovery for ambiguous writes before
  retrying them.
- Keep lease-protected writes fenced by the lease token. A worker that loses a
  lease must not commit a decision or side effect.
- Keep routing and execution profiles in trusted configuration. Never derive
  credentials, ServiceAccounts, secret access, permission modes, or pod pieces
  from an untrusted webhook payload.
- Gordon executes every family; there is no shadow mode, ownership table or
  rollback path to legacy handling. The owner fixes forward: do not add a
  switch or keep code alive only for rollback, and do not hold back a change
  for rollback safety.
- Keep removed settings tolerated: the deployment may still set them
  (`config.RemovedWorkerVars`), so never make an unknown or removed variable
  fatal.
- Keep provider and project concurrency bounded. Deferrals caused by limits or
  held branches are not failed attempts.
- Do not log webhook bodies, prompts, credentials, tokens, secret contents, or
  database URLs. Keep metric labels fixed-cardinality.

## Database changes

- Add a new migration in `internal/store/migrations` (v1) or, for a
  table of the `/v2/` API, `internal/store/migrations_v2` (its own track and
  version table, applied after v1's), named `YYYYMMDDHHMM_<name>.sql` after
  the UTC minute you write it (`date -u +%Y%m%d%H%M`), never the next
  number: the numbered files (`0001`..`0010`, `0001`..`0048`) are a frozen
  sequence the loader refuses to extend. A migration merged after a
  later-keyed one is still applied (the version tables record migrations
  by name), so do not rename it when `main` moves; do re-read, after
  merging `main`, any function or trigger your migration redefines, in
  case a migration merged meanwhile redefines it too. Name a migration by
  its file name in docs and tests (`MigrateV2Before`), never by a number.
  Never rewrite an applied migration. Migrations must be additive and safe
  with old application pods during a rolling deployment.
- Update `internal/store/grants.go` whenever a migration adds a table or a
  column a runtime role needs. Grant only the exact operations and columns used
  by the receiver or worker.
- A migration that adds a table or a column changes
  `internal/store/testdata/grants.golden`: rewrite it with
  `scripts/test-postgres.sh -run TestGrantMatrixIsTheGolden ./internal/store -update`
  and check every line it changes is a grant you meant.
- Cover migrations, grants, retries, lease expiry, and idempotency with the
  PostgreSQL-backed suite.

## Compatibility fixtures

- `internal/podlog` is Lucarne's log reading folded in. Its contract
  (`lucarne.transcript/v1`) is what stored run streams and `web/src/run/`
  read: a change touches the schema, the Go types,
  `web/src/run/lib/contract.ts` and an example together, and stays
  backward compatible. An adapter's golden files
  (`go test ./internal/podlog/adapter/<runner>/ -update`) are copied to
  `web/src/run/dev/goldens/<runner>-<name>`; a test keeps them equal.

- Sanitized deliveries and exact routing outcomes belong in
  `internal/replay/testdata`.
- Dispatch changes must keep Gordon's rendered tasks equal to the golden
  Tasks in `internal/dispatch/testdata/tasks` unless the change is intended:
  update the golden in the same change.
- Notice text is a compatibility API (sillage parses the start notice's
  opener). Keep it byte-exact to the goldens in `internal/notice/testdata`.
  Notices are Markdown, and recognised only by Gordon's own record of them:
  the `notice` transcript entry it recorded, keyed by the action that
  posted it, never by a comment's text, marker or author.

## Scope boundaries

- The web app's build output (`internal/web/dist`) is never committed:
  only its `.gitkeep`, which keeps `go:embed` compiling without Node.
- This repository builds the Gordon image; deployment manifests live in
  Hollingsworth. Every merge to `main` is built and deployed there
  automatically, so the new image must start with the deployed configuration.
- Do not contact live GitHub, Kubernetes, or PostgreSQL services from
  tests. Use package fakes, `internal/kelos/kelostest`, replay fixtures, and the
  disposable PostgreSQL harness.
- Do not deploy as part of an ordinary Gordon code change.

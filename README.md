# gordon

<img src="assets/gordon-8-bit.png" alt="Gordon Cole, 8-bit" width="160" align="right">

Kelos tasks orchestrator: one Go application that verifies GitHub and
Vikunja webhooks, decides deterministically whether and how to run, and
submits ordinary Kelos Tasks. It is Hollingsworth's only dispatcher: it
replaced the webhook glue and its project × model × mode TaskSpawner
fan-out. Kelos stays the execution
engine; Sillage keeps usage history and Lucarne run inspection.

The service runs as one image in three modes: `gordon receiver` (signed
webhook intake that stores each verified delivery before answering),
`gordon worker` (fresh-state reads, routing, the action outbox and
periodic reconciliation) and `gordon migrate` (schema and role grants).
Every dispatched run gets its Kelos Task, built from the trusted dispatch
configuration, and the outbox submits it. The outbox also performs the
Vikunja lifecycle's writes (claims, start notices, drag-cancel, done
cleanup, subtask chains, failure notices) with a write token, and the
GitHub lifecycle's (👀, follow-up drafts, start, round-cap and failure
notices, skipped checks, superseded reviews, conflict runs, the pinned
auto-merge) as the GitHub App; runs a subscription limit stopped are
restarted once it resets; agent PR heads get their readiness verdict
(ready to merge, round limit, missing checks) from fresh state, with its
labels, ntfy and auto-merge.
[DEPLOYMENT.md](DEPLOYMENT.md) is the deployment contract.

## Contracts

| Package | Contract |
|---|---|
| `internal/event` | Typed Vikunja and GitHub events, and the model-free commands the `/v2/` API stores (source `command`, delivery and request key `command/task/<vikunja id>/<idempotency key>`). A *delivery key* names one transport delivery (GitHub's `X-GitHub-Delivery`; a Vikunja comment's id; a `task.updated`'s data digest, as the legacy `$.data` cache). A *request key* names the owner request behind it, so a reconciler resend is the same request and a new `/gordon` comment is a new one. |
| `internal/auth` | Per-source signature checks in the legacy formats (`X-Vikunja-Signature`, `X-Hub-Signature-256`, `X-Kelos-Signature-256`), body caps and the 401/403/404/413 answers. |
| `internal/run` | Run identities and deterministic Kelos Task names and branches. A name reads `<source>-<subject>-<action>-<detail>[-retry<n>]`, except review, whose reviewer code takes the action's place with no separate word (`<source>-<subject>-<reviewer>-<detail>`): a run tied to a Vikunja task leads with `vik-<task>`, one on a PR with no task with `notask-`; a task-led name that would pass the 63-character label limit keeps `vik-<task>` and carries the workspace's code (the first 8 hex digits of its SHA-256) in place of the workspace. Implementation `vik-<task>-<project>-impl-<short variant>`, ops `vik-<task>-<project>-ops-<short variant>`, aws-apply `vik-<task>-<project>-aws-apply-<short variant>`, ansible-apply `vik-<task>-<project>-ansible-apply-<short variant>`, discuss `vik-<task>-<project>-discuss-<short variant>` (the variant without its vendor prefix), Vikunja `/gordon` follow-up `vik-<task>-<project>-followup-cmt<id>`, post-merge step (mode `model-free`) `vik-<task>-<project>-step<n>-<merge8>`, its attempts after the first ending `-a<attempt>` instead of `-retry<n>`. On an agent PR (branch `kelos/vikunja-<task>`): follow-up `vik-<task>-<workspace>-followup-<pr>-<code><id>` (request kind `cmt`, `inl` or `rev`), review `vik-<task>-<workspace>-<reviewer>-<pr>-<sha8>` (`pr-challenger` shortened to `challenger`), conflict `vik-<task>-<workspace>-conflict-<pr>-<base8>-<head8>`. Otherwise: `notask-<workspace>-followup-<pr>-<code><id>`, `notask-<workspace>-<reviewer>-<pr>-<sha8>`, `notask-<route hash>-conflict-<pr>-<base8>-<head8>`. Parsers of Task names (drag-cancel, review-round cap, conflict start notice, limit-restart groups) also read the older names of runs started before the scheme, the older `pr-` prefix included. |
| `internal/profile` | Resolved execution profiles: variant (agent, model, image, credentials), effort, permission mode and a named capability profile (ServiceAccount, read-only Workspace, capabilities) from trusted configuration only. Discuss is always read-only; a label-mode run (ops, the cluster operator; aws-apply, the AWS apply operator; ansible-apply, the Ansible apply operator) gets its mode's configured profile and nothing else does, and only it gets its mode's capability (`cluster-write`, `aws-apply`, `ansible-apply`); it starts only on the owner's own event, blocked or not (its pod waits for the blockers). `Defaults()` mirrors `values-hollingsworth.yaml` and its execution profiles, except the `image-build-runner` profile that file still renders, which `Defaults()` omits: push image builds are fonderie's. |
| `internal/action` | Intended writes with durable keys, so an ambiguous write can be recovered before a retry. |
| `internal/route` | Decisions: `dispatch`, `act`, `ignore`, `reject`, `duplicate`, `stale`, `conflict` or `retry`, per family, from the delivery, the fresh upstream state and the ledger; owner requests, `/gordon` comments or, with `policy.implicit_requests`, any owner comment on an agent-assigned task or agent pull request; the Vikunja lifecycle families (new-task auto-assignment, blocker waits and claims, drag-cancel, done cleanup, subtask chains, the `queued` label's cleanup on a task with no run held, the notice on a card that entered Doing with no agent user, the notice on a start waiting for its blockers) and the requeues of related tasks; the task's status change (the row's `tasks.status`, Gordon's own: a started run makes it running, a blocker wait queued, a drag-cancel backlog, a chain or a post-merge step running or waiting on you, an agent PR opened review, merged done or, with post-merge steps, waiting on you, closed unmerged waiting on you, a follow-up running, a close command won't do, a task marked done done or, with the Won't Do label, won't do) and the card each configured task's `task.updated` shows of it, outside the families and their outcomes; the review-round caps, PR start notices and superseded reviews; the conflict runs; the PR readiness verdict and its writes; the push-trigger rules (a push to a rule's branch touching its paths, and the catch-up once the rule's task is done and the branch moved past its commit) and the Vikunja task each creates; the Renovate major tasks (one per major update a Renovate pull request of an opted-in repository proposes); the model-free commands (`task-command`: start, cancel, close as won't do, re-review, merge when green, set relation, run steps), from the `/v2/` API or an owner's one-word `/gordon <command>` comment, each the writes of the existing action whose family then acts (a start's move into Doing, a cancel's drag to the backlog, a re-review's synthetic synchronize, a run-steps' first or failed post-merge step); the post-merge steps (`post-merge-steps`: the steps an agent declared bound to its pull request's merge commit, then waiting for the owner's go, one model-free runner Task per step, in order, each after its ArgoCD Application synced the merge when it names one, stopping at the first failure, and the task finished once every step succeeded). |
| `internal/dispatch` | The Task a run submits: the resolved profile (agent, model, effort, ServiceAccount, Workspace) plus per-family, per-Workspace, per-profile and per-variant templates (prompt, labels, annotations, agent configs, pod pieces) that mirror the legacy spawner `taskTemplate`s; repeated volumes and mounts collapse when equal and refuse the Task when not; a `gordonOmitIfEmpty` env entry (top-level or in an init container) is dropped when its value renders empty and it has no `valueFrom`; a Task referencing a Secret its profile does not grant is refused when built, as Kelos admission would refuse it. A new model or effort is one more entry, never one more TaskSpawner. A model-free post-merge step run has no variant (no variant piece or label) and no `mcp_token`; its step's fields come from the task's bound steps. |
| `internal/kelos` | The `kelos.dev/v1alpha2` Task resource, a create/get/list client for one namespace (in-cluster ServiceAccount token, re-read per request); `kelostest` is a fake API for tests, with `Diff` of two Tasks. |
| `internal/replay` | Sanitized deliveries in `testdata/` with their fresh state, ledger and exact expected decisions. |
| `internal/pushtask` | The title and description of a push-trigger rule's task, and its mark `gordon:push-task=<rule>@<sha>` (plain text, counted only on a task Gordon's own Vikunja user created): what the dedupe and the catch-up find the rule's tasks by. |
| `internal/renovate` | A Renovate pull request's major updates read from its body's update table, keyed `<package>@<target major>`, and the task each gets: its title, its description (the pull request's link and its release notes rendered from Markdown) and its mark `gordon:renovate-major=<repository>:<key>` (counted only on a task Gordon's own Vikunja user created). |
| `internal/notice` | Gordon's Vikunja notices: the legacy `<!-- kelos:<kind> -->` markers, Gordon's action marker, and the exact texts in `testdata/` (vigie and sillage parse them). A marker counts only on a comment by Gordon's own Vikunja user. |

## Service

| Package | Role |
|---|---|
| `internal/apiv2` | The `/v2/` API tree, served by the receiver beside the frozen v1 webhook routes and sharing their store: `GET /v2/health` (JSON: status, build, each migration track's applied and required version) and, behind a bearer token, `GET`/`PUT /v2/projects/{name}/settings` `GET /v2/tasks/{id}/transcript` (a task's transcript, paged), `GET /v2/tasks/{id}` (a task's status row) and `POST /v2/tasks/{id}/commands` (a model-free command, stored in the inbox under its idempotency key for the worker to decide). |
| `internal/intake` | The receiver: method, declared length against the source cap, bounded slots per client address, body read under the request deadline, signature, delivery keys, then the stored row; 2xx only once stored. |
| `internal/store` | Postgres: the inbox, decisions, handled requests, runs, the action outbox and the typed task rows (`tasks`: status, mode, agent, effort, flags; `task_relations`: parent, blocked by, related; a decision's status change written in its transaction, a task the sync has not seen created from its seed, and the row's status projected as a `project-status` action when it changed or the card shows another), project settings (`project_settings`: the defaults a new task inherits), the transcript (`transcript_entries`: each task's messages, recorded with a delivery's decision, and its run and subtask events, recorded by triggers on `runs`, `tasks` and `task_relations`; `task_pull_requests`: an agent PR's task), the post-merge steps (`post_merge_steps`: declared for a task's next merge, then bound to its merge commit; each step's result is its latest run's); migrations under an advisory lock, on two tracks in one schema (v1 in `migrations/`, the `/v2/` API's tables in `migrations_v2/`, each with its own version table); leases fenced by a token, so a worker that lost its lease writes nothing; role grants. |
| `internal/worker` | Inbox processor (fresh state, route, build the Tasks, one fenced transaction with the transcript entries), outbox (recover an ambiguous write before retrying it, defer one the provider cannot take yet), limits, backoff, graceful loops and the reconciler (its passes include the steps wait: the requeue, once per interval, of each task whose next post-merge step waits for an ArgoCD sync). |
| `internal/submit` | The Kelos submit executor (a Task of the run's name found first: this generation's is the lost create, another submitter's takes the run; per-variant limits and held branches keep submissions queued and tell the lifecycle why, a model-free run counting against no variant; a run cancelled meanwhile is never created), the run cancellation (drag-cancel), the review supersede, the run observer (state and `task_exists` from Kelos, its finish hooks: the run completion record, the failure notices, a post-merge step's log on its task's transcript with its task's requeue, and the task's status: a task's own run that ended leaves its queued or running task waiting on you, a limit stop queues it). |
| `internal/upstream` | GET-only Vikunja (task with relations and label creators, comments, reactions, task listings, labels, attachments and their bytes) and GitHub (pull requests, their files, reviews and comments, listings) readers, bounded per provider. |
| `internal/githubapp` | The GitHub App's installation tokens (RS256 JWT), one per repository and kind of write or reads, cached until near expiry; a refused or rate-limited mint is held for a minute. |
| `internal/ghlife` | The GitHub writer and its outbox executors (reactions, the draft label and conversion, label removal, skipped checks, PR notices found again by their marker), as the App; the GitHub reconciliation (missed owner requests, review-bot findings and merge-closes), the conflict reconciliation (confirmed merge conflicts of agent PRs, periodically and soon after a push to a Workspace's ref), the readiness backstop and reads (check runs, commit dates, review threads) and the merge pinned to the head. |
| `internal/restart` | The limit restarts: Gordon's runs a subscription limit stopped, restarted as `<name>-retry<n>` once the limit reset, at most a configured number of times. |
| `internal/lifecycle` | The Vikunja writer and its outbox executors (labels, buckets in every manual view, assignments, label sync, reactions, notices found again by their marker, ntfy sends bookkept in task reactions, push-trigger tasks created once per rule while one is undone, Renovate major tasks created once per package and target major, relations a set-relation command adds or removes, a merge-when-green's label as its trusted creator made it, the `gordon:<status>` label a projection puts on in place of any other status label, under a lock per task, created when Gordon's user sees none, and skipped once the task row's status moved on), the failure hook of the run observer, the held-run hooks (the `queued` label and notice of a deferred submission and the ⏳ on a deferred follow-up's request, the label's release once a submission dead-lettered), and the Vikunja reconciliation (missed task changes and owner requests). |
| `internal/mcp` | The agent MCP server, served by the worker on its own listener: Streamable HTTP JSON-RPC, a task token (an HMAC of the task id, rendered into each run's Task as `mcp_token`) scoping reads to the token's task and the tasks directly related to it, read-only tools over the task row and Vikunja description, the transcript, relations, subtasks, attachments and post-merge steps, and one write: the token's task's post-merge steps, checked against the allowlist. |
| `internal/argocd` | ArgoCD Application reads through the Kubernetes API: whether an Application synced a commit of a repository (its revision on that repository, compared with GitHub). |
| `internal/transcript` | What a decided delivery adds to its task's transcript: the task's creation, a Vikunja comment, an agent PR's comment, review (with the review bot's verdict) or opening and closing, a `/v2/` command, each with its source, kind and author; only for configured projects and repositories. |
| `internal/settings` | Project settings from trusted configuration: each project's seed (default agent and its effort, mode `do`, common and stack reviewers, the agent's variant limit as slots) and the checks an edit through `/v2/` must pass. |
| `internal/tasksync` | The task sync, on the Vikunja reconciliation's interval: derives each open task's typed row (mode, agent, flags, relations) from its Vikunja labels and assignees, never its status (a new row starts in the backlog, an existing one keeps Gordon's), reads the open rows the listing lacks one by one (done, deleted or moved; a bounded window that rotates each pass), and closes the open rows of tasks done in Vikunja as done and of deleted or moved-out tasks as won't do. One replica runs a pass at a time (an advisory lock held from the reads to the writes). |
| `internal/metrics`, `internal/logging` | Prometheus metrics with fixed label sets; JSON logs with redaction. |
| `internal/config`, `internal/app`, `cmd/gordon` | Environment configuration, the three modes, health, readiness and metrics. |

## Checks

```sh
go build ./... && go vet ./... && go test ./...
```

The store, worker and service tests need Postgres: they skip without
`GORDON_TEST_DATABASE_URL` (an admin URL that may create databases and
roles). `scripts/test-postgres.sh` starts a throwaway server from
`initdb`/`pg_ctl` on `PATH` (or `PG_BIN`), UTF-8 like the shared Postgres,
and runs the checks against it. `internal/dispatch/testdata` holds a
dispatch configuration and, in `tasks/`, the golden Task of each
permission mode: the tests require Gordon's Task to equal it.

## Mascot

`assets/gordon-8-bit.png` is Hollingsworth's existing Gordon Cole mascot,
copied unchanged from `sperano/hollingsworth`
`assets/avatars/gordon-8-bit.png` at commit `4a50f33` (sha256
`033d2e67…4cb093`, pinned by `assets` tests). It is the `gordon` service
identity's avatar there; Hollingsworth's `assets/avatars/README.md` records
it as generated with the built-in imagegen tool from the approved concept
sheet, and declares no separate licence for it.

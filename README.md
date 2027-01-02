# gordon

<img src="assets/gordon-8-bit.png" alt="Gordon Cole, 8-bit" width="160" align="right">

Kelos tasks orchestrator: one Go application that verifies GitHub
webhooks, holds every task itself, decides deterministically whether and
how to run, and submits ordinary Kelos Tasks. It no longer reads or
writes Vikunja, whose tasks it once imported (their ids, HTML and
comments stay as imported data). It is Hollingsworth's only dispatcher.
Kelos stays the execution
engine; Gordon itself keeps usage history (the cost pages) and run
inspection (`internal/podlog`, the run pages).

The service runs as one image in four modes: `gordon receiver` (signed
webhook intake that stores each verified delivery before answering),
`gordon worker` (fresh-state reads, routing, the action outbox and
periodic reconciliation), `gordon web` (the web app, embedded in the
binary, and its API: the reads and the model-free commands) and `gordon migrate` (schema and role grants).
Every dispatched run gets its Kelos Task, built from the trusted dispatch
configuration, and the outbox submits it. The outbox also performs the
task lifecycle's writes on Gordon's own task rows (start notices, done
cleanup, subtask chains, failure notices, labels, relations), and the
GitHub lifecycle's (👀, follow-up drafts, round-cap and failure
notices, skipped checks, superseded reviews, conflict runs, the pinned
auto-merge) as the GitHub App; runs a subscription limit stopped are
restarted once it resets; agent PR heads get their readiness verdict
(ready to merge, round limit, missing checks) from fresh state, with its
labels, ntfy and auto-merge.
[DEPLOYMENT.md](DEPLOYMENT.md) is the deployment contract.

## Contracts

- `internal/event`: Typed task updates (source `task`, Gordon's own
  requeues and reconciliations of a task), GitHub events, and the model-free
  commands the `/v2/` API, the web app and the agent MCP server's write
  tools store (source `command`, delivery and request key
  `command/task/<task id>/<idempotency key>`; the web app's `create-task`,
  on a project, `command/project/<project>/<idempotency key>`; a
  cancel-build, `command/global/<idempotency key>`; and the
  cluster triage's through the MCP server's `file_triage_task`,
  `command/project/<project>/mcp-file_triage_task-<request id>`, and a
  task agent's standalone task through its `create_task`,
  `command/project/<project>/mcp-create_task-<task id>-<request id>`,
  the task id the filing task's).
  Every channel checks its keys with `ValidCommandKey`
  (`CommandKeyPattern`), and the `/v2/` API admits a command with
  `AdmitClientCommand`, which refuses another channel's commands and key
  prefixes before `Validate`. A
  *delivery key* names one transport delivery (GitHub's `X-GitHub-Delivery`;
  a task update's data digest). A *request key* names the owner request behind it, so a
  resend of the same comment is the same request and a new `/gordon` comment
  is a new one.
- `internal/auth`: Per-source signature checks
  (`X-Hub-Signature-256`, `X-Kelos-Signature-256`) and Alertmanager's
  bearer token, body caps and the
  401/403/404/413 answers; a former Vikunja webhook is an unknown source's (404).
  `BearerToken` reads the token of exactly one `Authorization: Bearer`
  header (the scheme in any case) for the API token listener, the MCP
  server and the message and session handlers; the Alertmanager intake
  still checks its exact `Bearer ` prefix through its source table.
- `internal/run`: Run identities and deterministic Kelos Task names and
  branches. A name reads `<source>-<subject>-<action>-<detail>[-retry<n>]`,
  except review, whose reviewer code takes the action's place with no
  separate word (`<source>-<subject>-<reviewer>-<detail>`): a run tied to a
  task leads with `grdn-<Gordon id>` (`grdn-<task>` below), one on a PR
  with no task with `notask-`, and a limit restart of a task run stored
  without a Gordon id with `notask-<former key>` (it keeps its
  `kelos/vikunja-<former key>` branch); a task-led name that would pass the 63-character label limit
  keeps its lead and carries the workspace's code (the first 8 hex digits of
  its SHA-256) in place of the workspace. Implementation
  `grdn-<task>-<project>-impl-<short variant>`, ops
  `grdn-<task>-<project>-ops-<short variant>`, aws-apply
  `grdn-<task>-<project>-aws-apply-<short variant>`, ansible-apply
  `grdn-<task>-<project>-ansible-apply-<short variant>` (the variant
  without its vendor prefix), imported-comment `/gordon` follow-up
  `grdn-<task>-<project>-followup-cmt<id>`, alert triage
  `grdn-<task>-<project>-triage-b<batch>`, post-merge step (mode
  `model-free`) `grdn-<task>-<project>-step<n>-<merge8>`, its attempts after
  the first ending `-a<attempt>` instead of `-retry<n>`. A task's runs push
  its agent branch, `kelos/task-<Gordon id>`: the Gordon id alone names a
  run and a branch. On an agent PR (a
  `kelos/task-<id>` head, its id the lead):
  follow-up `grdn-<task>-<workspace>-followup-<pr>-<code><id>` (request kind
  `cmt`, `inl` or `rev`),
  CI fix `grdn-<task>-<workspace>-followup-<pr>-ci<sha8>`,
  thread fix `grdn-<task>-<workspace>-followup-<pr>-thr<sha8>`, review
  `grdn-<task>-<workspace>-<reviewer>-<pr>-<sha8>` (`pr-challenger`
  shortened to `challenger`), conflict
  `grdn-<task>-<workspace>-conflict-<pr>-<base8>-<head8>`. Otherwise:
  `notask-<workspace>-followup-<pr>-<code><id>`,
  `notask-<workspace>-<reviewer>-<pr>-<sha8>`, `notask-<route
  hash>-conflict-<pr>-<base8>-<head8>` (a `kelos/vikunja-<id>` head names
  no task). Parsers of Task names and branches (review-round cap,
  conflict start notice, limit-restart groups, `task_pull_requests`
  linking) read the `grdn-` lead and `kelos/task-` branches only, plus the
  `notask-` and older `pr-` names; a run named `task-<Gordon id>` or
  `vik-<task id>` before is no longer found by its task. A follow-up
  of a message sent through Gordon (a `do` command) is named
  `…-followup-msg<id>` after the message, where a comment's is
  `…-followup-cmt<id>`.
- `internal/profile`: Resolved execution profiles: variant (agent, model,
  image, credentials), effort, permission mode and a named capability
  profile (ServiceAccount, read-only Workspace, capabilities) from trusted
  configuration only. Alert triage is always read-only; an ops task's run
  (`OpsMode`, one per ops target: `cluster`, the cluster operator, mode
  ops; `aws`, the AWS apply operator, mode aws-apply; `ansible`, the
  Ansible apply operator, mode ansible-apply) gets its target's
  configured profile and nothing else does, and only it gets its target's
  capability (`cluster-write`, `aws-apply`, `ansible-apply`), in the
  projects its target covers.
  Every mode decodes its routing file onto an empty configuration and
  refuses one that lacks a key Gordon cannot run without, or names a
  runner, variant or profile it does not define (`ValidateRequired`):
  nothing the file omits is filled in, and a key whose absence means
  "off" (ops profiles, sessions, push and major tasks, a project's
  auto-assign agent) stays off.
  A runner may list named subscription accounts, each its credential
  Secret, and a default account (`accounts`, `default_account`;
  `accounts.go`): a task chooses one by name, and a runner without
  accounts keeps its one `credential_secret`.
  Gordon classifies only the capabilities it enforces semantics for
  (`capabilities.go`); the routing file's `capabilities` map says which
  of the installation's others write, and a name neither knows is
  refused.
- `internal/profile/profiletest`: The routing configuration tests start
  from (`Defaults()`, `routing.json`): a snapshot of
  `values-hollingsworth.yaml` and its execution profiles from 2026-11-20,
  without the `image-build-runner` profile. Only tests import it; the
  `gordon` binary never links it.
- `internal/action`: Intended writes with durable keys, so an ambiguous
  write can be recovered before a retry.
- `internal/route`: Decisions: `dispatch`, `act`, `ignore`, `reject`,
  `duplicate`, `stale`, `conflict` or `retry`, per family, from the
  delivery, the fresh state and the ledger (a task read from its row, a
  pull request from GitHub); owner requests (a message sent through Gordon,
  a `/gordon` pull request comment or, with `policy.implicit_requests`, any
  owner comment on an agent pull request); Vikunja's former webhooks are an
  unknown source; an agent pull request is one
  linked to a task by
  its `kelos/task-<Gordon id>` branch); a
  run on a pull request takes its variant, cores and memory limit from that
  linked task (its row's agent, else the project's default agent) and never
  from the pull request's labels; the task lifecycle families, decided on
  Gordon's own task update (source `task`) of a task it changed (the start a
  queued task still waits to make and its start notice,
  the blocker-done notice of a task waiting on you or in the backlog
  whose last blocker a requeue reports done (it starts nothing), the
  done cleanup that closes a task marked done (its live runs cancelled), each decided from the
  task row's status and never from a label of Gordon's state, which it
  neither reads nor writes (`in progress`, `action-needed`, `queued`),
  subtask chains (stepping while the parent's row is under way, each subtask
  started by a start command the chain queues, whose own decision posts the
  chain-started notice as it makes the subtask running; no card moved; a
  complete chain, or a task its agent split whose subtasks are all
  finished, gets the closed chain-done notice and is marked done))
  and the requeues of related tasks; the
  task's status change (the row's `tasks.status`, Gordon's own: a started
  run makes it running, a start waiting for its blockers queued, a
  start command running or, waiting for its blockers, queued, a cancel
  command backlog
  (unchanged when it stopped only the pull-request runs its task leads),
  a chain running, queued or waiting on you, a post-merge step running or waiting on you, an agent PR opened
  review, merged done or, with post-merge steps, waiting on you, closed
  unmerged waiting on you, its readiness verdict ready to merge or back in
  review, a follow-up running (from review or ready to merge too: the run's
  end puts the task back in review while its pull request is open; a do on
  a task done or won't do is refused and leaves it closed), a
  close command won't do, a task marked done done or, with the Won't Do
  label, won't do), outside the families and their outcomes; the review-round caps and
  superseded reviews (no start notice on a pull request); the conflict runs;
  the PR readiness verdict and its writes; the push-trigger rules (a push to
  a rule's branch touching its paths, and the catch-up once the rule's task
  is done and the branch moved past its commit) and the task each creates
  (in Gordon alone); the image build intake (`image-build-push`: a
  branch-head build of each catalogued image a push to its branch builds,
  file patterns over the push's net change; `image-build-manual`: a signed
  request's manual build, or a reject listing its body's problems); the
  Renovate major tasks (one per major update a
  Renovate pull request of an opted-in repository proposes); the model-free
  commands (`task-command`: start, cancel, restart (the latest model run,
  `route.RestartFamilies`, which failed, submitted again; the web app,
  the `/v2/` API and the ask tool `restart_task` alone, no one-word
  comment), close as
  won't do, re-review,
  merge when green, set relation (refused with `relation-cycle` when a
  parent or a blocker would close a cycle, from the fresh task and Gordon's
  stored relations: `Store.RelationReaches`), run steps, retract queued
  messages, ask, fan-out, do (a follow-up on a started task, refused
  `task-not-started` on a task not started, `command_do.go`), note (the owner's text recorded in the transcript,
  which starts nothing and agents read), set the task's fix-suggestions flag, set the task's
  agent, set the task's cores and memory choices,
  set the task's subscription account (`set-account`, an account its agent's runner lists;
  the web app, the `/v2/` API and the ask tool `set_account` alone, no one-word comment),
  set the task's mode (do,
  or ops with a target: the web app's alone, `set-mode`), move the task to
  another configured project), from the `/v2/` API, the web app's mutations or an
  owner's one-word `/gordon <command>` comment, the web app's create task
  (`create-task`, a command on a project whose `create-task` action creates
  the task in Gordon alone, found again by its create key, with its typed
  fields resolved against the project's settings read at the decision:
  `Router.NewTask`, which the web API's checks and previews call too), and
  the agent commands only Gordon's MCP server's write tools send (comment,
  create subtasks, wait for subtasks, set flag; set relation and move too, a
  move only on the agent's own task, a subtask it created, or the cluster
  triage's own filings;
  edit, `command_edit.go`, a patch of the task's title, description,
  mode, agent, effort or priority, its mode, agent and effort refused
  while a run of the task is live or its pull request open),
  the owner's commands an ask Session sends for the owner
  (`AskOwnerCommands`: start, cancel, restart, close, complete, delete,
  re-review,
  merge when green and its cancel, run-steps, retract, note,
  set-fix-suggestions, set-agent, set-resources,
  set-account,
  approve-subtasks,
  reject-subtasks, do; only on an ask's row,
  `X-Gordon-Ask-Command`, decided as the owner's and recorded in the
  transcript as the ask's agent's, ref `ask-for-owner`, a do's
  `ask-for-owner/message/<id>`),
  the owner's go or no-go on an agent's proposed
  subtasks (approve-subtasks, reject-subtasks: web, `/v2/` and `/gordon`
  and an ask for the owner, never a run's agent) and Gordon's own wake of a task whose awaited
  subtasks are settled (`wake`, the only path that starts that task's next
  run, family `task-wake`; the agent subtasks' scheduling family
  `task-subtasks` starts children only, though a start makes the
  parent `running`): a start dispatches its run and a
  cancel stops the live runs directly, from the task row,
  with the live follow-up, review and conflict runs on the pull request
  the task leads, in review too, where it leaves the task's agent run be
  (their Tasks carry a role, so the run cancellation deletes them by name);
  (a chain parent's
  start makes its row running and requeues it), the others are the writes of
  the existing action whose family then acts (a re-review's synthetic
  synchronize, a run-steps' first or failed post-merge step; an agent
  comment's notice, a create-subtask's own action, a set-flag's label, a
  set-fix-suggestions' own `set-fix-suggestions` action, which
  `internal/taskflag` writes to the task's row, a set-agent's own
  `set-agent` action, which `internal/lifecycle` writes to the task's row, a
  set-mode's own `set-mode` action, which `internal/taskflag` writes to the
  task's row's mode and ops target, an
  edit's set-agent, set-mode and own `edit-task` action, which
  `internal/taskflag` writes to the task's row's title, description,
  effort and priority, each field unless a later edit sets it too, a
  set-resources' own `set-resources` action, which `internal/taskflag`
  writes to the task's row's cores and memory choices (each a name the
  worker's dispatch file lists, checked by the router),
  a set-account's own `set-account` action, which `internal/taskflag`
  writes to the task's row's account choice,
  an approve-plan's own `apply-plan` action, which `internal/taskflag`
  writes to the task's row (the approved revision's title, brief and
  resolved choices, then Gordon's own start of a one-task plan), its
  children a children plan's create-tasks of approved subtasks,
  a move's own
  `move-task` action, which it writes to the task's row once no run
  of the task is live), and an ask is the `ask-session`
  action that posts the owner's message to the project's warm Kelos Session
  (`internal/asklane`; the Session of its chat agent, a plan-now's and an
  ask-first's of its planning agent, `profile.Project.AskSessionFor`), a fan-out one such action per ask Session of the
  project (`fan_out_sessions`); the sibling pull request overlap (a pair
  notice on the parent, and merge when green held behind an earlier
  overlapping sibling unless a `trial-merge` of their heads is clean, and
  an `update-branch` once an overlapping sibling merged, whose push, when
  it brings in only the base, carries the reviewed head's passed review
  checks instead of starting reviewers;
  a `sibling-resolve` when the trial conflicts and the earlier sibling is
  ready to merge: a `pr-conflict` run that resolves the conflict on a
  `gordon-resolve-` side branch, then a `sibling-replay` of it once the
  sibling merged with that head, or a `sibling-discard` once a head moved);
  the post-merge steps (`post-merge-steps`: the steps
  an agent declared bound to its pull request's merge commit, then waiting
  for the owner's go, one model-free runner Task per step, in order, each
  after its ArgoCD Application synced the merge when it names one, stopping
  at the first failure, and the task finished once every step succeeded). A
  `do` command (`command_do.go`) is the owner's message owned by Gordon:
  decided as a `/gordon` comment on the task is, its inbox row's id naming
  the run; a `retract` takes back a message's queued follow-up.
  The plan commands (`command_plan.go`, `plan_choices.go`, `plan.go`)
  approve one exact revision of a task's plan, its inherited choices
  resolved at approval and a choice no longer configured refused, or
  keep it for later (DEPLOYMENT.md "Plan revisions").
  The commit's admission of a decision (`admit.go`) is pure: `store`
  reads the ledger under the project's scheduler lock (busy subtasks,
  free slots, unapproved proposals) and route applies it to the starts,
  the runs and the parent's status, as it does to a request another
  delivery handled.
- `internal/dispatch`: The Task a run submits: the resolved profile (agent,
  model, effort, ServiceAccount, Workspace) plus per-family, per-Workspace,
  per-profile and per-variant templates (prompt, labels, annotations, agent
  configs, pod pieces);
  a plan run's planning instructions and planning token (`plan.go`);
  repeated volumes and mounts collapse when equal and refuse the Task when
  not; a run's CPU request and memory limit come from its task row's cores
  and memory choices (`route.State.TaskResources`, or the linked task's
  `route.PRTask.Resources` for a run on a pull request), else, for a run
  of a task, from its project's or the global settings' cores and memory
  defaults read with them (`DefaultCores`, `DefaultMemory`, then
  `GlobalDefaultCores`, `GlobalDefaultMemory`; one the file no longer
  lists is skipped for the next), else from `default_cores` and
  `default_memory` (labels select neither), and a row naming a choice
  the file no longer lists refuses the Task;
  a run's credential Secret is its task row's account's (the same task as
  the choices'), else its runner's default account's, else the runner's
  `credential_secret` (`account.go`), recorded in the run's profile and
  labelled `gordon.spe.quebec/account`; a runner without accounts ignores
  the row's account and takes its `credential_secret`, and a runner that
  lists accounts refuses the Task of a row naming one it no longer lists;
  a `gordonOmitIfEmpty` env entry
  (top-level or in an init container) is dropped when its value renders
  empty and it has no `valueFrom`; a Task referencing a Secret its profile
  does not grant is refused when built, as Kelos admission would refuse it.
  A new model or effort is one more entry. A
  model-free post-merge step run has no variant (no variant piece or label)
  and no `mcp_token` or `session_id`; its step's fields come from the task's
  bound steps. A task run's prompt can quote the end of its task's
  transcript (`.transcript`), without the delivery being decided, which the
  prompt quotes on its own.
- `internal/kelos`: The `kelos.dev/v1alpha2` Task resource, a
  create/get/list client for one namespace (in-cluster ServiceAccount token,
  re-read per request), the Session reads and idle-resume annotation
  patches, and a pod exec stream over the API server's websocket;
  `kelostest` is a fake API for tests, with `Diff` of two Tasks.
  Also the global Session's create (and its server-side dry run) and
  delete (UID precondition), its
  workspace claim's read and a command run to its end (`Run`);
  `kelostest` serves the Sessions (optionally left terminating) and
  claims, not `Run`.
  Also a ConfigMap's data read (the on-demand ask Sessions' templates).
- `internal/replay`: Sanitized deliveries in `testdata/` with their fresh
  state, ledger and exact expected decisions.
- `internal/pushtask`: The title and description of a push-trigger rule's
  task, and its mark `gordon:push-task=<rule>@<sha>` (plain text, counted
  only on a task Gordon's own service user created): what the dedupe and the
  catch-up find the rule's tasks by.
- `internal/renovate`: A Renovate pull request's major updates read from its
  body's update table, keyed `<package>@<target major>`, and the task each
  gets: its title, its description (the pull request's link and its release
  notes rendered from Markdown) and its mark
  `gordon:renovate-major=<repository>:<key>` (counted only on a task
  Gordon's own service user created).
- `internal/alert`: Alertmanager's webhook notification sanitized (each
  alert's status, alertname, severity, fingerprint and times, and an
  allowlist of labels checked as Kubernetes names or host:port; no
  annotation or free text), its canonical stored form, and each alert's
  cause key `alert/<alertname>/<namespace>/<workload, instance, job or node>`.
- `internal/alerttriage`: The alert pass (DEPLOYMENT.md "Alert triage"):
  from the causes' pending events and their open `cluster-triage` tasks,
  a model-free comment for a repeat or a resolve, the new causes queued
  and, after the debounce, batched into one Gordon task and its read-only
  `alert-triage` run, at most a daily number of runs, the rest kept
  queued with one notice.
  Each open batch is then related to the triage tasks its run filed
  or found open for its causes, summed up once its run ended, and
  closed once every related task is (at once when its run filed
  nothing); a failed run's batch stays open, and one whose task carries
  the no-agent label settles but is not closed while it carries it.
- `internal/quickadd`: The quick-add line's grammar, the only place a task's
  tokens are read: `+project`, `@agent`, `*mode` or `*flag`, `!effort`,
  `cores:<choice>`, `mem:<choice>` and `#` relations at the start of a word,
  checked against a catalogue of the configured projects, agents and
  dispatch resource choices; each token a chip with its span in the line
  (UTF-16 code units) and, when it names nothing, its error; `\` before a
  sigil and a quoted span are text. It reads no database and writes nothing:
  `internal/graph` serves it as `parseQuickAdd`.
- Agent subtasks: An agent's subtasks of its own task (DEPLOYMENT.md "Agent
  subtasks"): every one a `do` proposed until the
  owner's go; depth one, 8 per call; a wake request recorded in
  `subtask_wakes`, fired exactly once (each settling write tries it under
  the wake row's lock, a request is checked as recorded, the worker's
  backstop pass catches the rest) into Gordon's `wake` command.
- `internal/notice`: Gordon's task-thread and GitHub notices, in Markdown:
  their exact texts in `testdata/` (sillage parses the start notice's
  opener), which carry no marker, and their readers, which recognise a
  notice only by Gordon's record of it: the `notice` entry it recorded on
  the task's thread, keyed by its action (`Recorded`, `RecordedDetail`),
  never by a comment's text, marker or author.

## Service

- `internal/apiv2`: The `/v2/` API tree, served by the receiver on its own
  listener (only the Authentik gateway reaches it), sharing the v1 store:
  `GET /v2/health` (JSON: status, build, each migration track's applied and
  required version; no identity) and, for the owner alone
  (`X-authentik-username`, passed to handlers in the request context),
  `GET`/`PUT /v2/projects/{name}/settings` (an edit records its caller),
  `GET`/`PUT /v2/settings` (the global settings: auto merge),
  `GET /v2/tasks/{id}/transcript` (a task's transcript, paged), `GET
  /v2/tasks/{id}` (a task's status row),
  `GET /v2/tasks/{id}/plan` (a task's plan revisions and approval),
  `POST /v2/tasks/{id}/commands`
  (a model-free command, stored in the inbox under its idempotency key for
  the worker to decide).
- `internal/intake`: The receiver: method, declared length against the
  source cap, bounded slots per client (an IPv4 address or an IPv6 /64)
  and an in-flight byte budget for the declared lengths (one client: a
  quarter of it, or the largest body cap when that is more), body read under
  the request deadline into a buffer that grows as bytes arrive,
  signature, delivery keys, then the stored row; 2xx only once stored.
- `internal/store`: Postgres: the inbox, decisions, handled requests, runs,
  the action outbox and the typed task rows (`tasks`: status, mode, agent,
  effort, flags, the Gordon id `id` every table naming a task holds
  (`202612210109_drop_tasks_task_key` dropped the former `task_key`), an
  imported task's creator `created_by`, and a
  Gordon-only task's `create_key`, its labels in `task_labels`, the cores
  and memory choices (`cores`, `memory`: a `core_choices` or `memory_choices`
  name, read for dispatch by `TaskResources` and `LinkedTask`),
  the account choice (`account`: a name the task's runner lists, read with
  them; a run's account is `runs.account`, generated from its profile), the owner's
  priority, `priority` (low, normal, high or urgent, normal by default and
  never cleared; Gordon's alone, which the web role sets and no sync writes), and the owner's snooze,
  `snoozed_until` and `snoozed_for_blockers`, which with the priority and
  the description are the only columns the web role may `UPDATE`, ended by
  triggers on new activity and on the last open blocker settling or its
  blocked-by relation being removed; `task_relations`: parent, blocked by,
  related; a decision's status change written in its transaction, a task
  without a row left unchanged), the
  synthetic deliveries a decision asks for (requeues, re-reviews, and
  Gordon's own start commands, keyed `gordon-<digest of the deciding
  delivery>`), a task's plan (`plan_revisions`, immutable, and its head
  `task_plans`: the latest revision, the approval recorded in the
  approve-plan's decision, the keep recorded in the keep-plan's
  decision (`plan_keep.go`) and the original idea its `apply-plan` keeps;
  `plans.go`, `plans_read.go`),
  a task's planning activity (`task_planning`: its latest Plan
  request and where it stands, written in the deciding command's
  transaction, by the ask lane and by the request's dead-letter;
  `planning.go`),
  a planning request's hand-off to a plan run and its run's end
  (`planrun.go`),
  project settings (`project_settings`: the defaults a new task
  inherits), the global settings (`global_settings`: the auto-merge
  and the cores and memory defaults of a project that sets none, and the
  subscription accounts' settings, `AccountSettings`), the
  cores and memory defaults a task's run takes (`ResourceDefaults`, read
  with the task row's choices by `TaskResources` and `LinkedTask`),
  the default agents at each level (`AgentDefaults`: the implementation,
  chat and planning agents of a project and the global ones), the API tokens (`api_tokens`: digests only, the web role's
  alone; a lookup that records the last use at most once per interval), the
  files attached in the web app (`uploads`, `upload_chunks`: stored by the
  web role, then copied into `task_attachments` without an imported
  attachment, by the worker for a task it creates and by the web role for an
  existing one; never attached anywhere else), the attachments an agent's
  new task copies from another task's (`CopyAttachments`, by the worker
  once it creates the task, each once by `copied_from`), the owner's project marks
  (`project_marks`: favorite and archived, the web role's alone; the
  projects that have tasks or are configured with their marks, and the every-project board's
  filter leaving archived projects out),
  the owner's tags (`tags`: a lowercase name and its #rrggbb color;
  `task_tags`: the tasks carrying each; the web role writes them, the
  worker only reads them, and nothing
  routes on them, unlike `task_labels`),
  the owner's notifications
  (`notifications`: one per task status change to waiting on you or ready to
  merge, written by a trigger on `tasks`, its unread ones superseded by the
  task's next; the web role reads them and sets `read_at`, nothing else),
  the transcript (`transcript_entries`: each task's messages, recorded with
  a delivery's decision, and its run and subtask events, recorded by
  triggers on `runs`, `tasks` and `task_relations`; `task_pull_requests`: an
  agent PR's task; `pull_request_merges`: a merged one's merge commit, from
  the fresh read of its merge, recorded once), the post-merge steps
  (`post_merge_steps`: declared for a task's next merge, then bound to its
  merge commit; each step's result is its latest run's), the notice posts
  (`notice_posts`: per action key, the notice's confirmed comment and its
  pending post's attempt); the run events (`run_streams`, `run_attempts`,
  `run_events`: each followed run's stream by Task UID, its writes fenced by
  its lease, its oldest events dropped past its caps); migrations under an
  advisory lock, on two tracks in one schema (v1 in `migrations/`, the
  `/v2/` API's tables in `migrations_v2/`, each with its own version table
  recording applied migrations by file name; a frozen numbered sequence,
  then `YYYYMMDDHHMM_<name>.sql` keys); leases fenced by a token, so a
  worker that lost its lease writes nothing; role grants.
  The owner's commands an ask Session sends for the owner
  (`AcceptAskOwnerCommand`): agent rows marked as the ask's
  (`X-Gordon-Ask-Command`, its agent) under an `mcp-ask-` key, which the
  worker role's row policy admits for `event.AskOwnerCommands` alone.
  No agent write is refused for how many came before it: an agent
  command is refused only for its payload, and a repeated key answers
  dup.
- `internal/podlog`: Reading a run's output from its pods, folded in from
  Lucarne: `contract` (the `lucarne.transcript/v1` schema, Go types,
  identities and limits; `README.md` is the specification), `kube` (a run's
  Task by UID, its `kelos-agent` attempts through the Task → Job → pod chain
  by UID, their logs read bounded and resumed), `adapter` (each runner's log
  lines as events: `claude`, `codex`, `opencode`, golden-tested over
  `fixtures`, whose copies in `web/src/run/dev/goldens` a test keeps equal),
  `stream` (a hub following each run read: attempts, log readers, numbered
  updates, bounded replay and retained events, snapshots and subscriptions),
  `privacy` (the scan keeping private data out of the fixtures).
- `internal/pods`: The web mode's read of the agents' namespace's live
  pods for the pods page: `list` on pods and on metrics-server's pod usage
  (a metrics failure leaves the usage out), each pod described from its
  run's stored identity (`kelos.dev/task`) or, for a run Gordon has no
  row of, the image build of that Task name (`builds.go`, read from
  `image_builds`), its warm ask Session's project
  (`kelos.dev/session`) or its app name.
  A run's `Detail` names its task by title (`store.TaskTitles`).
  It also names the live pod of a task's runs (`RunPods`, `Run.pod`),
  each run's reused for `RunPodsTTL` (`runpods.go`).
- `internal/runstream`: The run events: each run's snapshot and updates,
  read in process from the `internal/podlog` hub, followed by the worker for
  every run of a task whose Kelos Task UID is known, and every image
  build Task it lists (`builds.go`), and stored as it flows (`run_streams`,
  `run_attempts`, `run_events`), one lease per run, resumed from the stored
  cursor, a snapshot read again after a reset or a lost position, until the
  run ends or its Task is gone; streams past their retention deleted.
  A claim takes the live runs the owner waits on (the task families) first
  and keeps a quarter of the followers for them; gauges count the streams
  waiting for a follower, by class.
- `internal/worker`: Inbox processor (fresh state, a task read by its Gordon
  id from its row, labels, relations and, for a task imported from
  Vikunja, the creator its import snapshot names (`RowTasks`),
  route, build the Tasks, one fenced transaction with the transcript
  entries), outbox (recover an ambiguous write before retrying it, defer one
  the provider cannot take yet; a pool of slots, each claiming the next due
  action once its own is recorded, the long-running kinds taking all but
  one slot, at least one), limits, graceful loops and the
  reconciler (its passes include the steps wait: the requeue, once per
  interval, of each task whose next post-merge step waits for an ArgoCD
  sync; and the complete parents' sweep: once per worker start, a decision
  of each open parent whose subtasks are all closed).
- `internal/outcome`: What an action executor tells the outbox about a
  write (`Ambiguous`, `Permanent`, `Deferred`, `Cancelled`) and the
  retry `Backoff`; a leaf, so executors need not import the worker.
- `internal/submit`: The Kelos submit executor (a Task of the run's name
  found first: this generation's is the lost create, another submitter's
  takes the run; per-variant limits (per account where the runner lists
  accounts: each account a budget of its own), held branches and one responder per
  task (another run of the task live, or one queued before it) keep
  submissions queued with why as their deferral reason, a model-free run counting
  against no variant; a run cancelled meanwhile is never created;
  a run whose Workspace's repository the GitHub App's installation cannot
  see (not created yet, or not added to the App) is held the same way, its task told
  once, and a failed check submits it),
  the run
  cancellation (a cancel, a close or a done task's), the retraction of queued messages (with the
  waiting-on-you status of a task it leaves no run answering, written on the
  task's locked row), the review supersede, a restart's deletion of its
  failed Task (`RunTaskDeleter`), the run observer (state and
  `task_exists` from Kelos, its finish hooks: the run completion record, the
  failure notices, a post-merge step's log on its task's transcript with its
  task's requeue, and the task's status: a task's own run that ended leaves
  its queued or running task waiting on you, a limit stop queues it;
  and a plan run's answer, which settles its planning request:
  `planrun.go`).
- `internal/tasklabel`: The Kelos Task label and annotation keys the
  dispatch configuration and Gordon share, under `task.spe.quebec/`.
- `internal/upstream`: GET-only GitHub reader (pull requests, their files, reviews and comments, listings),
  bounded per provider.
- `internal/githubapp`: The GitHub App's installation tokens (RS256 JWT),
  one per repository and kind of write or reads, cached until near expiry; a
  refused or rate-limited mint is held for a minute; repo `""` mints a
  `metadata: read` token for the whole installation (the rate limit reads).
- `internal/ghrate`: The GitHub App installation's rate limits for the web
  header: the worker reads `GET /rate_limit` as the installation (the
  GitHub reader's client, `upstream.GitHub.AsInstallation`: its headers,
  limit and metrics) on
  `GORDON_GITHUB_RATE_LIMIT_INTERVAL` and stores its `core` and `graphql`
  readings (`github_rate_limits`), which `githubRateLimits` answers, and
  their recent history (`github_rate_limit_readings`), which the MCP
  server's `github_rate_limits` answers with a burn rate.
- `internal/ghlife`: The GitHub writer and its outbox executors (reactions,
  the draft conversion and its record, marking Gordon's draft ready after a
  follow-up succeeded, label removal, skipped checks, the completion of a
  review check its ended run left unfinished, PR notices found again by
  their recorded comment or exact text), as the App; the GitHub
  reconciliation (missed owner requests, review-bot findings and
  merge-closes), the conflict reconciliation (confirmed merge conflicts of
  agent PRs, periodically and soon after a push to a Workspace's ref, a few
  runs in flight at a time and none while the stored `core` budget is below
  its floor), the readiness backstop and reads (check runs, commit dates,
  review threads) and the merge pinned to the head.
  It also makes the sibling pull requests' trial merges (on a short-lived
  `gordon-trial-` branch, since GitHub's merges API takes only a branch)
  and branch updates, within the conflict runs' bounds.
  It also starts, replays and discards their speculative conflict
  resolutions (the side branch, the replay through GitHub's commit, merge
  and ref APIs, a fallback kicking the conflict reconciliation); the
  start and the replay wait within the same bounds, a discard (which
  only settles the resolution and deletes its side branch) does not.
- `internal/limits`: What the run completions tell of the agents'
  subscription accounts (each oauth credential Secret a configured runner
  uses: each of its accounts' when it lists some, named and its default
  marked, else its `credential_secret`): the limit stops still in force, and whether a run on the account
  succeeded since (`INACTIVE`: switched or lifted) or not (`LIMITED`: the
  account in use, the owner is needed); it asks no provider: the share used
  is `internal/usage`'s.
- `internal/usage`: The subscription accounts' usage, Vigie's probe folded
  in: each account's token read from the web mode's
  `GORDON_ACCOUNT_USAGE_DIR`, the share used of its 5 h and weekly windows
  (and plan) asked of its provider (a one-token Claude Messages request's
  rate-limit headers, the Codex usage endpoint), one probe per account token
  at a time (concurrent reads share it; a read ends with its request, the
  probe goes on), a reading reused for `GORDON_ACCOUNT_USAGE_EVERY` unless
  the token changed; the account in use named on every read by the one
  sibling copy `<credential>-<account>` holding the same token (hashes
  compared).
- `internal/restart`: The limit restarts: Gordon's runs a subscription limit
  stopped, restarted as `<name>-retry<n>` once the limit reset, at most a
  configured number of times.
- `internal/lifecycle`: The task lifecycle's outbox executors, every write
  on Gordon's own task rows (labels, assignments, label sync, notices
  recorded on the task's thread in Gordon, once per action key or intent,
  ntfy sends bookkept in `ntfy_sends`, push-trigger tasks created once per
  rule while one is undone and started by a start command queued once per
  task, Renovate major tasks created once per package and target major,
  relations a set-relation command adds or removes, the entry a task
  branched from a message leaves in its parent's thread once it is created
  (`branch.go`), an agent's reply recorded on the thread as the agent's,
  every task Gordon creates (an agent's subtask, the web app's created task,
  a push-trigger or Renovate task) created in Gordon alone, once per create
  key, with its typed fields on its row, its labels in `task_labels` and its
  relations in `task_relations` (then, for a task sent at once, its start or
  ask command queued once), and every write on a task made to Gordon's
  tables, followed by the task's task update (source `task`)
  (`gordon_only.go`), a merge-when-green's label as its trusted creator made
  it; the bucket moves, comment reactions and status label projections
  queued before Vikunja's removal are finished as done by migration
  `202612170825_retired_task_actions.sql`, and the executor refuses
  their kinds),
  the failure hook of the run observer (a failed PR run's notice, a
  succeeded follow-up's mark-ready, an ended review run's check completion),
  the reconciler's draft sweep (the mark-ready of a draft of Gordon's whose
  follow-ups all ended, the latest not Failed, without one); a held
  run's queued notices still unfinished are finished as done by migration
  `202612212319_retired_queued_notice.sql`, and the executor has no text
  for them.
  A create-task's request relations (`request_relations.go`, an agent's
  `create_task` naming an earlier one's `request_id`) become relations
  once the earlier create-task's task exists: until then the action is
  deferred (limit `filed-blocker`, no failed attempt), and it fails for
  good when that create-task made no task (refused, failed, or done
  without one), through the executor's `Requests`.
- `internal/asklane`: The ask lane's dispatch target: an `ask` command's
  message posted to its project's warm Kelos Session (resumed through the
  Session controller's idle-resume handshake when its idle policy scaled it
  to zero), as its own turn once no other turn runs, through the Session
  runtime's client over a pod exec, its header naming the task's Gordon id
  (read from its row) and the ask's request key, with which the Session
  pulls the ask's MCP token: the message never carries it (`message.go`); the
  turn's reply recorded in the task's transcript.
  The ask is recorded delivered (`ask_deliveries`) just before it is
  posted, so its token is accepted from then until its reply. Idempotent per ask by the
  runtime's request id and the reply's transcript key.
  Its reconcile pass records a notice on the task of an ask left without
  a reply past a threshold, with the reason it waits, and sets the gauge
  of the oldest ask still tried.
  A planning request (`planning.go`: a `plan-now`'s ask) is posted only
  while it is pending, under a planning token, marked planning as it is
  posted, its reply settling the request (answered, failed, or archived
  as superseded); a Session that cannot take it fails it at once.
  A planning request a busy Session holds back goes to a plan run
  instead when its project has a plan profile (`planrun.go`), and the
  task's other asks wait while that run is pending.
  Each change of the reason an ask is held back (its Session not ready,
  resuming, busy, missing, failed) records a notice on the task, and a
  held ask's delivery records one that ends the hold.
  An ask on an ask-mode task makes it running (from the backlog or
  waiting on you) and its reply, recorded with the change, waiting on you
  once no other ask on the task is unanswered. A dead-lettered ask
  makes it waiting on you too, once no other is unanswered.
  A reply on a task in any other mode leaves its status to its runs.
  A reply that leaves an open task with no live run (not a do task's
  running) in its status notifies the owner all the same, so every
  answer reaches the bell.
  A chat to a global Session Gordon owns waits while it is replaced, is
  answered under the running template's variant, and runs the template's
  refresh command in the pod before its turn (a failure goes ahead, with
  a notice).
  While the turn runs, the text it streamed so far (the runtime's
  `assistant.delta` events) is saved as the ask's draft (throttled, and
  at each text block's end); recording the reply or dead-lettering the
  ask or chat deletes it.
  An ask to a project's on-demand Session (`on_demand`) that finds it
  missing creates it from its template in the `ask-session-templates`
  ConfigMap and waits for it to be ready; an ask to a Session being
  deleted waits for it to go.
- `internal/globalsession`: The global chat's Session when the routing
  file gives `global_session` templates: a reconcile pass that compares
  the live Session with the owner's choice (`global_session` row) and
  queues a replace action, and its executor, which deletes another
  Session once a dry run of the new one's create is admitted, waits for
  it and its workspace claim to go, and creates the chosen template's.
- `internal/sessionrestart`: The restart of a chat task's Session (the
  global chat's or a project chat's, the owner's `restart-session`
  command): its executor deletes the Session's pod by UID unless one
  started after the command is running already, and records a notice in
  the chat's thread; a Session with no pod is left asleep.
- `internal/session`: The agent session store, on the worker's agent
  listener beside the MCP server: a run's Claude Code session file put and
  read by the run's Kelos Task UID (and its task's latest), in Postgres
  (`agent_sessions`), scoped by the MCP task token; the session id Gordon
  chooses per task (`session_id` in a run's Task); sessions past their
  retention deleted.
  An ask Session's turn reads the task's latest and stores the task's ask
  conversation with the ask token (`ask.go`), so a task's asks and runs
  continue one conversation; a token tied to its ask only while the ask
  is delivered and unanswered, or answered less than
  `store.AskUploadGrace` ago.
  A project's ask Session pulls its turn's token with the project's
  Session credential (`ask_token.go`, `POST /v2/sessions/ask-token`):
  the token of a delivered, unanswered ask on one of the project's ask
  Sessions, named by its task and request key.
- `internal/inject`: Messages into a live run, on the worker's agent
  listener: a run's pod asks by its Task name and generation, with its task
  token; the follow-ups queued behind it that run like it (an owner's
  message each, the same execution) are delivered in order under the
  admission lock (Kelos still running the asking Task, none of theirs
  created), their runs finished so they never start, and every delivery into
  that generation after the pod's last one answered (`run_deliveries`).
- `internal/mcp`: The agent MCP server, served by the worker on its own
  listener: Streamable HTTP JSON-RPC, a task token (an HMAC of the task id,
  rendered into each run's Task as `mcp_token`, or read by its pod from the
  Secret `mcp_token_secret` names, which the submitter applies first)
  scoping reads to the token's task and the tasks directly related to it,
  read-only tools over the task row and its description, the transcript,
  relations, subtasks, the attachments Gordon holds (`task_attachments`) and
  post-merge steps, the token's task's post-merge steps (checked against the
  allowlist), and write tools on the token's own task (comment, subtask,
  relation, flags, `edit_task`'s patch of its typed fields and
  priority, which `get_task`, `list_subtasks`, `list_relations` and
  `search_tasks` read and the create
  tools take), each an agent command stored in the inbox and decided
  and written like the model-free commands; none writes to GitHub.
  `get_request_status` reads what became of one (queued, applying, done,
  refused or unchanged with the reason, failed) from its inbox row and
  actions; not of a run's `create_task`, whose request is keyed by its
  project, not a task.
  A task token also gets `start_task` (`run_start.go`): the owner's
  Start on a task its own task's runs filed with `create_task` (its
  create key names the task, `store.FiledByAgentsOf`) or a subtask of
  its own, never its own, its parent, its blockers or another related
  task, sent only when the owner's message asks for that start. It is stored as an ask's row attributed to the
  task's agent, so Gordon decides it as the owner's Start (same
  refusals, limits and deferrals) and the transcript names the agent.
  `create_task`'s `blocked_by` and `blocking` (`create_task_deps.go`)
  relate the new task to Gordon ids the token may relate (an ask's or a
  workstation call's without `task_id`: any task; a planning request's:
  one already related to its task; any other: its task's project's or
  related to it) and to the tasks of earlier `create_task` calls by
  `request_id` (`Reads.ProjectNames`, the configured projects, is where
  their rows are looked up; one refused or failed is refused at once),
  in the create-task's `relations` and `request_relations`.
  `create_task`'s and `create_subtasks`' answers carry a `warning`
  (`dependency_warning.go`) when a description reads like a dependency
  ("depends on", "blocked by", "after … is merged", a related task's or
  another subtask's title) and no relation records it; it never refuses.
  `attach_image` stores an agent's PNG, JPEG, SVG or WebP (checked, at
  most the upload cap) into its own task's attachments at once and
  answers the Markdown reference the thread shows as the image. An
  identity token (`gordon mcp-token cluster-triage`) is the cluster
  triage's, an agent without a task: it finds the triage tasks of a
  fingerprint and files a task of origin `cluster-triage` in a configured
  project, and reaches no task tool. A workstation agent's identity token
  (`gordon mcp-token workstation-<agent>`, for `claude`, `codex` and
  `opencode`) gets the task tools with `task_id` required in every call: the
  named task is the call's own
  (`create_task` alone takes it as optional: without it, `project` is
  required and the task is related to no task but those its
  `blocked_by` and `blocking` list),
  and its replies and edits are attributed to
  `workstation-<agent>` (`edit_task`, like `move_task`, on any task it
  names); it also gets the ask's lifecycle tools
  (`start_task`, `cancel_task`, `restart_task`, `close_task`,
  `complete_task`, `delete_task`), each sending the owner's command as an ask's,
  attributed to `workstation-<agent>`. The `global-chat` identity
  (`gordon mcp-token global-chat`) gets a workstation agent's task tools
  (not the lifecycle tools), reads and writes,
  its replies attributed to `global-chat`, plus `search_tasks` across
  projects
  and `usage_report`, counts and run costs of how the owner used Gordon
  over a window.
  A project's ask Session credential (`gordon mcp-token
  session-<project>`, `MintSession`) reaches no tool: only the session
  store's ask-token route takes it.
  An ask token (`gmcp1_ask-<task>_<agent|request in base64url>_<MAC>`,
  `MintAskFor`, `token_turn.go`), tied to one ask and accepted only
  while that ask is delivered and unanswered (`ask_live.go`, through the
  worker's `Reads.Asks`), which the
  project's Session pulls for each ask, reads any task's row,
  transcript, relations, subtasks and attachments (not its post-merge
  steps), finds tasks with `search_tasks`,
  reads `usage_report`,
  and creates and updates tasks
  from it
  (subtasks, relations, flags, moves) but posts no comment and asks for
  no wake.
  Its `create_task` is a task token's: a backlog task in any
  configured project, related to the asked task, with no go to wait
  for.
  Its `relation` (`related`, `blocked_by` or `blocking`) relates it to
  the asked task as a task token's does.
  An ask token naming the Session's agent (`MintAskFor`'s) also
  reaches the ask-only tools that send the owner's commands
  (`sendForOwner`) on the asked task or any other,
  recorded as that agent's for the owner; no other token reaches them,
  but a workstation agent's identity, which reaches the lifecycle tools
  below.
  They are `start_task` (with an optional agent), `cancel_task`,
  `restart_task` (the task's latest model run, which failed,
  submitted again), `close_task`, `complete_task` and `delete_task`
  (`ask_lifecycle.go`),
  each refusing an archived task at once but `cancel_task`, which the
  worker decides.
  `set_agent`, `set_fix_suggestions`, `set_resources` and `set_account`
  (`ask_fields.go`) send `set-agent`, `set-fix-suggestions`,
  `set-resources` and `set-account` the same way, each refusing an archived task at once.
  `propose_plan` (`ask_plan.go`, `ask_plan_choices.go`) writes a new
  revision of the task's plan at once (`store.ProposePlan`) through the
  worker's `Reads.Plans`, its choices checked against the trusted
  configuration; it approves and starts nothing.
  A planning token (`MintPlan`, `ask_planning.go`) lists the ask's tools
  (a Session's proxy lists once, with its first turn's token) and runs
  the ask's reads,
  `move_task` (a misfiled task: move it and propose no plan; the move
  carries the request, and Gordon re-plans the task in its new project,
  once per owner's plan-now: `store/planning_replan.go`),
  `create_task` and `set_relation` (a task the owner asks for, and only
  an added `blocked_by` or `blocking` from its own task to a task
  already related to it, as one its `create_task` filed is;
  `ask_planning_writes.go`) and
  `propose_plan`, on its own task while its request is
  pending (`store.PlanningPending` for the first two); every other ask
  tool is refused at the call.
  `edit_description` writes the task's description at once, as the web
  app's `editDescription` (`store.EditTaskDescription`, its editor and
  transcript author the ask's agent), through the worker's
  `Reads.Descriptions`.
  Both refuse a task planned (a plan revision or a planning request)
  or out of the backlog (`store.ErrDescriptionLocked`).
  `add_note` and `retract` (`ask_messages.go`) send the owner's `note`
  and `retract` the same way: a note joins the transcript as the
  agent's for the owner and starts nothing, apart from the ask's reply,
  which Gordon still records from the turn's text.
  `rereview`, `merge_when_green` and `run_steps` (`ask_pulls.go`) send
  `re-review`, `merge-when-green` and `run-steps` the same way, each
  refusing an archived task at once; the worker's other refusals (no
  open pull request, a done task, no pending step, ...) come as notices.
  `approve_subtasks` and `reject_subtasks` (`ask_proposals.go`) send the
  owner's `approve-subtasks` and `reject-subtasks` the same way, on the
  proposals of the subtasks named or every one still waiting
  (`approve_subtasks` with `start` also starts the parent's chain); an
  archived parent's included (the worker decides it, as the owner's,
  leaving the parent's status alone). No run's token reaches them.
  `send_do` (`ask_relay.go`) sends the owner's `do` the same way, its
  text (`instruction`, at most 16 KiB as the
  web app's) the owner's instruction in the ask's words: `send_do` is
  how an ask resumes a task that has run (waiting on the owner, in
  review), where `start_task` is refused (`in-progress`); on a task
  not started it is refused (`task-not-started`). Its entry
  is the ask's relay (author the agent), never the owner's own, and
  the run reads the text so (`transcript.Relayed`: the follow-up's
  prompt, a message delivered into a live run by `internal/inject`, and
  the prompt transcript's `(ask, relaying ...)` header).
  `submit_image_build` (`ask_image_build.go`) queues a manual build of
  one of the asked task's project's own catalogued images (its
  `repository` the project's), at one of its branches or a full SHA,
  only while an ask on the task is under way (`store.AskUnderway`): the
  worker stores it as an `image-build` inbox row
  (`store.AcceptAskImageBuild`, `event.AskImageBuildHeader`), which the
  router decides as a signed request's, requested by the ask.
  The ask token's `initialize` instructions (`askInstructions`) list
  every write it has, task writes and ask-only tools alike, each sent
  only when the owner's message asks for it, the rule every ask-only
  tool's description repeats.
  Every token, `global-chat`'s included, also reads
  the GitHub App's stored rate limits (`github_rate_limits`).
  Task, ask, workstation and `global-chat` tokens read the agent roster
  of a task's project (`list_agents`, `Roster`): each routing variant
  with its runner and the dispatch configuration's `purpose`, the
  project's default agent, and the cores and memory choices with the
  defaults a run takes, from trusted configuration and settings alone.
- `internal/argocd`: ArgoCD Application reads through the Kubernetes API:
  whether an Application synced a commit of a repository (its revision on
  that repository, compared with GitHub).
- `internal/transcript`: What a decided delivery adds to its task's
  transcript: an agent PR's comment,
  review (with the review bot's verdict) or opening and closing, a `/v2/`
  command, each with its source, kind and author; only for configured projects and
  repositories. Also the transcript as a prompt quotes it: one header line
  per entry (time, author and kind, URL) and its body, the newest entries
  that fit the cap, with a note when older ones or the task's creation are
  missing. A `do` is an `owner_message` whose ref names the
  message, and an
  owner's command that did nothing adds a `notice` saying why (keyed by the
  command and `/refused`). A `create-task` branched from a message is a
  `command` in its parent's thread, its ref the message's entry
  (`branch.go`), followed by the subtask's own entry once it exists. A
  task's thread read back as comments (`thread.go`), for the router's and
  the lifecycle's notice checks: imported comments and the notices and
  replies Gordon recorded.
- `internal/settings`: Project settings from trusted configuration: each
  project's seed (default agent and its effort, mode `ask`, common and stack
  reviewers, the agent's variant limit as slots, fix suggestions on) and the
  checks an edit must pass; `Apply` is the one checked write, called by the
  `/v2/` route and by the web API's `updateProjectSettings`.
  `ValidateAccounts` checks an edit of the subscription accounts'
  settings (each account a runner lists, no `default_account` turned
  off), for `PUT /v2/settings` and `updateGlobalSettings`.
  `ValidateAgentDefaults` checks the global default agents (each a
  configured agent); `Validate` checks a project's chat and planning
  agents against its ask Sessions, and the seed takes the global
  implementation agent first.
- `internal/onboard`: The new-project form's answers (repository name, new
  or existing, visibility, license, description, title, parent,
  AgentConfigs, CI checks), their checks against the routing configuration,
  and the onboarding task they become: its title and a description giving
  each answer under the flag of the deployment's onboarding script that
  takes it. It reads no database and no GitHub: `internal/graph` serves it
  as `onboardProject`.
- `internal/graph`: The web app's GraphQL schema (`schema.graphqls`,
  `tokens.graphqls`, `projects.graphqls`, `builds.graphqls`,
  `snooze.graphqls`, `priority.graphqls`,
  `tags.graphqls` (the owner's tags: `tags`, `setTags`, `updateTag`,
  `deleteTag`),
  `resources.graphqls` (a task's
  `cores` and `memory` choices, and the dispatch file's choices in
  `newTaskOptions`),
  `accounts.graphqls` (a task's account choice and the accounts it may
  choose, `setAccount`, each agent's accounts in `newTaskOptions`, a run's
  account and the header's account names),
  `plans.graphqls` (a task's plan: `plan`, `planRevisions`,
  `planApproval`, `approvePlan`, `keepPlan`),
  `notifications.graphqls` and `pods.graphqls`
  (`pods`: the agents' live pods through `internal/pods`; status `OFF`
  without one), gqlgen; `go generate
  ./internal/graph` rewrites `generated.go`, `models_gen.go` and the
  resolver stubs after a schema change) and its resolvers over the store's
  web reads: one query per screen (`task`, with its runs' `cost`; `inbox`,
  `githubRateLimits` (the GitHub App's budgets the worker last read),
  `accountLimits` (each configured subscription account's limit stops from
  the run completions, assessed by `internal/limits`, and its `usage` from
  `internal/usage`, asked only when selected), `board` (every project's but
  the archived ones' without a project), `taskGraph` with its subtasks'
  scheduler states and the project's slot use, `projects`, `projectList`
  with each project's favorite and archived marks), `runEvents` for a run's
  stored output page by page, `searchTasks` (every task but the deleted ones
  whose title or description holds every word of the query, or the task of a
  typed Gordon id), the new-task form's `newTaskOptions` (each project's
  defaults, modes and agents, resolved by the router the worker decides
  with) and `parseQuickAdd` (`internal/quickadd` on the routing
  configuration, with the related tasks' titles; it stores nothing), and a
  mutation per owner command (`startTask`, `cancelTask`, `restartTask`, `closeTask`,
  `deleteTask`, `completeTask`, `rereview`, `mergeWhenGreen`,
  `cancelMergeWhenGreen`,
  `mergePullRequest`,
  `setRelation`,
  `runSteps`, `retract`, `sendMessage` for an ask, `createTask` with typed
  fields only, `branchedFrom` naming the transcript entry a subtask is
  branched from, checked against its parent's thread), each storing its
  `/v2/` command in the inbox; the settings page's `projectSettings` (the
  row, what an edit may name, and the ask lane as configured with its last
  ask and reply from the transcripts) and `updateProjectSettings`
  (`internal/settings` `Apply`, refused when the row changed since
  `ifUpdatedAt`) with `globalSettings` and `updateGlobalSettings` (the
  global auto-merge default: the web role's only writes besides the inbox, its
  `api_tokens`, its `project_marks`, the tasks' snooze, description and
  priority, the owner's tags (`tags`, `task_tags`)
  and the notifications' and the chats' read marks), and the new-project form's
  `newProjectOptions` and `onboardProject` (`internal/onboard`'s checks,
  then a `create-task` in the web mode's onboarding project);
  `commandOutcome`, what a task's transcript (else the command's inbox row:
  a dead letter, a task no configured project holds) says of a command
  stored under a key, and `createTaskOutcome`, what a stored `createTask`
  became, from its inbox row, with the created task's Gordon id
  (`task`, by its create key) once it is created. `graphtest` is its in-memory store for tests.
  `sendMessage` takes `ASK`, `FAN_OUT` or `DO`, `retract` a Gordon
  message (its deprecated `comment` is refused), `setProjectFavorite` and `setProjectArchived` write the
  owner's marks on a project that has listed tasks or is configured (`project_marks`, directly: no
  command), `setPriority` writes the owner's priority of a task
  (`tasks.priority`, directly: no command),
  `createTask`'s `priority` field sets a new task's priority (normal
  without it),
  `setTags`, `updateTag` and `deleteTag` write the owner's tags (`tags`,
  `task_tags`, directly: no command),
  `snoozeTask` and `unsnoozeTask`
  write the owner's snooze of a task (`tasks.snoozed_until`,
  `snoozed_for_blockers`, directly: no command; the `inbox` leaves out
  snoozed tasks and those waiting on you behind an open blocker),
  `notifications` and `markNotificationsRead` read and mark the owner's
  notifications (`notifications.read_at`, directly: no command),
  `webPushKey`, `subscribeWebPush` and `unsubscribeWebPush` the VAPID
  public key and the browsers subscribed to the notifications
  (`push_subscriptions`, directly: no command),
  `recordPageView` counts a view of one of the app's pages by route
  pattern (`page_views`, directly: no command; `internal/pageview`),
  `markChatRead` moves a chat's read mark and `Inbox.unreadChats` lists
  the chats with agent replies past it (`chat_reads`, directly: no
  command),
  `Task.messageModes` says which modes a task takes, and each transcript
  entry carries its `key`. The API tokens' fields (`apiTokens`,
  `mintApiToken`, `revokeApiToken`), the web push subscriptions and
  `recordPageView` carry
  `@forwardAuthOnly` (`caller.go`): a caller authenticated by a token
  (`Caller.Via`, set by `internal/webapi`) reaches every other field as the
  owner, never these. `builds.graphqls`: Gordon's image build queues read
  from the store (`builds`, query and subscription, the subscription
  re-reading every `BuildsPollInterval` and answering each change),
  `build(id)` (the laptop CLI's), `cancelBuild`, the owner's
  `cancel-build` command, with `cancelBuildOutcome`, and `buildOutput`, a
  build Task's stored run stream; `Task.builds`, the builds of its pull
  requests' merge commits (by `sha`, or a `push-`/`reconcile-` request of
  one in `mergedIds`), and `PullRequest.mergeSha`.
- `internal/builders`: The BuildKit builder probes, in the
  worker: an mTLS `ListWorkers` call (TLS 1.2, the publish pool's client
  certificate) per configured platform each round, nothing else, classified
  `healthy`, `unreachable` or `refused`; each round replaces the
  platforms' rows of `builder_probes` (`since` kept while a state holds)
  and logs every change of state ("Builder probes" in DEPLOYMENT.md).
- `internal/buildcatalog`: The image catalogue Hollingsworth renders
  (`helm/kelos` `catalog.json`), the scheduling fields only (repository,
  environment, artifact, branches, platforms, `onPush`), validated at load with the
  `onPush` defaults filled; a lookup refuses an unknown image or another
  environment.
  An entry's `artifact` is an `image` (the default) or a `testflight`
  upload, which has no platforms and one attempt by default
  (`artifact.go`).
- `internal/buildqueue`: The image build scheduler, in the
  worker: one FIFO queue per `(image, environment)` over `image_builds`,
  branch-head requests coalesced, quiet window only behind another build,
  `waiting` on required checks, retries with doubling backoff, a global
  running cap, cancel;
  a key held, and a slot counted, while a Task of one of its builds has
  not ended though its row moved on (requeued, cancelled, past its
  deadline);
  every `image_builds` access in one locked
  transaction, a tick's claims fenced by its `worker_leases` lease (taken
  in an upsert of its own, outside the lock). The Task runner is an
  interface (`internal/buildrun`'s in the worker); the check run reads
  are wired with the GitHub App ("Image build queue" in DEPLOYMENT.md).
- `internal/buildrequest`: The image build intake's pure part, which the
  router decides on: the images a push builds (repository, `onPush`
  branch, file patterns over the net change, Kelos' doublestar rule),
  the request ids (`push-<sha12>-<hex6>`, `reconcile-...`), a
  signed request's body validation into a manual build, and the
  `queue-image-build` action carrying a request.
- `internal/buildintake`: The outbox executor that submits a
  `queue-image-build` action's request to the scheduler (an id it knows
  is applied), the one that cancels a `cancel-image-build` action's build
  (the owner's `cancel-build`; a finished build left as it is), and the
  reconcile ticker queueing each coalescing image's
  branch head the queues lack ("Image builds on push" in DEPLOYMENT.md).
- `internal/buildrun`: Image builds as Kelos Tasks through the outbox:
  the scheduler's Runner queues an attempt's `create-build-task` and
  `delete-build-task` actions (keyed by build id and attempt), their
  executors create the Task from the template while the build runs that
  attempt and delete it once the build moved on (each from its artifact's
  template; a start of an artifact without one is refused), and the Observer reports
  each Task's end, deadline or loss to the scheduler from the worker's
  Task list ("Image build queue" in DEPLOYMENT.md);
  `LiveTasks` lists the Tasks not ended for the scheduler's tick.
- `internal/buildtask`: The image build Task: the templates by artifact
  (`GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE`, `GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE`:
  `templates.go`) and their checks, rendered with
  the five request fields JSON-escaped; the Task names; the
  `gordon.spe.quebec/image-build` and `-attempt` labels; the runner's
  result JSON read back; and the admission check against the dispatch and
  routing configurations' execution profile.
- `internal/runcost`: A task's cost as its runs' runners reported it
  (Sillage's cost view folded in as a local query): per attempt, its last
  session-scope usage (a running total) or the sum of its step-scope usage;
  per run and per task, the exact decimal sum of the known costs, `partial`
  when a part is unknown or still to come, `unknown` (never $0) when none is
  known.
  It also sums sets of streams (a run generation's, a merged task's) and
  summarizes groups of them for `usage_report`: total, exact median and
  summed token counters.
- `internal/webapi`: The web mode's API under `/api/`, for the owner named
  by the forward auth's `X-authentik-username` only: `POST /api/graphql`
  (internal/graph, bounded in size, complexity, time and concurrency; with
  `Accept: text/event-stream`, a stream of answers on a stream slot, the
  `builds` subscription's) and `GET /api/tasks/{id}/events`, a server-sent
  event stream of a task's summary, its transcript entries, its live
  runs' stored output, its asks' drafts and a stamp of its plan and
  planning (so a later plan revision, which moves neither the status nor
  the thread, reaches the page), polled from the database and resumed
  from a cursor.
  `TokenHandler` serves the same routes on the token listener
  (`GORDON_API_LISTEN_ADDR`, off by default) to native clients with an API
  token in `Authorization: Bearer`, never trusting `X-authentik-*` (it
  deletes them) and refusing browser requests; a token is looked up on every
  request and a stream it opened checks it every
  `TokenRecheckInterval` (so a revoked or expired token's stream ends
  within that interval, not at once); failed
  authentications are counted per client and logged within a budget
  (`tokenlimit.go`).
- `internal/webtiming`: The web mode's request timing, around both its
  listeners: a duration histogram by route (`webapi.Route`), method and
  status class, the event streams counted apart (ended and open), and a
  `slow web request` log line from `GORDON_WEB_SLOW_REQUEST` on, naming
  the GraphQL operation the API recorded (`SetOperation`).
- `internal/pageview`: The web app's route patterns a page view is
  counted under (`routes.json`, which `web/src/lib/route.test.ts` checks
  `patternOf` against), the longest route taken and the page views'
  retention in days.
- `internal/webpush`: Web Push of the owner's notifications: the
  `web-push` action's executor (the notification to every subscribed
  browser, each send reserved in `web_push_sends` first, at most one
  unconfirmed per browser, a gone subscription dropped), the message
  encryption (RFC 8291, aes128gcm) and the VAPID token (RFC 8292),
  standard library only; the subscriptions' validation (an `https`
  endpoint on a host name).
- `internal/apitoken`: The API tokens' format: `gordon_pat_` and 256 random
  bits in base64url, stored as their SHA-256 digest (no slow hash: the
  secret is not a person's), compared in constant time; lifetimes (90 days
  by default, 365 at most) and the name bound.
- `internal/web`: The web mode's handler: the Svelte 5 app built from `web/`
  and embedded from `internal/web/dist` (`all:dist`; a binary built without
  it embeds only `.gitkeep`, answers every page 503 `web app not built` and
  is not ready). Every file of the build by path, the entry page for a
  client-side route (a path with no extension outside `assets/`), 404 for
  another missing file or any dotfile; `assets/` (content-hashed names)
  cached for a year, the rest revalidated by a SHA-256 ETag; a Content
  Security Policy limited to `'self'`, except that images may also use data
  URLs and `https://assets.spe.quebec`, so the build has no inline script or
  style.
- `internal/web` (`appsite.go`): The iOS client's universal links:
  `/.well-known/apple-app-site-association`, plain JSON naming the app
  (`web.AppID`) for `/tasks/*`, on both web listeners (see DEPLOYMENT.md,
  "iOS universal links").
- `web/`: The web app (Svelte 5, Vite, TypeScript): `src/app.css` is
  Gordon's one theme, the color tokens that replace Vigie's, Sillage's and
  Lucarne's three sets, each declared as `light-dark(<light>, <dark>)`;
  the system's scheme (`prefers-color-scheme`) by default, and a System /
  Light / Dark switch that stores the choice in `localStorage`
  (`gordon.theme`) and sets `data-theme` on `<html>` (`public/theme-init.js`
  applies it before the first paint).
  A Colors select beside it picks a palette (blue by default, or red,
  orange, green, teal, purple, pink: `src/lib/palette.ts`), stored as
  `gordon.palette` and set as `data-palette` on `<html>`, whose
  `app.css` block tints the page, surface, text, border, hover,
  selected, link, focus, shadow, accent, navigation, code background and
  chart grid tokens; the status, diff, chart series and parent tones stay
  as they are.
  The Colors select's Random choice, stored as `random`, draws one of
  the seven palettes on every page load.
  Components use the tokens, never a
  color of their own (`npm run lint:colors`); `src/lib/tokens.test.ts`
  checks WCAG AA contrast of every pair the pages draw, in both schemes
  and every palette.
  Pages by path (`src/lib/route.ts`; the web mode answers every client-side
  route with the app): the inbox at `/` (`src/lib/InboxPage.svelte`, the
  `inbox` query through `src/lib/api.ts`: tasks waiting on you, waiting
  for approval, ready to merge and in review, and the chats with unread
  answers (marked read by the chat's page while it is visible), read again every 30 s while the tab is visible and when it is
  shown, the count in the tab title); `/tasks/{id}` the task thread page
  (`src/lib/TaskPage.svelte`: the `task` query, then the task's event
  stream (`src/lib/taskstream.ts`: a stream the browser gives up on, such
  as one refused 503 while the stream slots are full, is shown
  disconnected and opened again from the page's cursor, after 3 s
  doubling up to 30 s, until one opens);
  the header with the typed fields, pull requests, the image builds
  their merges started (each linked to the builds page at
  `/builds#build-<id>`, which marks that build, opens its recent list and
  shows its output), the transcript with each run's
  stored output inline where it started (its run and command events,
  Gordon's start notices, its refusals of a start on a task assigned to
  no agent (`refused no-agent-assignee`, a refused `do` message's
  kept), its ask hold and delivered notices (`ask-held`, `ask-delivered`:
  the ask's chip says where it stands instead, `src/lib/askhold.ts`,
  for example `ask · answering… · relaunching session…`, the notice as
  its tooltip),
  its subtasks-proposed notices (`src/lib/hiddennotices.ts`: the
  proposals list shows them, with their approve and reject buttons)
  and messages and reviews with a
  blank body (an approval with no text) left to the history tab; Gordon's start notice on
  a pull request (`src/lib/prstart.ts`) left out too, the output of the run
  it names shown in its place when the task has that run's stream), the
  live one streaming and finished ones
  collapsed, a started live run with no stored output yet a "waiting for
  output" block naming its pod (`src/lib/WaitingRun.svelte`, placed by
  `src/lib/placeruns.ts`; the page reads its runs again every 10 s, for
  5 minutes at most, until each waiting run's pod is named),
  a "Show pull request notices" checkbox above the transcript that, when
  cleared, hides its pull request events and Gordon's pull request
  notices (opened, merged, ready to merge, round limit, checks missing,
  auto-merge refused, merge refused) and the pull request messages and reviews of
  `[bot]` logins (the GitHub App's and the review bots';
  `src/lib/threadprefs.ts`, kept in `localStorage`,
  `gordon.thread.hidePRNotices`),
  the runs, subtasks and siblings on the side; the description
  under the header, an imported HTML one or Gordon's Markdown, edited in place as
  Markdown (`TaskDescription.svelte`, `description.ts`: an HTML one
  converted for the editor, saved with `editDescription`; read-only once
  the task is planned or out of the backlog, `descriptionEditable`)); the title
  edited in place by clicking it (`TaskTitle.svelte`, `title.ts`: one line,
  saved with `editTitle` on Enter or when the field loses focus, Escape
  puts it back); `/board` for
  every project and `/board/{project}` for one, the kanban board page
  (`src/lib/BoardPage.svelte`: the `board` query, read again every 30 s
  like the inbox, in order a *starts after blockers* lane (`Board.blocked`,
  `BoardBlocked.svelte`: the queued tasks an open task blocks, out of their
  status's lane, each naming the blocker whose end starts it, with Don't
  start to cancel the queued start; a blocked backlog or waiting task keeps
  its own lane, its card saying what blocks it and its start reading Start
  when unblocked), backlog, a *planning*
  lane (`Board.planningLane`, `BoardPlanning.svelte`: the backlog and
  waiting tasks whose planning request waits for the project Session or is
  being planned, blocked or not, out of their status's lane until the
  Session answers), a *needs approval* lane (`needsApproval`, the agents'
  subtasks waiting for the owner's go, grouped by parent plan, and the
  tasks whose plan waits, `BoardNeedsApproval.svelte`), always shown,
  waiting on you, then queued, running, review and ready to merge;
  *done*/*won't do* (`BoardClosed.svelte`) as a counted toggle view, not
  lanes; the waiting lane holds the inbox's
  tasks but the timed snoozes, which carry a badge, and the blocked ones;
  each card's planning activity
  (`Board.planning`), resolved agent/effort/resources (`newTaskOptions`'
  defaults) and one contextual primary action (`src/lib/boardaction.ts`);
  a Queued card's exact wait reason (`Board.queueBlockers`, a dependency
  only, never a capacity reading Gordon does not keep); a card's own
  "Task controls" button, or a drop onto running or the closed view, opens
  a task drawer (`BoardDrawer.svelte`) with the task page's own close,
  cancel and start controls, so a drag onto running sends `startTask` only
  from there, never unseen, and a drag onto done sends nothing by itself);
  `/list` for every project and
  `/list/{project}` for one, the list page (`src/lib/ListPage.svelte`: the
  same `board` query as a sortable table, closed tasks hidden until asked, a
  filter on the title or `#id`, a column picker; the columns, sort and
  closed choice kept in `localStorage` (`gordon.list`) and taken from
  another tab when it changes them; a Board / List switch on both pages);
  `/tasks/{id}/graph` the parent page (`src/lib/ParentPage.svelte`: the
  `taskGraph` query, the subtasks' blocked-by graph laid out in columns by
  depth (`src/lib/parent.ts`) and a card per subtask with its last message;
  dropping a node on another, or a node's *Relate* button from the keyboard,
  opens a form that says the relation back (blocked by, parent or related),
  refuses an edge that exists or would close a cycle, and saves on
  confirmation only: `GraphEditor.svelte` sends `setRelation`, asks
  `commandOutcome` what became of it, draws the edge dashed until the task
  sync read it back, offers *Undo*, and lists the drawn edges with a
  *Remove* each); `/tasks/{id}/history` the history tab
  (`src/lib/HistoryPage.svelte`: the `task` query's transcript and run
  streams on one time axis, a lane per actor (people, agents, GitHub,
  Gordon), a dot per entry and a bar per run, then the same as a
  chronological list; a duration only when both ends are recorded);
  `/tasks/{id}/cost` the cost tab (`src/lib/CostPage.svelte`: the task's
  `cost`, each run and its attempts with their tokens, unknown never shown
  as $0); both read again every 30 s, linked from the tabs of the task's
  pages. `/search` the search page (`src/lib/SearchPage.svelte`,
  `src/lib/search.ts`: the `searchTasks` query as typed, every project's
  tasks, closed and archived ones too, whose title or description holds
  every word, the task of a typed id first; the query kept in the address as
  `?q=`), which `/` opens from any other page (outside a text field and the
  open quick-add line). `/help` the help page
  (`src/lib/HelpPage.svelte`: statuses, commands, reply modes, quick-add
  tokens, pull requests, subtasks and the keys, these read from
  `src/lib/shortcuts.ts` and `src/lib/keynav.ts`, which bind them), which
  `?` opens from any other page. Task creation (`src/lib/newtask.ts`, the
  `newTaskOptions` and `parseQuickAdd` queries and the `createTask`
  mutation): the quick-add line (`src/lib/QuickAdd.svelte`) in a dialog the
  navigation's *New task* button or `n` opens from any page
  (`src/lib/NewTaskDialog.svelte`); `i` goes to the inbox from any other
  page (outside a text field and the open quick-add line, `b` to every
  project's board from any page but a board, Shift+B to the builds page
  from any other page while its link shows (Shift held: Caps Lock alone does
  not count), and `p` to the pods page from any other page while its link
  shows), parsed by the API as it is typed, never in the browser, each
  token a chip whose × makes it text again and a token that names nothing
  flagged on its chip and never
  saved, Enter saving for later, Ctrl+Enter planning (a non-do *mode
  token refused), Shift+Enter dispatching and Tab opening the
  full form prefilled (a *chat token listed as not carried: the form
  makes code and ops tasks only); the form (`src/lib/NewTaskForm.svelte`, also the page
  `/new`): project, a Priority select (normal unless changed) and one
  idea field, no separate title (its provisional
  title the first non-blank line, `newtask.ts`'s `noticeTitle`, folded from a
  quick-add line's own title, `foldTitle`), relations picked by title or id
  (`src/lib/RelationPicker.svelte`), attachments, and *Start at*
  (`src/lib/newtaskstart.ts`): three cards, *Draft* (saved to the backlog),
  *Plan* (the `planNow` field; disabled with its reason for an ops kind or
  a project without an ask lane) and *Run* (sent at once), opening on Plan
  where the project can plan, else Draft. One primary button, *Create*,
  *Create & plan* or *Create & run*, pressed by Ctrl+Enter too, disabled
  with its reason beside it when the choice cannot run (a blank idea
  disables it without one). A *Run settings* line, "used by Run, or as
  the plan's defaults", summarizes the kind, agent, effort, cores, memory
  and account resolved to their defaults; its *Change* opens the task
  page's `RunSettingsPanel.svelte` inside the form (`embedded`, nothing
  locked, the accounts following the agent picked), and Local and Auto
  merge are switches beside it. The
  form has no mode selector: it always sends its mode, do, or ops once
  the panel's kind is an ops target, whatever the project's default
  mode. One idempotency key per task
  kept across a retry in the project and action it was sent for (another
  project or action after a failure that may have stored it asks first),
  then `createTaskOutcome`
  read until the task is created, refused or failed.
  The quick-add dialog and `/new` keep the draft on screen, taking no
  second save, until then, and open the created task's page
  (`onopen`); a refusal or a failure leaves the draft to save again.
  Files dropped, pasted
  or picked into the form (screenshots) are uploaded as they are added
  (`POST /api/uploads`, `src/lib/uploads.ts`), listed with a remove each,
  and sent as the task's `attachments` once every one is stored. The task
  page's attachments card (`AttachmentsCard.svelte`, `attachments.ts`)
  attaches picked files to an existing task the same way, then
  `attachUploads` copies them into it (none on an archived task).
  An image pasted into a description (the form's, or the task page's
  editor, which attaches it at once) is also named where it was pasted,
  `![name](/api/uploads/<upload id>)` or `/api/attachments/<id>`, and a
  description shows each image it names that the task holds, any other
  as its alt text: a Markdown one's references, and a web-app one's
  rendered to HTML `<img>` (`src/lib/descriptionimages.ts`,
  `src/lib/html.ts`, `Attachment.uploadId`).
  A file pasted into a task's reply box, dropped on it or picked with its
  Attach button is attached the same way, at once (`src/lib/pasteattach.svelte.ts`, none
  on an archived task or in a chat), an image named where it was pasted,
  and the thread's Markdown messages show the task's images they name.
  Settings
  (`src/lib/settings.ts`, `SettingsPage.svelte`): `/settings` and
  `/settings/{project}`, a project's defaults in a form
  (`SettingsForm.svelte`: each change saved as it is made (a pick or a tick
  at once, the slots once the field is left; one made during a save sent
  after it, not after a failed save), errors beside their field, who edited
  last and when, a save refused when the row changed since it was read) and
  its ask lane read-only (`AskLaneCard.svelte`), and the API tokens for
  native clients (`apitokens.ts`, `ApiTokensCard.svelte`,
  `MintTokenForm.svelte`: minted with a name and an expiry, shown once,
  as text and as a QR code for the iOS client to scan
  (`TokenQr.svelte`, `src/lib/qr.ts`),
  listed with their state and last use, revoked after a confirmation),
  and the sidebar's choice to hide the archived projects from its project
  list, the one on screen excepted (`SidebarPrefsCard.svelte`,
  `src/lib/sidebarprefs.ts`, kept in `localStorage`,
  `gordon.sidebar.hideArchived`, applied at once);
  `/projects/new` the new-project form (`src/lib/newproject.ts`,
  `NewProjectForm.svelte`), which creates the onboarding task. `/pods` the
  pods page (`src/lib/PodsPage.svelte`, `src/lib/pods.ts`, linked from the
  navigation once `pods` answers something other than `OFF`): the agents'
  namespace's live pods, each described by what it is for, with its phase,
  node, age, readiness, restarts, requests, limits and usage, under the
  namespace's totals, read every few seconds while the tab is visible.
  The image pullers' pods (`kelos-agent-image-puller` and its amd64 twin
  `kelos-agent-image-puller-amd64`) are left out of every figure and list unless
  "Show the image pullers" is ticked (`src/lib/podsfilter.ts`, the choice
  kept in `localStorage`, `gordon.pods.showImagePuller`).
  The cluster triage watcher's pods likewise, unless "Show the cluster
  triage watcher" is ticked (`gordon.pods.showTriageWatcher`).
  A click on a pod column's header sorts the pods by it, a second click
  the other way, by name until the owner picks (`src/lib/podsort.ts`, the
  choice kept in `localStorage`, `gordon.pods.sort`).
  The nodes table sorts the same way, the most pods first until the owner
  picks (`src/lib/nodesort.ts`, `gordon.pods.nodeSort`); both share
  `src/lib/tablesort.ts` and `src/lib/SortButton.svelte`.
  `/builds` the
  builds page (`src/lib/BuildsPage.svelte`, linked from the navigation once
  a `builds` read answers, hidden before that and on a failed read):
  Gordon's image build queues live from the `builds` subscription, read
  with `fetch` (`src/lib/buildsstream.ts`: reconnects with backoff, drops a
  stream silent past 45 s), a card per queue (the running build, the pending
  ones, the recent finished ones) or, with the Queues / List switch (kept in
  `localStorage`, `gordon.builds.view`), one table of every build
  (`BuildsTable.svelte`, `buildslist.ts`: running, then pending, then the
  recent ones newest first; a Node column names the node each build's
  Task ran on, from its stored output's latest scheduled attempt); both
  views show each build's id, the one the CLI and `build(id)` take, as a
  link to `/builds#build-<id>`; the
  builders' health, the snapshot marked
  stale while the page's own stream is lost (no cancel then), the cancel
  of a pending or running build after a confirmation (`cancelBuild` under
  a fresh key, then `cancelBuildOutcome` polled until decided: cancelled,
  already finished, not found, refused or failed; one cancel state for
  both views, `buildcancel.svelte.ts`, so a cancel in flight or its answer
  survives a
  switch of view), and each build's output on demand
  (`BuildOutputPanel.svelte`, `buildoutput.ts`: the `buildOutput` stream and
  its `runEvents` in the run view, read again until it ends). `src/run/` is
  Lucarne's conversation view folded in (its transcript contract types,
  conversation model, Markdown and tool rendering, and its adapters' golden
  files as test fixtures), fed from Gordon's stored run streams
  (`src/run/lib/stored.ts`); each run block switches between it and
  Lucarne's Inspector (`src/run/inspector/`: the run's context, one row per
  event with search, filters and keyboard navigation, and the selected
  event's facts, related events and normalized JSON; no source lines, which
  Gordon does not store, and no link per event).
  The conversation's "Expand all" checkbox opens every item with its whole
  output, input and diff (`src/run/lib/expand.ts`, the choice kept in
  `localStorage`, `gordon.run.expandAll`).
  The thread page ends with
  the reply box (`ReplyBox.svelte`, `composer.ts`: Note and Chat always,
  plus the stage's verb, Revise on a plan proposed or Send to agent on a
  started task; Ctrl+Enter sends Chat, else the verb, and nothing when
  the project has no chat lane and there is no verb; Ctrl+Shift+Enter
  sends the verb) and
  the list of the commands sent (`CommandRow.svelte`, its results alone);
  the commands themselves sit in the header. A stage stepper under the
  title (`StageStepper.svelte`, `stage.ts`: Draft, Plan with the plan's
  `vN`, Run with `Run N · elapsed` while one is live, Review, then Done
  or Won't do, read from the task's status, planning, plan, approval,
  runs and pull requests, nothing stored; a reached Draft or Plan step
  is a button opening, read only, the draft the plan replaced
  (`DraftView.svelte`, `draft.ts`: the approval's original title and
  description, else the task's own) or the approved revision's tab)
  carries the next step's
  actions (`stageactions.ts`): Plan this task (disabled with its reason
  for an ops task or a project without an ask lane) and Skip to Run at
  Draft; Approve & run and Keep for later beside it (both disabled,
  with their reason, on an older revision shown or while a Revise sent
  is not yet reflected), and in More Compare
  vN-1 ↔ vN (`PlanCompare.svelte`, `plancompare.ts`: the revision
  shown beside the one before it, field by field; disabled, with its
  reason, for a first revision), Run without the plan and
  Discard plan (`cancelPlanning`) at Plan; Live log and Stop run
  (`cancelTask`) at Run; the pull request links at Review; Run again
  at Run and Review for a task back in the backlog after a run; restart,
  re-review, merge and auto merge, where they apply (`rowCommands`), in
  More. Skip to Run and Run without the plan open the run settings
  (`RunSettingsPanel.svelte`, `runsettings.ts`: kind, agent, effort,
  cores, memory, account, Local and Auto merge; effort and Local
  read-only on an existing task, which no command changes), whose Start
  sends each changed setting (`setMode`, `setAgent`, `setResources`,
  `setAccount`, `mergeWhenGreen`) changed from the settings the panel
  opened with, each stored before the next, then `startTask`, which is
  not sent once a setting was not stored; Edit next run opens them on a
  started task. The Task ▾
  menu (`TaskMenu.svelte`) holds Move to project… (`moveTargets`),
  Relate a task… (the header's picker), both closes and Delete; a
  command hard to undo asks first. All are sent through
  `commands.ts` and tracked by `outbox.svelte.ts` until the transcript holds
  their entry or their refusal, or `commandOutcome` says from the command's
  row that it was refused or failed; the reply box says what Send to agent
  does on the task (a follow-up on a started task; refused on an archived
  one), and offers none on a task not started or closed, which takes none. Relations are edited in three places, each a `setRelation`
  command and none a second source of truth (`relations.ts`; a relation is
  drawn only once Gordon's rows hold it, a change sent is listed as sending,
  waiting, refused or accepted until then): the header
  (`RelationEditor.svelte`: parent, subtasks, blocked by, blocking and
  related, a remove on each, and a picker in two steps, the task then how it
  relates, `RelationAdder.svelte` over the new-task form's own search,
  `TaskSearch.svelte`), the reply box (typing `#` at the start of a word
  opens the same picker; the relation is sent at once when its kind is
  chosen, whether or not the message is sent, and the text is never read for
  tokens: Escape, a space or a second `#` leaves the `#` as text) and the
  graph page. Any message has *Branch into subtask* (`BranchDialog.svelte`,
  `branch.ts`): the new-task form prefilled with the task's project, the
  message's first line as title, the message quoted as description and the
  task as parent, sent as `createTask` with `branchedFrom`; the message then
  shows the branch as waiting, being created, refused, or linked to the
  subtask, read from the entries Gordon adds to the parent's thread.
- `internal/metrics`, `internal/logging`: Prometheus metrics with fixed
  label sets; JSON logs with redaction.
- `internal/config`, `internal/app`, `cmd/gordon`: Environment
  configuration, the four modes, health, readiness and metrics.

## Checks

```sh
go build ./... && go vet ./... && go test ./...
(cd web && npm ci && npm run check && npm test && npm run build)
```

The Go checks pass without Node: the embedded app is then the
placeholder. `npm run build` writes the app into `internal/web/dist`
(ignored by git but for `.gitkeep`), so a Go build after it embeds the
real app, as the image's does.

The store, worker and service tests need Postgres: they skip without
`GORDON_TEST_DATABASE_URL` (an admin URL that may create databases and
roles). Each test gets a database of its own, copied from a migrated
template database (`gordon_template_` and the first 16 hex digits of a
digest of the embedded migrations, so it is reused across processes and
runs and rebuilt when a migration changes; `internal/store/storetest/template.go`); the
migration tests start from an empty one. `scripts/test-postgres.sh`
starts a throwaway server from `initdb`/`pg_ctl` on `PATH` (or `PG_BIN`),
UTF-8 like the shared Postgres, without fsync and in `/dev/shm` when it
has room, and runs the checks against it with a 30-minute `go test
-timeout` (a `-timeout` argument overrides it).
`internal/dispatch/testdata` holds a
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

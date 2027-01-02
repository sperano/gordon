# Deployment contract

What a deployment of Gordon (Hollingsworth `helm/gordon`) must
provide. One image (`Dockerfile`), one binary, four modes chosen by the
first argument. Nothing here is deployed by this repository.

## Modes and identities

| Mode | Runs as | Database role | Secrets | Kubernetes rights |
|---|---|---|---|---|
| `gordon migrate` | Job or init container, before each rollout | schema owner (DDL) | owner URL | none |
| `gordon mcp-token <identity>` | the owner's shell (or `kubectl exec` into the worker), once per key, to fill the identity's Secret, a workstation agent's MCP configuration or a project's ask Session credential Secret (`session-<project>`); see "Cluster triage identity", "Workstation agents" and "Ask Session credential" | none (no database) | the MCP signing key | none |
| `gordon receiver` | Deployment behind the webhook ingress | receiver: see "Database rights" below | receiver URL, webhook keys, the routing file (the `/v2/` owner and settings checks) | none (no ServiceAccount token: `automountServiceAccountToken: false`) |
| `gordon worker` | Deployment, no ingress (the agent MCP listener, when on, is reached in-cluster) | worker: see "Database rights" below | worker URL, the GitHub App's keys, the ntfy token, the VAPID private key when Web Push is on (`GORDON_WEB_PUSH_KEY_FILE`, see "Web Push"), the MCP signing key, the BuildKit client certificate when the probes are on (`GORDON_BUILDKIT_CERT_DIR`, see "Builder probes") | `get`, `list`, `create` and `delete` (cancel commands, superseded reviews, image build Tasks, a restart's failed Task) on `kelos.dev` `tasks` in `kelos-agents`; once a project has an `ask_session` or the routing file has a `global_session` (see "Ask lane"), also `get` and `patch` on `kelos.dev` `sessions` and `get` and `create` on `pods/exec` there; once `global_session` has `templates` (see "Global conversation"), also `create` and `delete` on `kelos.dev` `sessions` and `get` on `persistentvolumeclaims` there (`delete`, `get` and `patch` can be scoped to the global Session with `resourceNames`, and the claim's `get` to `workspace-<name>-0`; `create` cannot be name-scoped); once a project's ask or fan-out Session has `on_demand` (see "Ask lane"), also `create` on `kelos.dev` `sessions`, `get` on `persistentvolumeclaims` (scopable to each Session's `workspace-<name>-0`) and `get` on the `ask-session-templates` `configmaps` (by `resourceNames`) there; to restart the chats' Sessions (see "Restarting a chat's Session"), also `get` and `delete` on `pods` there, scopable with `resourceNames` to each chat Session's pod `<name>-0` (without them a restart records its refusal); with `GORDON_RUN_EVENTS=on` (see "Run events"), also `get` on `batch` `jobs`, `get` and `list` on `pods` and `get` on `pods/log` there; nothing else (no Secrets, no other pod access) |
| `gordon web` | Deployment behind the owner's ingress and its forward auth (the API answers only the owner the forward auth names; see "Web API"), and, with `GORDON_API_LISTEN_ADDR`, a second route without forward auth to its token listener alone (see "API tokens") | web (only with `GORDON_DATABASE_URL_FILE`): see "Database rights" below | its database URL, when the API is on; with `GORDON_ACCOUNT_USAGE_DIR`, the subscription accounts' tokens (read only, to ask their providers for their usage) | none (`automountServiceAccountToken: false`), unless `GORDON_PODS_NAMESPACE` is set: then its ServiceAccount token, with `list` on `pods` and `pods.metrics.k8s.io` in that namespace alone (see "Pods") |

### Database rights

Each role's rights, one item per clause (and per table in a long list),
so that two changes granting different tables edit different lines.

`gordon receiver`, as receiver:

- `INSERT` on `inbox`
- `SELECT (id, delivery_key)` on `inbox`
- `SELECT` on `schema_migrations` and `schema_migrations_v2`
- `SELECT` and `UPDATE` of a project's defaults, display `color` and
  `updated_by` (never `project`, `created_at`, `default_cores` or
  `default_memory`) on `project_settings`
- `SELECT` and `UPDATE` of `auto_merge`, `accounts`, `updated_at` and
  `updated_by` (never `id`, `default_cores` or `default_memory`) on
  `global_settings` (`/v2/settings`)
- `UPDATE` of `default_agent`, `chat_agent` and `plan_agent` on
  `global_settings`, and of `chat_agent` and `plan_agent` on
  `project_settings` (the default agents, see "Default agents")
- `SELECT` of `id` and
  the status fields (`project`,
  `title`, `status`, `mode`, `agent`, `effort`, `flag_local`,
  `flag_manual_steps`, `flag_fix_suggestions`, `origin`) on `tasks` (the
  `/v2/` transcript, status and commands)
- `SELECT` on `transcript_entries` (the `/v2/` transcript)
- `SELECT` on `global_chat_entries` (until a later migration drops it)
- `SELECT` on `plan_revisions` and `task_plans` (the `/v2/` plan read:
  "Plan revisions")
- `SELECT` on `task_planning` (the `/v2/` plan read's planning:
  "Planning requests")
- a `/v2/` command is an `inbox` row of source `command`

`gordon worker`, as worker:

- `SELECT, INSERT` on:
  - `decisions`
  - `requests`
  - `runs`
  - `actions`
  - `run_completions`
  - `doing_entries`
  - `tasks`
  - `task_relations`
  - `project_settings` (the seed; `UPDATE` of `default_mode` and
    `updated_at` only, granted though no worker statement uses it)
  - `task_pull_requests`
  - `pull_request_merges` (a merged agent pull request's merge commit)
  - `transcript_entries` (never updated: the transcript triggers on `runs`,
    `tasks` and `task_relations` insert as the worker too)
  - `global_chat_entries` (an older pod's global conversation entries,
    never updated, which a trigger copies to the global chat task's
    transcript; this version writes none itself: a trigger on
    `transcript_entries`, as the schema owner, mirrors the global chat's
    owner messages and replies there for older pods' recovery and reads)
  - `notice_posts`
  - `ntfy_sends` (an ntfy send's reservation, then its `outcome` and
    `updated_at` updated, never its task, head or attempt; nothing deleted)
  - `web_push_sends` (a web push send's reservation, then its `outcome`
    and `updated_at` updated, never its notification, subscription or
    attempt; its rows go with their subscription: "Web Push")
  - `github_rate_limits` (the GitHub App installation's rate limits, for the
    web header: each resource's latest reading replaces its `limit`,
    `remaining`, `used`, `resets_at` and `read_at`, never its `resource`;
    nothing deleted)
  - `github_rate_limit_readings` (their history, for the MCP server's
    `github_rate_limits`: each reading inserted, never updated, and `DELETE`
    of a resource's readings older than `store.GitHubRateLimitRetention`
    before a new one)
  - `pull_request_files` (an agent pull request's state and changed files;
    every column but its key updated)
  - `sibling_trial_merges` and `sibling_branch_updates` (a sibling pull
    request's trial merges and branch updates: inserted once, never
    updated or deleted)
  - `sibling_resolutions` (a sibling pull request's speculative conflict
    resolutions: inserted once, then `outcome` and `settled_at` set once;
    nothing deleted)
  - `pull_request_drafts` (Gordon's record of a pull request it converted to
    a draft: `UPDATE` of `drafted_at` only, and `DELETE`)
  - `agent_subtasks` and `subtask_wakes` (an agent's subtasks and its wake
    requests: "Agent subtasks"; a proposal's `mode`
    (granted though no worker statement updates it),
    `state`, `subtask`, `decided_by`, `decided_at` and `failure`, a wake's
    `state`, `members`,
    `requests`, `results`, `updated_at`, `fired_at` and `tried_at` updated
    (a task's status write cancels its wake through a trigger, as the
    worker), never their parent, key or blockers, nothing deleted)
  - `task_labels` (a task's labels: `UPDATE` of `created_by` only, when a
    trusted add takes over an untrusted label, and `DELETE`)
  - `image_builds` (the image build queue: "Image build queue"; `UPDATE` of
    a build's queue state, Task and outcome, never its `id`, `image`,
    `environment`, `artifact`, `kind`, `requested_by`, `source` or
    `created_at`; nothing deleted)
  - `builder_probes` (the BuildKit builders' latest probes: "Builder
    probes"; `UPDATE` of every column but `platform`, and `DELETE` of the
    platforms no longer probed)
  - `ask_drafts` (an ask's reply while its turn streams: "Ask lane";
    `UPDATE` of `body` and `updated_at` only, and `DELETE` with the
    reply's record or the ask's or chat's dead-letter)
  - `ask_deliveries` (the asks delivered to their Session, whose tokens
    are accepted: "Ask token"; `UPDATE` of `answered_at` only, with the
    reply's record, and `DELETE` with the ask's dead-letter and of the
    rows answered past `store.AskUploadGrace` by the reconciliation)
  - `ask_deliveries` settled by the reconciliation (`UPDATE` of
    `answered_at` for a row whose reply's transcript entry an older pod
    recorded, `DELETE` of a row whose ask an older pod dead-lettered)
  - `worker_leases` (the image build scheduler's lease: `UPDATE` of
    `owner`, `token` and `lease_until`, never its `name`; nothing deleted)
  - `alert_firings` (each Alertmanager firing once: "Alert triage";
    `UPDATE` of `resolved_at` only; `DELETE` of the firings resolved
    more than `store.AlertFiringRetention`, 30 days, ago, by the alert
    pass)
  - `alert_causes` (each alert cause's counts, pending events, queue and
    cooldown: `UPDATE` of every column but `key` and `first_seen_at`;
    nothing deleted)
  - `alert_batches` (each triage batch: `UPDATE` of `task_id`, in the
    transaction that inserts it, and of `settled_at`, by the alert pass,
    only; nothing deleted)
  - `global_session` (the global chat's Session: "Global conversation";
    `UPDATE` of `running_template`, `running_revision`, `running_uid` and
    `running_at` only, never the owner's choice; nothing deleted)
  - `plan_revisions` (a task's plan revisions, an ask's `propose_plan`:
    "Plan revisions"; never updated or deleted, which a trigger refuses
    even to the schema owner)
  - `task_plans` (a planned task's head: `UPDATE` of its `latest`
    revision, its approval (`approved_revision`, `approved_by`,
    `approved_at`, `resolved`), the original idea its `apply-plan` keeps
    (`original_title`, `original_description`, `original_format`,
    `applied_at`), its last keep for later (`kept_revision`, `kept_by`,
    `kept_at`) and `updated_at`, never `task_id`; nothing deleted)
  - `task_planning` (a task's latest planning request: "Planning
    requests"; `UPDATE` of `request`, `state`, `base_revision`, `reason`,
    `requested_at`, `updated_at`, `handed`, `run_name`, `text` and
    `move_action`, never `task_id`; nothing deleted)

  and `UPDATE` of their mutable columns only (a request's outcome and
  `executed`, a run's state, rerun fields, built Task and observed Task
  (`task_exists`, `task_uid`, `phase`, `observed_at`), an action's queue
  columns, a task's Doing state (`entry`, `in_doing`, `updated_at`; no
  decision writes it), a task row's fields (never `id` or `created_at`), a notice record's
  comment and attempt (never its `key` or `target`); nothing on `decisions`
  and `run_completions`; `internal/store/grants.go` lists the exact columns)
- `UPDATE` of `description_format`, `description_edited_at` and
  `description_edited_by` on `tasks` (an ask's `edit_description`, as
  `editDescription`: "Ask token")
- `UPDATE` of `priority` on `tasks` (an agent's `edit_task`, the
  `edit-task` action: "Task commands")
- on `inbox` `SELECT`, `UPDATE` of its queue columns and `body`, and
  `INSERT` of its own synthetic deliveries (requeues, the GitHub
  reconciliations, its own start commands, its alert batches and agent
  commands: `source, delivery_key, request_key, kind, scope, headers,
  body`, never `body_digest`; and the agent commands its MCP server
  accepts; a row policy refuses any row but `source` `task`, `github`,
  `command` or `alertmanager` with the `X-Gordon-Synthetic` header, or `command` with the
  `X-Gordon-Agent-Command` header and without the synthetic one or the
  `X-Gordon-Ask-Command` header, whose
  body's command is an agent command on a task (kind `command/task`) or,
  under an `mcp-` key, the cluster triage's `create-task` on a project (kind
  `command/project`): never the owner's `approve-subtasks` or
  `reject-subtasks`, nor Gordon's own `wake`;
  and, with both the `X-Gordon-Agent-Command` and the
  `X-Gordon-Ask-Command` header, without the synthetic one or a `chain`,
  under an `mcp-ask-` key on a task (kind `command/task`), one of the
  owner's commands an ask sends for the owner (`event.AskOwnerCommands`;
  "Ask token"), a workstation agent's lifecycle command and a run's
  `start_task` among them; an agent row without the ask header carries none of them;
  and `image-build` with the `X-Gordon-Ask-Image-Build` header, without
  the synthetic or the agent command one, keyed `image-build/body/...`:
  an ask's `submit_image_build`, "Ask image builds")
- `SELECT, INSERT, DELETE` on `run_streams`, `run_attempts` and `run_events`
  (the run events: "Run events") with `UPDATE` of a stream's position,
  state, counts and lease and of an attempt's `body` only (never a stream's
  `task_uid`, `run_name`, `task_key` or `created_at`, nor an event)
- `SELECT, INSERT, DELETE` on `agent_sessions` with `UPDATE` of a session's
  file (`session_id`, `body`, `bytes`, `sha256`, `updated_at`) only (never
  its `task_uid`, `task_key`, `run_name`, `origin` or `created_at`; "Agent
  session store")
- `SELECT, INSERT` on `run_deliveries` (the messages delivered into a live
  run, never updated or deleted; "Messages into a live run")
- `SELECT, INSERT` on `uploads` and `upload_chunks` and `SELECT, INSERT` on
  `task_attachments` and `task_attachment_chunks` (a new task's uploads,
  copied into its attachments; the attachments an agent's new task
  copies (`copy_attachments`); the MCP server's
  `list_attachments` and `get_attachment`;
  `attach_image`'s image, stored and copied into its task's attachments;
  nothing updated or deleted)
- `SELECT` on `tags` and `task_tags` (a task's tags, which the MCP
  server's task search reads with the task; nothing written)
- `SELECT` on `task_status_changes` (every task's status changes, which
  the usage report reads: "Usage report"; written only by the
  `SECURITY DEFINER` triggers on `tasks`, never by a role)
- `SELECT (id, task_id, kind, read_at)` on `notifications` (the
  notification a web push sends, and whether it was read first; nothing
  written)
- `EXECUTE` on the `SECURITY DEFINER` function
  `ask_answer_notification(bigint)` (v2 migration
  `202612270546_ask_answer_notification.sql`): an ask's answer's
  notification, inserted as the schema owner
- `SELECT, DELETE` on `push_subscriptions` (the browsers a web push
  goes to, and one its push service answers gone; never inserted or
  updated: "Web Push")
- `SELECT, DELETE` on `page_views` (the web app's daily page views:
  `usage_report` reads them and the reconcile deletes the days past
  `pageview.RetentionDays`; never inserted or updated: "Usage report")
- `SELECT, INSERT, DELETE` on `unfinished_check_runs` (the check runs a
  readiness read found unfinished on a pull request's head: each read
  replaces the pull request's rows, and the reconcile prunes the rows not
  read within `store.CheckReadFreshness`; nothing updated)
- `DELETE` on `task_relations` (a relation a set-relation removes) and
  `post_merge_steps` (declared steps a new declaration replaces), besides
  the `run_streams`, `run_attempts`, `run_events`, `agent_sessions`,
  `pull_request_drafts`, `github_rate_limit_readings`, `task_labels`,
  `unfinished_check_runs`, `alert_firings`, `ask_drafts` and
  `ask_deliveries` deletes above, and on no other table
- no DDL
- a role distinct from the receiver's (`migrate` refuses one role for both)

`gordon web`, as web (only with `GORDON_DATABASE_URL_FILE`):

- `SELECT` on:
  - `schema_migrations` and `schema_migrations_v2`
  - `global_settings` (a new task's auto-merge default, the cores and
    memory defaults, the settings page)
  - `tasks`
  - `task_relations`
  - `task_pull_requests`
  - `pull_request_merges` (a task's merge commits, matched to the image
    builds: `Task.builds`)
  - `pull_request_files`
  - `transcript_entries`
  - `global_chat_entries` (the global conversation)
  - `project_settings` (a new task's defaults, the slots and the settings
    page)
  - `agent_subtasks` and `subtask_wakes` (a parent's proposals and wake on
    its page and the graph page, and a subtask's own proposal on its page)
  - `run_streams`
  - `run_attempts`
  - `run_events`
  - `image_builds` (the image build queue: the Builds page, `build`,
    `Task.builds` and the pods page's build pods)
  - `builder_probes` (the builders' latest probes: the Builds page)
  - `ask_drafts` (the asks' replies still streaming: the task's event
    stream)
  - `task_attachments` and `task_attachment_chunks`
  - `github_rate_limits` (the GitHub App's rate limits the worker read:
    `githubRateLimits`)
  - `plan_revisions` and `task_plans` (a task's plan: `Task.plan`,
    `planRevisions`, `planApproval`)
  - `task_planning` (a task's planning activity: `Task.planning`)

  and `SELECT` of `name`, `family`, `project`, `identity`, `state`, `phase`,
  `generation`, `created_at`, `updated_at` and `inbox_id` on `runs`,
  with its `account` (generated from the run's profile: `Run.account`;
  never the profile itself), and of
  `credential`, `phase`, `completed_at`, `recorded_at` and `results` on
  `run_completions` (the accounts' limits: `accountLimits`) with its `name`,
  `inbox_id`, `task_uid`, `message`, `response`, `started_at` and `head_sha`
  (how a task's run ended: `Run.end`; never its family, project or the run's
  profile)
- `INSERT` of `source`, `delivery_key`, `request_key`, `kind`, `scope`,
  `headers` and `body` on `inbox` and `SELECT` of its `id`, `delivery_key`,
  `state` and `last_error` (how far a command it stored got:
  `commandOutcome`, `createTaskOutcome`; never its body or headers) of its
  own command rows only (a row policy hides every webhook, synthetic and
  agent row from it), a row policy admitting only the web app's commands,
  the owner's commands and `create-task`, never an agent's (see "Web API")
- `UPDATE` of a project's defaults and `updated_by` on `project_settings`
  (the receiver's columns: the settings page; never `project` or
  `created_at`, no insert or delete)
- `UPDATE` of `auto_merge`, `accounts`, `updated_at` and `updated_by` on
  `global_settings` (the settings page's global settings,
  `updateGlobalSettings`; never `id`, no insert or delete)
- `UPDATE` of `default_agent`, `chat_agent` and `plan_agent` on
  `global_settings`, and of `chat_agent` and `plan_agent` on
  `project_settings` (the settings page's default agents)
- `UPDATE` of `default_cores` and `default_memory` on `project_settings`
  and `global_settings` (the settings page's cores and memory defaults,
  which only the web app edits: it alone knows the configured choices)
- `SELECT` on `global_session` and `UPDATE` of its `template`,
  `revision`, `updated_at` and `updated_by` (the owner's choice of the
  global chat's Session template, `setGlobalChatTemplate`; never what the
  worker saw running, no insert or delete)
- `UPDATE` of `description`, `description_format`, `description_edited_at`,
  `description_edited_by` and `updated_at` on `tasks` (the description
  editor, `editDescription`; its transcript entry is written by a `SECURITY
  DEFINER` trigger, never by the role, which inserts no transcript entry)
- `UPDATE` of `title`, `title_edited_at`, `title_edited_by` and `updated_at`
  on `tasks` (the title editor, `editTitle`; its transcript entry is
  written by a `SECURITY DEFINER` trigger, as the description editor's)
- `SELECT` on `api_tokens`, `INSERT` of its `owner`, `name`, `token_hash`
  and `expires_at` and `UPDATE` of its `last_used_at` and `revoked_at` (no
  delete; no other role may touch the table)
- `SELECT, INSERT` on `uploads` and `upload_chunks` (the files attached in
  the web app, `POST /api/uploads`; no update or delete) and `INSERT` of
  `upload_id`, `task_id`, `file_name`, `content_type`, `size`, `created_at`,
  `author`, `bytes` and `sha256` on `task_attachments` and of `attachment_id`, `n` and `data` on
  `task_attachment_chunks` (an upload copied into an existing task's
  attachments, `attachUploads`; no update or delete)
- `SELECT` on `project_marks`, `INSERT` of its `project`, `favorite`,
  `archived` and `updated_by` and `UPDATE` of its `favorite`, `archived`,
  `updated_at` and `updated_by` (the owner's project marks; no delete; no
  other role may touch the table)
- `EXECUTE` on the `SECURITY DEFINER` function `project_chat_task(text)`
  (v2 migration `202612212247_project_chat_task.sql`): a project's chat
  task, inserted on its first open (`openProjectChat`); the role still
  inserts no task, and no other role may call it
- `UPDATE` of `snoozed_until` and `snoozed_for_blockers` on `tasks` (the
  owner's snooze) and of `priority` and `updated_at` (the owner's priority,
  `setPriority`), no other column
- `DELETE` on `tags` and `SELECT`, `INSERT` and `UPDATE` of its `name`
  and `color`; `DELETE` on `task_tags` and `SELECT` and `INSERT` of its
  `task_id` and `tag` (the owner's tags, `setTags`, `updateTag`,
  `deleteTag`; only `setTags` also updates the task's `updated_at`; the
  worker only reads those columns, never `created_at`; the receiver
  never touches the tables)
- `SELECT` on `notifications` and `UPDATE` of its `read_at` (the owner's
  notifications, inserted by a trigger on `tasks` as the schema owner; no
  insert or delete; the worker reads the columns a web push needs)
- `SELECT` on `push_subscriptions`, `INSERT` of its `endpoint`, `p256dh`
  and `auth`, `UPDATE` of its `p256dh`, `auth` and `updated_at`, and
  `DELETE` (a browser subscribing to the notifications from the bell,
  renewing its keys or leaving: "Web Push")
- `SELECT` and `INSERT` of `page_views`' `route`, `day` and `views`, and
  `UPDATE` of its `views` (a page view counted, `recordPageView`; no
  delete: "Usage report")
- `SELECT` on `chat_reads`, `INSERT` of its `task_id` and `read_through`
  and `UPDATE` of its `read_through` and `read_at` (how far the owner read
  each chat, `markChatRead`; no delete; no other role may touch the table)
- nothing else (no stored body, no other write)
- a role distinct from the receiver's and the worker's

`gordon migrate` grants the receiver, worker and web roles (`GORDON_RECEIVER_ROLE`,
`GORDON_WORKER_ROLE`, `GORDON_WEB_ROLE`) at every run, revoking first every right a role holds on Gordon's tables, so a role moved
from one mode to the other keeps nothing of the old one. A new table or receiver column is
granted only once `internal/store/grants.go` lists it: change that list in
the release that adds the migration. The roles themselves (logins and passwords) are
provisioned outside Gordon (shared Postgres, `tofu/kelos`). Migrations run
under an advisory lock, each in its own transaction with its version row,
on two tracks: v1 (`schema_migrations`), then the `/v2/` API's
(`schema_migrations_v2`). Each track starts with a frozen numbered
sequence (v1 `0001`..`0010`, v2 `0001`..`0048`); every later migration is
keyed by the UTC minute it was written (`YYYYMMDDHHMM_<name>.sql`). A
version table records each applied migration by file name (`name`, added
and filled in for the numbered rows by the first migrator that knows it)
and its `version` stays a sequence: a stamped migration takes the next
one, in the order production applies it, so a migration merged after a
later-keyed one is applied too. Concurrent or interrupted runs are safe,
and an already migrated database is a no-op. The v1 migration
`202612170134_gordon_names` renames in place what Gordon still stored
under Vikunja's names: every `vikunja-<name>` family of `runs` (column
and identity), `actions` and `run_completions` becomes `task-<name>`, and
an inbox task update not done yet moves from source `vikunja` (kind
`vikunja/task.updated`) to source `task` with its new keys; finished
inbox rows and `decisions` keep what they recorded. During that rollout
a worker of the previous release has its task updates refused by the
worker's row policy (its decision is retried by the new worker) and
writes its lifecycle actions under their old family names, which nothing
reads by family. The v1 migration `202612170230_task_provider` renames
the task provider's action targets in place: `vikunja/task/<id>`,
`vikunja/project/<id>` and `vikunja/comment/<id>` become `task/<id>`,
`task/project/<id>` and `task/comment/<id>` in `actions` (target, key
and `after_key`, finished rows included) and `notice_posts` (key and
target), and the v2 migration `202612170230_task_provider_transcript`
renames the transcript's notice entries keyed by such an action; a
decision repeated after the rename finds the action and the notice it
already wrote. Triggers rename the old form a worker of the previous
release still inserts during that rollout; that worker defers the task
provider's actions (no provider it knows), and its dead-letter of a
`cancel-run`, `retract-run`, `set-fix-suggestions` or `set-resources` it
cannot parse is refused, so the action is retried once its lease expires.
Migrations are additive; readiness requires every migration the binary embeds to be applied and
accepts more (a track's reported version is its highest when all are, how
many are otherwise), so the old pods, which read the highest version,
keep serving during a rollout.

After the migrations, still under their lock, every `gordon migrate` run
makes sure the task search's trigram index (`tasks_search_trgm`, a GIN
index on `tasks.search_text`) exists: it runs `CREATE EXTENSION IF NOT
EXISTS pg_trgm` (`pg_trgm` is a trusted extension, which a role may
create only with `CREATE` on the database: the schema owner, granted
only `CONNECT, TEMPORARY` on it, is refused, and the run goes on), then
builds the index when the extension is installed and the index missing
(giving up after 500 ms waiting for its lock on `tasks`, which fails the
run: the next one retries). Without the extension the run logs `task
search unindexed` at warning level and search scans the stored text. To
index it, have the database's owner (the provisioner) run `CREATE
EXTENSION IF NOT EXISTS pg_trgm` in Gordon's database once; the next
migrate run adds the index.

The receiver never holds an API token and the worker never holds a webhook
key: the receiver verifies each signature before storing the delivery, and
the worker decides only stored (verified) rows.

## Environment

Secrets are always files (mounted Secrets), named by a `*_FILE` variable.

Every mode:

| Variable | Default | |
|---|---|---|
| `GORDON_DATABASE_URL_FILE` | required (optional for `web`: without it the web API is off) | Postgres URL of the mode's role. Gordon's sessions run with `jit` off (its short reads are estimated far past `jit_above_cost`, and compiling cost the board about a second) unless the URL sets it, as `?jit=on` |
| `GORDON_ADMIN_ADDR` | `:9090` | `receiver`, `worker` and `web` only (`migrate` serves nothing): `/healthz`, `/readyz`, `/metrics` and the same under `/v1/` (same handlers; not exposed by the ingress) |
| `GORDON_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

`migrate`: `GORDON_RECEIVER_ROLE`, `GORDON_WORKER_ROLE`, `GORDON_WEB_ROLE` (optional; empty grants nothing; any two equal are refused).

`web` serves the web app embedded in the image (`internal/web`):

| Variable | Default | |
|---|---|---|
| `GORDON_LISTEN_ADDR` | `:8080` | `GET`/`HEAD` of the app: its files, and the entry page for every client-side route; any other method 405. `/api/`: the web API (see "Web API"). `/.well-known/apple-app-site-association`: see "iOS universal links" |
| `GORDON_SHUTDOWN_GRACE` | `25s` | in-flight requests on SIGTERM (an open event stream is cut when it ends; the browser reconnects) |
| `GORDON_WEB_SLOW_REQUEST` | `1s` | a request (an event stream aside) that takes at least this long is logged at `warn`: `slow web request` with its `route` (as `gordon_web_request_duration_seconds`'s), `method`, `status`, `duration` (nanoseconds) and, for GraphQL, the `operation` its query names (`(anonymous)` without a name; none when the query did not parse). A positive duration; refused at start otherwise |
| `GORDON_DATABASE_URL_FILE` | unset | the web role's URL: turns the web API on. Without it every `/api/` request answers 503 `{"error":"API not configured"}`. The mode starts whether the database answers or not; until it does, the API answers `database unavailable` |
| `GORDON_PODS_NAMESPACE` | unset (off) | web mode: the namespace whose live pods the pods page lists (the agents', `kelos-agents`; see "Pods"), read through `GORDON_KELOS_API_URL`, `GORDON_KELOS_TOKEN_FILE` and `GORDON_KELOS_CA_FILE` (in-cluster by default). Needs `GORDON_DATABASE_URL_FILE` (refused at start otherwise). Unset, `pods` answers status `OFF` and the page hides its link |
| `GORDON_DISPATCH_CONFIG_FILE` | unset | the worker's dispatch file (mount the same one), checked by its own validation (its choices among them), not by the worker's step and wake checks against the routing file: its `core_choices` and `memory_choices` (or their former names) are the cores and memory choices `newTaskOptions`, `Task.coreChoices` and `Task.memoryChoices` list (see "Cores and memory choices"). Needs `GORDON_DATABASE_URL_FILE` (refused at start otherwise). Unset, they list no choice |
| `GORDON_ROUTING_CONFIG_FILE` | — | required with `GORDON_DATABASE_URL_FILE`: its `policy.owner` (refused when empty, like any file the worker would refuse for a missing key: `profile.ValidateRequired`) is the one user the API answers, and its `projects` are the projects `createTask` may name, with their ask sessions, and its agents and their efforts the ones a new task may take (the worker's file: the router decides each `create-task` against its own copy, so mount the same one) |
| `GORDON_API_LISTEN_ADDR` | unset (off) | the token listener, for example `:8083`: the web API alone (`/api/graphql`, `/api/tasks/{id}/events`, and `/.well-known/apple-app-site-association`, see "iOS universal links"; no page of the app, 404), for native clients authenticated by an API token only, never by `X-authentik-*` (see "API tokens"). Needs `GORDON_DATABASE_URL_FILE`, and an address other than `GORDON_LISTEN_ADDR` and `GORDON_ADMIN_ADDR` (refused at start otherwise). Unset, there is no such listener and the settings page mints no token |
| `GORDON_API_TRUSTED_PROXIES` | empty | comma-separated addresses or CIDRs of the gateway's proxies in front of the token listener, as `GORDON_TRUSTED_PROXIES` for the receiver: a failed authentication from one is charged to the nearest untrusted `X-Forwarded-For` address. Empty behind a gateway, every client shares the gateway's failure budget: the web mode then logs a warning at start (and starts: a listener reached directly needs none) |
| `GORDON_ACCOUNT_USAGE_DIR` | unset (off) | only with `GORDON_DATABASE_URL_FILE` (refused at start otherwise): the directory holding the subscription accounts' tokens, one sub-directory per credential Secret named as the routing file's runners name it, holding the Secret's key: `claude-oauth/CLAUDE_CODE_OAUTH_TOKEN`, `codex-oauth/CODEX_AUTH_JSON` (a projected volume of those Secrets, mounted read-only without `subPath` so a rotation or `just kelos-claude-use` reaches the files), and, optionally, each account's own copy beside its credential, `<credential>-<account>/<key>` (`claude-oauth-primary/CLAUDE_CODE_OAUTH_TOKEN`, `claude-oauth-secondary/CLAUDE_CODE_OAUTH_TOKEN`; an optional Secret's directory may be empty). The header names the account in use (`Claude · primary (1)`) when exactly one copy holds the credential's token, comparing their hashes; with no copy, or several, it names none. The header then shows each account's share used of its 5 h and weekly windows: a Claude token makes a one-token Messages request to `api.anthropic.com` and reads its rate-limit headers, a Codex login reads `chatgpt.com/backend-api/wham/usage` with its access token (never refreshed). With accounts listed in a runner (see "Subscription accounts"), the header shows each account's Secret, `<dir>/claude-oauth-primary/CLAUDE_CODE_OAUTH_TOKEN` and so on, named by the routing file (`Claude · primary (1) · default`), not the runner's `credential_secret`. An account without its file has no usage. The web pod then needs egress to both hosts on 443. Unset, no provider is asked and the web mode holds no token |
| `GORDON_ACCOUNT_USAGE_EVERY` | `5m` | with `GORDON_ACCOUNT_USAGE_DIR`: how long a reading of an account (a failed one included) is reused before its provider is asked again; a changed token is asked at once |
| `GORDON_WEB_PUSH_PUBLIC_KEY_FILE` | unset (off) | only with `GORDON_DATABASE_URL_FILE` (refused at start otherwise): the public half of the worker's VAPID key, a PEM `PUBLIC KEY`, which browsers subscribe with (see "Web Push"). Unset, the bell offers no push and `subscribeWebPush` is refused |
| `GORDON_ONBOARD_PROJECT` | unset | only with `GORDON_DATABASE_URL_FILE`: the routing-file project whose agents onboard a repository (the deployment repository's). It turns the new-project form on: the form's onboarding task is created there. Refused at start when it is not one of the routing file's projects; unset, the form says it is off and `onboardProject` is refused |

Removed web settings: `GORDON_FONDERIE_URL` and
`GORDON_FONDERIE_TOKEN_FILE` (the web mode reads Gordon's own image
builds, see "Builds"). A deployment may
still set them: they are ignored (the token file is not opened) and
logged at start (`ignoring removed settings`, `config.RemovedWebVars`).

It holds no token or key (but the subscription accounts' with
`GORDON_ACCOUNT_USAGE_DIR`), and the app itself authenticates nobody: put it
behind the ingress's forward auth (the token listener, when on, is the
one exception: see "API tokens"). Its readiness does not depend on the
database (the app loads without it; the API answers 503 meanwhile), but
the mode does not start when the database does not answer at start. Every app
answer carries a Content Security Policy allowing the app's own origin by
default, with `img-src` additionally allowing data URLs and
`https://assets.spe.quebec` (`default-src 'self'`, `frame-ancestors 'none'`),
`X-Content-Type-Options: nosniff` and
`Referrer-Policy: same-origin`.

`receiver`:

| Variable | Default | |
|---|---|---|
| `GORDON_LISTEN_ADDR` | `:8080` | `POST /webhook/{github,image-build,alertmanager}` and its versioned alias `POST /v1/webhook/{github,image-build,alertmanager}` (same handler; senders still configured with the unversioned URL keep working). `vikunja` is an unknown source there (404). Not `/v2/` (404 here) |
| `GORDON_V2_LISTEN_ADDR` | `:8081` | the `/v2/` API tree alone, behind Authentik forward-auth: see "The /v2/ listener". Only the gateway's proxies and Gordon's own pods may reach it (a NetworkPolicy): it trusts `X-authentik-username` |
| `GORDON_GITHUB_KEY_FILE` | — | `X-Hub-Signature-256` key (GitHub webhook secret) |
| `GORDON_IMAGE_BUILD_KEY_FILE` | — | `X-Kelos-Signature-256` dispatch key |
| `GORDON_ALERTMANAGER_TOKEN_FILE` | — | Alertmanager's bearer token (`Authorization: Bearer <token>`, its receiver's `http_config.authorization.credentials_file`), compared rather than an HMAC: see "Alert triage" |
| `GORDON_MAX_IN_FLIGHT` | `32` | requests read and stored at once; one client gets a quarter. A client is an IPv4 address or an IPv6 /64 |
| `GORDON_MAX_IN_FLIGHT_BYTES` | `67108864` (64 MiB) | sum of the declared body lengths read and stored at once, at least the largest body cap (25 MiB, GitHub's); a request waits for its declared length under the deadline (503 `busy` past it). One client (an IPv4 address or IPv6 /64) holds at most a quarter of it, or the largest body cap when that is more (25 MiB at the default). Bodies are buffered as their bytes arrive, so the receiver's memory limit must cover this budget, not `GORDON_MAX_IN_FLIGHT` times the cap |
| `GORDON_TRUSTED_PROXIES` | empty | comma-separated addresses or CIDRs of the webhook ingress proxy only (its pod or Service address, never the whole pod CIDR: any pod in a trusted range can choose its `X-Forwarded-For` and so the client its slots are charged to); a request from one is charged to the nearest untrusted `X-Forwarded-For` address. Required behind a proxy: otherwise every sender shares the proxy's quarter. Keep the receiver reachable from the ingress only (a NetworkPolicy) |
| `GORDON_REQUEST_DEADLINE` | `30s` | whole request: slot wait and body |
| `GORDON_SHUTDOWN_GRACE` | `25s` | in-flight requests on SIGTERM (keep under `terminationGracePeriodSeconds`) |
| `GORDON_ROUTING_CONFIG_FILE` | empty (off) | the worker's routing file; set, it turns on the `/v2/` project settings, task transcript, task status and command routes, for its `policy.owner` alone (refused, like any file missing a key the worker requires: `profile.ValidateRequired`), and settings edits are checked against it. Unset, those routes answer 503 |

At least one key file is required, and each one set must be readable and
non-empty at start; a source without a key refuses every delivery (403
signed, 401 unsigned; for Alertmanager, 403 with a token, 401 without). Key files are re-read per request, so a rotated
Secret applies without a restart. The proxy in front must append the
client address to `X-Forwarded-For` (nginx `$proxy_add_x_forwarded_for`).

Removed receiver settings: `GORDON_V2_TOKEN_FILE` (Authentik
authenticates `/v2/`), `GORDON_VIKUNJA_KEY_FILE` (there is no
Vikunja webhook) and `GORDON_WIKI_COMMENT_KEY_FILE` (there is no
Wiki.js comment source). A deployment may
still set them: they are ignored (their files are not opened) and logged
at start (`ignoring removed settings`, `config.RemovedReceiverVars`).

`worker`:

| Variable | Default | |
|---|---|---|
| `GORDON_WORKER_ID` | hostname | lease owner name (the pod name) |
| `GORDON_GITHUB_API_URL` | `https://api.github.com` | |
| `GORDON_ROUTING_CONFIG_FILE` | — (required) | JSON `profile.Config`, decoded onto an empty configuration: unknown fields refused, and nothing the file omits filled in. Refused at start when it lacks `version`, `runners`, `variants`, `profiles`, `projects` (each with `name`, `workspace`, `repository`), `default_variant`, `review_profile` or `policy` `owner`, `github_owner`, `trigger` or `pull_request_authors`, or names a runner, variant or profile it does not define (`profile.ValidateRequired`). An omitted optional key is off: no `renovate_major_tasks` creates no major-update task, and a project without `auto_assign_variant` assigns no agent |
| `GORDON_WORKER_CONCURRENCY` | `4` | per queue: inbox items decided at once, and separately outbox actions performed at once (up to twice this in flight per process); a slot of the outbox claims the next due action as soon as its own finishes, and the long-running kinds (ask and chat Session messages, the global Session's replacement, Kelos Task submissions) take at most this minus one slot (at least one): while they hold it, a slot claims the quick writes behind them (at `1`, the only slot is theirs, so quick writes wait for it), and one claimed beyond it is deferred under the `long-running` limit for `GORDON_DEFER_DELAY` |
| `GORDON_PROJECT_LIMIT` | `2` | per project or repository (the task's project or the GitHub repository), inbox and outbox together; `0` is unbounded |
| `GORDON_UPSTREAM_LIMITS` | `task=4,github=4` | per provider: reads in flight, and separately outbox actions in flight; each provider at most once. `task` bounds the outbox's task actions (targets `task/<task id>`, `task/project/<id>`), which write Gordon's own rows; `vikunja=<n>`, its former name, is still read as `task=<n>` (both given: `task given twice`). Kelos submissions take the default, 4 |
| `GORDON_LEASE_TTL` | `2m` | must exceed `GORDON_UPSTREAM_TIMEOUT`; an item's fresh-state reads, and each outbox attempt (recovery and write), are cut at half of it, the write then being ambiguous |
| `GORDON_UPSTREAM_TIMEOUT` | `10s` | one upstream request |
| `GORDON_POLL_INTERVAL` | `1s` | idle wait between claims |
| `GORDON_MAX_ATTEMPTS` | `20` | inbox retries and attempted actions; then the row is dead-lettered (`failed`). A deferred action (no executor yet, a full limit, a held branch, a task answered by another run) counts no attempt and stays queued |
| `GORDON_RETRY_BASE`, `GORDON_RETRY_MAX` | `5s`, `10m` | exponential backoff |
| `GORDON_DEFER_DELAY` | `2s` | wait of a row deferred by a full provider or project limit or the outbox's full `long-running` budget; a full Kelos variant limit, a held branch, a task answered by another run or a timed-out admission lock wait waits `GORDON_KELOS_BUSY_DELAY` |
| `GORDON_RECONCILE_INTERVAL` | `30s` | lease expiry, queue gauges, body pruning, agent session pruning (`GORDON_SESSION_RETENTION`), page view pruning (`pageview.RetentionDays`) |
| `GORDON_BODY_RETENTION` | `168h` | stored bodies of finished rows, and the built Tasks (prompts) of finished runs, are dropped after this; keys, decisions, requests and runs stay |
| `GORDON_DEAD_LETTER_RETENTION` | `168h` | a dead-lettered action counts in `gordon_queue_depth{queue="actions",state="failed"}` (and its oldest age) for this long after it failed, so an old dead letter stops firing the alert and does not hide a new one; the row stays `failed`, its key still deduplicating. Must be positive: `0s` or a negative duration refuses the worker |
| `GORDON_SHUTDOWN_GRACE` | `25s` | in-flight items on SIGTERM; past it their work is cut and handed back at once ("Worker replicas"), a write whose hand-back fails left to its lease's expiry; keep it plus 3 s under `terminationGracePeriodSeconds` |
| `GORDON_DISPATCH_CONFIG_FILE` | required | JSON `dispatch.Config` (unknown fields refused; below) |
| `GORDON_KELOS_API_URL` | `https://kubernetes.default.svc` | Kubernetes API base |
| `GORDON_KELOS_TOKEN_FILE` | the pod's ServiceAccount token | re-read per request (projected tokens rotate) |
| `GORDON_KELOS_CA_FILE` | the pod's ServiceAccount `ca.crt` | CA bundle trusted for the API server; an empty value is the same as unset |
| `GORDON_KELOS_BUSY_DELAY` | `30s` | wait of a submission deferred by a full variant limit, a held branch, a task answered by another run or a timed-out wait for the admission lock |
| `GORDON_ARGOCD_NAMESPACE` | empty (off) | where the worker reads ArgoCD Applications (`get` on `applications.argoproj.io`), through the Kubernetes API, token and CA above, for the post-merge steps that wait for a sync; off, such a step cannot be declared |
| `GORDON_START_NOTICE` | `terse` | a task's start notice's form, recorded on the task's thread in Gordon (never posted elsewhere): `terse` is only the Kelos Task's name, linked to the task's page (plain, without `GORDON_WEB_URL`); `verbose` is the opener, the MODEL / EFFORT / KELOS TASK table, the `gordon` link to the task's page and the closer. Neither carries a marker. Gordon posts no start notice on a pull request. Any other value refuses the worker. Its former name, `GORDON_VIKUNJA_START_NOTICE`, is ignored (listed among the removed settings below) |
| `GORDON_WEB_URL` | empty | the web app's base URL (`https://gordon.spe.quebec`): the start, restart and failure notices link the task's page, `<web>/tasks/<Gordon id>` (on a pull request, only the failure notice links it: the task its `kelos/task-<Gordon id>` branch names, only on a private repository); unset, or a task without a row, no link. The chain notices, and an alert batch's summary, link each task's page by its Gordon id, `<web>/tasks/<Gordon id>`; unset, they name it unlinked |
| `GORDON_RUN_EVENTS` | `off` | `on`: the worker reads each run's output from its pods and stores it ("Run events"); needs `GORDON_RUN_EVENTS_CLUSTER` (the run keys' cluster; its former name `GORDON_LUCARNE_CLUSTER` is still read while it is unset) and the pod RBAC in `kelos-agents`. Any other value refuses the worker. `GORDON_LUCARNE_API_URL`, which pointed the follower at Lucarne's API, is a removed setting: ignored and logged |
| `GORDON_RUN_EVENTS_FOLLOWERS` | `8` | runs one worker follows at once, each holding up to 64 MiB in memory while followed (its retained events and as much of replay); at least 1 |
| `GORDON_RUN_EVENTS_RETENTION` | `720h` | how long a stored run stream is kept after its last write (its end, for a finished run) |
| `GORDON_GITHUB_APP_DIR` | required | directory of the GitHub App's keys, one file each: `appID`, `installationID`, `privateKey` (PEM, PKCS#1 or PKCS#8; the `github-app` Secret). Every GitHub write uses an installation token narrowed to its repository and that write's permissions, minted once per scope and cached until near expiry. Every GitHub read (pull requests, files, reviews, comments, listings) uses one installation token per repository narrowed to `contents`, `pull_requests`, `checks` and `metadata`: read (except the rate limit read, below: one token for no repository, `metadata: read` only), cached and renewed the same way, so reads count against the App's rate limit, not a user's; a refused mint fails the read as `unauthorized`, a rate-limited one (429, or 403 with `X-RateLimit-Remaining: 0` or `Retry-After`) as `rate_limited`; only the rate-limited read is retried (an `unauthorized` one is left to the router, as a refusal a retry cannot fix). Either failure is held for a minute per scope: later calls of that repository and permission set fail with it without minting again |
| `GORDON_GITHUB_RECONCILE_INTERVAL` | `0` (off) | pace of the GitHub reconciliation: for each configured repository's open pull requests by a pull-request author, the owner's `/gordon` (and, with `policy.implicit_requests`, implicit) comments, inline comments and reviews and each review bot's latest review with a body, not handled yet, and those pull requests closed from an agent branch, are queued as synthetic deliveries, each once |
| `GORDON_GITHUB_RECONCILE_LOOKBACK`, `GORDON_GITHUB_RECONCILE_GRACE` | `24h`, `10m` | its window: submitted, created or closed within the first, and longer ago than the second (the webhook may still be on its way) |
| `GORDON_CONFLICT_RECONCILE_INTERVAL` | `0` (off) | pace of the conflict reconciliation: for each configured Workspace, the repository's open agent PRs based on the Workspace's ref (`base_ref` of its first project, `main` by default) or stacked on another such PR are read one by one, and each GitHub reports in conflict (mergeable `false`, `dirty`) whose episode has no run left is queued, once an hour. A `push` to a Workspace's ref also scans that repository's Workspaces 10 s later, then every 10 s while a candidate's mergeability is not computed yet (GitHub computes it after the base moves), the scan held conflicts back (`GORDON_CONFLICT_MAX_RUNS`, `GORDON_CONFLICT_RATE_FLOOR`) or it fails, at most 6 scans per push; this interval is then only the backstop (a dropped kick, a push to a stacked PR's head branch). One read-only GitHub read per candidate PR and pass |
| `GORDON_CONFLICT_MAX_RUNS` | `2` (`0`: unbounded) | most conflict runs in flight at once: runs of the `pr-conflict` family not finished, plus conflict deliveries queued and not decided yet. A pass queues only as many confirmed conflicts as are free (in delivery key order; one whose delivery the inbox holds already takes no slot) and reads nothing from GitHub when none is; the rest are found again by a later pass (the periodic one, or a push's kicked scans), so a merge that puts every open agent PR in conflict starts them a few at a time instead of all at once. A held-back conflict is not a failed attempt. A sibling trial merge, branch update, speculative resolution or replay waits (deferred) while the conflict runs fill this bound, a speculative resolution's run and its queued delivery counted among them. A conflict whose head has a speculative resolution not settled yet is left to its replay (counted as an unknown mergeability, so a kicked scan looks again) |
| `GORDON_CONFLICT_RATE_FLOOR` | `1000` (`0`: off) | the conflict reconciliation queues nothing, and reads nothing from GitHub, while the stored `core` reading (`GORDON_GITHUB_RATE_LIMIT_INTERVAL`) has fewer requests left than this and its reset is still ahead; a reading whose reset passed holds nothing back, so the conflicts resume on the first pass after the reset. Without readings (the rate limit reads off) it holds nothing back. The sibling trial merges, branch updates, speculative resolutions and replays wait (deferred) below it too |
| `GORDON_GITHUB_RATE_LIMIT_INTERVAL` | `5m` (`0`: off) | pace of the GitHub App installation's rate limit reads, for the web header: `GET /rate_limit` (it does not count against the limit) with an installation token minted for no one repository and `metadata: read` only, its `core` and `graphql` resources stored in `github_rate_limits` (each replica writes; an older reading never replaces a newer one) and in their history, `github_rate_limit_readings` (kept 3 h; the MCP server's `github_rate_limits`). The installation's budget is shared by Gordon's GitHub reads and writes and every agent's `GH_TOKEN`. A failed read is logged and leaves the last reading; the web mode reads the table and never holds a GitHub key |
| `GORDON_LIMIT_RESTART_MAX` | `3` | restarts of one chain after a subscription limit; then the gave-up notice |
| `GORDON_LIMIT_RESTART_GRACE`, `GORDON_LIMIT_RESTART_FALLBACK` | `2m`, `1h` | a limit stop restarts this long after its reset; without a known reset time, the fallback after its Task's completion |
| `GORDON_READINESS_RECONCILE_INTERVAL` | required, > 0 | pace of the readiness backstop: every open readiness candidate (an allowed author's non-draft PR from a `kelos/task-<Gordon id>` branch of the repository) of each configured repository is queued as a synthetic `pull_request` (action `gordon-readiness`), once per head and interval. `1m` is the deployed pace |
| `GORDON_NTFY_URL`, `GORDON_NTFY_TOPIC`, `GORDON_NTFY_TOKEN_FILE` | empty | the private ntfy publisher of a ready head (`prReadiness.notify`): an HTTPS base URL (refused otherwise), the topic and its bearer token; required while `policy.readiness.notify` is on |
| `GORDON_WEB_PUSH_KEY_FILE` | empty (off) | the VAPID private key the worker signs web pushes with (see "Web Push"): a PEM P-256 key, SEC 1 (`EC PRIVATE KEY`) or PKCS #8 (`PRIVATE KEY`); refused at start when it does not parse. Unset, a web-push action fails, saying so |
| `GORDON_WEB_PUSH_SUBJECT` | empty | with `GORDON_WEB_PUSH_KEY_FILE` (required then, refused without it): the VAPID contact push services may write to, a `mailto:` or `https:` URL |
| `GORDON_MCP_KEY_FILE` | empty (no tokens) | the agent MCP server's signing key (at least 32 bytes; see "Agent MCP server"): each run of a task gets its task's token as the `mcp_token` template variable and, in the Secret `mcp_token_secret` names, applied before its Task (its pod reads it as `GORDON_MCP_TOKEN`, a variable the agent reads, not Gordon), each ask-lane turn gets its ask's token, which its Session pulls (see "Ask token"), and `gordon mcp-token cluster-triage` (or `workstation-<agent>`) prints an identity token, `gordon mcp-token session-<project>` a project's ask Session credential. Read once at start: a rotated key applies on the next rollout and revokes every token minted before |
| `GORDON_MCP_LISTEN_ADDR` | empty (off) | the agent listener: the MCP server (`POST /v2/mcp`), the session store (`/v2/sessions/`) and, with a dispatch configuration, the live runs' messages (`/v2/runs/`), for example `:8082`; needs `GORDON_MCP_KEY_FILE` |
| `GORDON_SESSION_RETENTION` | `720h` | how long a stored agent session file is kept after its last upload ("Agent session store"); positive |
| `GORDON_IMAGE_BUILD_CATALOG_FILE` | empty (off) | the image catalogue: `helm/kelos`' `catalog.json` (`imageBuilds.images` as JSON), the file the runner reads; read and validated once at start (an unreadable or invalid one refuses the worker). Unset, image builds are off: no scheduler tick runs ("Image build queue") |
| `GORDON_IMAGE_BUILD_TICK_INTERVAL` | `10s` | pace of the image build scheduler's tick (positive); keep it well below `GORDON_LEASE_TTL`, which the tick renews its lease for |
| `GORDON_IMAGE_BUILD_RETRY_BASE_DELAY` | `1m` | how long a failed branch-head build waits before its second attempt; each later attempt waits twice the one before (positive) |
| `GORDON_IMAGE_BUILD_RETRY_MAX_DELAY` | `30m` | the longest wait before a retry, a registry's requested delay included; a GitHub rate limit's reset may be waited for longer, up to 1 h 5 min (positive, not below `GORDON_IMAGE_BUILD_RETRY_BASE_DELAY`) |
| `GORDON_IMAGE_BUILD_MAX_RUNNING` | `3` | how many builds (images and TestFlight uploads) run at once across every image and environment (at least 1); the others stay queued |
| `GORDON_IMAGE_BUILD_RECONCILE_INTERVAL` | `15m` | pace of the reconcile ticker's branch head reads (positive): one GitHub read per `onPush` branch of each coalescing image ("Image builds on push") |
| `GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE` | empty (none) | the build Task template (`helm/kelos`' `task.json`): a Go text/template of a `kelos.dev/v1alpha2` Task, read, checked and checked against admission once at start (an unreadable, invalid or unadmitted one refuses the worker). Unset, no build Task is created for an image ("Image build queue") |
| `GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE` | empty (none) | the Task template of the TestFlight uploads (the catalogue's `testflight` entries): the same fields and the same checks as `GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE`. Unset, no TestFlight upload's Task is created ("Image build queue") |
| `GORDON_BUILDKIT_SERVERS` | empty (off) | the BuildKit builders to probe: a JSON object of platform (`linux/amd64`, `linux/arm64`) to `tcp://host:port`, set together with `GORDON_BUILDKIT_CERT_DIR` (one without the other, an unknown platform or another address refuses the worker). Unset, no probe runs and the worker clears `builder_probes` at start ("Builder probes") |
| `GORDON_BUILDKIT_CERT_DIR` | empty (off) | the directory holding the publish pool's client certificate, `ca.crt`, `tls.crt` and `tls.key` (each a non-empty regular file, checked at start; read again at every probe, so a rotated Secret applies without a restart) |
| `GORDON_BUILDER_PROBE_INTERVAL` | `1m` | pace of the builder probe rounds (positive) |

Removed settings: `GORDON_SHADOW`, `GORDON_SHADOW_WINDOW`,
`GORDON_OWNERSHIP_FILE`, `GORDON_GITHUB_TOKEN_FILE` (whose files are never
opened), `GORDON_SILLAGE_API_URL` and `GORDON_COST_WAIT`,
`GORDON_COST_DEADLINE`, `GORDON_COST_REFRESH`, `GORDON_COST_LIVE_FOR`,
`GORDON_FOLLOWUP_LOOKBACK`, `GORDON_FOLLOWUP_REDISPATCH_AFTER`,
`GORDON_LUCARNE_API_URL`,
`GORDON_LUCARNE_URL`, `GORDON_SILLAGE_URL` (`GORDON_WEB_URL` makes the
notices' links), `GORDON_VIKUNJA_URL`,
`GORDON_VIKUNJA_TOKEN_FILE`, `GORDON_VIKUNJA_WRITE_TOKEN_FILE`,
`GORDON_VIKUNJA_RECONCILE_INTERVAL` and
`GORDON_VIKUNJA_START_NOTICE` (`GORDON_START_NOTICE`'s former name)
are ignored, whatever their value, and logged once at start (`ignoring removed
settings`): Gordon executes every family, reads GitHub as the App, reads
and writes no Vikunja, and posts no completion cost notices (the run
page shows a run's cost). A deployment may keep setting them until
its chart drops them (`config.RemovedWorkerVars`). Likewise the routing
configuration's `image_builds` block (see "Image builds on push") and the
policy's `discuss_label` (the removed discuss task mode's label, inert on a task),
`in_progress_label`, `action_needed_label`, `queued_label`,
`cancel_reaction`, `variant_label_prefix`, `fix_suggestions_label`,
`draft_label` (an empty one does not turn follow-up drafting off) and
`no_review_label` (see "Reviews"), and the retired label modes' `ops_label`,
`ops_owner`, `aws_apply_label`, `aws_apply_owner`, `ansible_apply_label`
and `ansible_apply_owner`, are accepted, ignored and logged once at start (`ignoring removed routing fields`,
`config.RemovedImageBuildsField`, ...).

The routing configuration reads `policy.owner`, `policy.service_user` and
each project's `id` by these names only. A routing file still
setting `vikunja_owner`, `vikunja_service_user` or `vikunja_id` loads, the value ignored and the field logged
with the other removed routing fields (`config.RemovedVikunjaOwnerField`,
`config.RemovedVikunjaServiceField`, `config.RemovedVikunjaIDField`).

## Dispatch configuration

`GORDON_DISPATCH_CONFIG_FILE` holds each family's Task template, the
trusted half of a run's Task; the routing configuration
(`GORDON_ROUTING_CONFIG_FILE`, `profile.Config`) resolves each run's
agent, image, model, effort, credentials, ServiceAccount and (read-only)
Workspace. Hollingsworth's `helm/gordon` renders it
(`helm/gordon/files/dispatch-config.json`);
`internal/dispatch/testdata/hollingsworth.json` follows that file, and
the tests hold Gordon's Tasks equal to the golden Tasks in
`internal/dispatch/testdata/tasks`.

A task's implementation runs (its start, follow-up and wake, and the
follow-up and conflict runs on its pull request, a speculative
resolution included) take the effort of the task's row when it names
one (create-task's `effort`, a one-task plan's `apply-plan`), else
their agent variant's.
The runner must still list the row's effort in its `efforts`: one it no
longer lists refuses the run (`unsupported-effort`), never replaced by
the variant's.
Reviews, alert triage and restarts are unchanged: a review takes its
reviewer's effort, a triage its batch's, and a restart copies the
failed run's built Task.

| Field | |
|---|---|
| `version` | required; recorded on each Task (`gordon.spe.quebec/config-version`, after the routing version) |
| `namespace` | `kelos-agents` (the only value: every submit action names it) |
| `comments`, `comments_max_bytes` | removed: accepted and ignored; `Context.comments` is always `""` (a task run quotes `.transcript`) |
| `transcript_max_bytes` | cap on `.transcript`, a task run's quote of its task's transcript (default 128 KiB): see "Prompt transcript" |
| `core_choices` | the cores choices a task row may name (`tasks.cores`, see "Cores and memory choices"), each an exact, unpadded name (`cores:2`) mapped to a positive whole-core CPU request; read for a run of a task and, for a run on a pull request (follow-up, review, conflict), its linked task; a row naming a key the file no longer has rejects the Task (`task-spec-unknown-core-choice`) instead of falling back on the default; after the family, Workspace, profile and variant pod pieces are composed, a choice replaces only the resulting `resources.requests.cpu`; aliases for one value may coexist. Its former name, `core_labels`, is still read; a file setting both is refused at load. Labels select nothing |
| `default_cores`, `default_memory` | the deployment's default: the name of a `core_choices` / `memory_choices` choice a task's runs take when its row chooses none and neither its project's nor the global settings set a listed one (see "Cores and memory choices"; a run on a pull request linked to no task keeps its composed pod's); unset (the default), such a run keeps its composed pod's; a name the map does not list fails the configuration load. The web app shows it, by its value, as the default of the global settings' cores and memory |
| `memory_choices` | the memory choices a task row may name (`tasks.memory`), each an exact, unpadded name (`memory:8`) mapped to a Kubernetes memory quantity of at least one whole byte (`{"memory:8": "8Gi"}`); read on the same task as `core_choices`; a row naming a key the file no longer has rejects the Task (`task-spec-unknown-memory-choice`); after the composed pod and any cores choice, a choice sets the resulting `resources.limits.memory` and lowers a composed `resources.requests.memory` above it to the same quantity (Kubernetes refuses a request above its limit); every other resource stays as composed; aliases for one quantity (`16Gi`, `16384Mi`) may coexist; an empty or padded name, or a value that is no quantity of whole bytes (`500m`, `1.5`), fails the configuration load. Its former name, `memory_labels`, is still read; a file setting both is refused at load. Labels select nothing |
| `arch_labels` | exact, unpadded label names mapped to a `kubernetes.io/arch` value (`{"amd64": "amd64"}`), read on a run's task's labels and, for a run on a pull request, its linked task's (a pull request's own labels select nothing; the task has no arch field, so a label is the only way to pin an architecture); every run of a labelled task, of every family, gets the requirement `kubernetes.io/arch In [<arch>]` appended to each required node-affinity term of its composed pod (one term holding only it when there is none; the rest of the affinity is untouched) and, when its runner declares one in the routing configuration's `runners.<name>.arch_images` (`{"amd64": "<image>"}`: architecture to image), that image in place of the runner's `image`; unconfigured labels are inert, aliases for one architecture may coexist, and labels selecting different architectures reject the Task (`arch-label-conflict`); an empty or padded label, architecture or `arch_images` architecture, or an empty `arch_images` image, fails the configuration load |
| `common_secrets` | Secrets every profile may reference (the admission policy's `commonSecrets`: runner credentials, each runner account's Secret included (see "Subscription accounts"), the variants' Authentik identities, Gordon's own, the run-link token) |
| `families` | per family (`task-implement`, `task-followup`, `pr-followup`, `pr-review`, `task-ops`, the ops runs' template, `task-aws-apply`, the aws-apply runs' template, `task-ansible-apply`, the ansible-apply runs' template, and `task-wake`, the wake runs' template (see "Agent subtasks"), whose `prompt` must quote `{{.wake}}` or the configuration is refused, and `alert-triage`, an alert batch's triage run (see "Alert triage"), required once the routing file has an `alert_triage` and whose `prompt` must quote `{{.alerts}}`, and `pr-conflict-sibling`, a speculative conflict resolution's `pr-conflict` run (see "Sibling pull requests"), whose `prompt` must quote `{{.side_branch}}`: without it Gordon starts no speculative resolution, and `task-plan`, a planning request's plan run (see "Plan runs"), required once a project has a `plan` profile and whose `prompt` must quote `{{.plan}}`; each is required once its mode is on, and a run of the mode without it is rejected `task-spec-no-task-template`; the removed discuss mode's families (`task-discuss`, `task-followup-answer`, `task-followup-discuss`, `task-wake-discuss`) are ignored when still configured; a family keyed by its Vikunja-era name (`vikunja-implement`, `vikunja-ops`, ...) is refused as submitting no Task): `prompt`, `labels`, `annotations`, `agent_configs` (`@project` and `@mcp` expand to the project's and the variant's; any other entry starting with `@`, the former `@vikunja` included, is refused), `ttl_seconds_after_finished`, `pod_failure_policy`, `pod` |
| `workspaces`, `profiles`, `variants` | pod pieces per Workspace (keyed by the project's writing Workspace; they apply to its read-only copy too), per execution profile (with the `secrets` it grants and its reserved pod `labels`, which nothing else may set) and per variant (`purpose`, optional, one line of at most 200 bytes without leading or trailing whitespace on what the variant is for, which the agent MCP server's `list_agents` shows (see "Agent MCP server"), `agent_config_suffix`, `mcp_agent_config`, the variant's MCP AgentConfig (its former name `vikunja_agent_config` is refused as an unknown field), `pod`). Every routing variant and profile needs an entry, `{}` at least: a run without one is rejected (`task-spec-unknown-variant`, `task-spec-unknown-profile`) |
| `pod` (each piece) | `labels` (profiles only), `resources`, `affinity`, `env`, `extraInitContainers`, `lastInitContainers`, `volumes`, `volumeMounts`: `resources` and `affinity` objects, each list entry an object with a `name`. Lists concatenate family, Workspace, profile, variant, then volumes repeated by `name` and volume mounts repeated by `mountPath` collapse to the first when equal and reject the Task (`task-spec-pod-invalid`) when they differ; an `env` entry, top-level or in an init container's `env`, marked `"gordonOmitIfEmpty": true` is dropped when its rendered `value` is empty and it has no `valueFrom` (a kept one loses the key), and the key is refused anywhere else; an unmarked entry whose `value` is empty stays without the `value` (the pod still gets the empty variable; the Kelos controller drops an empty `value` when it updates the Task, which the API server refuses as a spec change, so the Task never starts); every piece's `lastInitContainers` come after every piece's `extraInitContainers` (the family's `pr-opener` after the puckdb profile's `test-postgres`) |
| `limits` | `default` and per-`variants` caps on unfinished, non-`Waiting` Tasks per variant (`task.spe.quebec/variant`, Tasks Gordon did not submit and Sessions included); a Task still without a phase 15 minutes (`submit.UnstartedGrace`) after its creation was refused by the controller and is not counted, but logged and reported by `gordon_kelos_unstarted_tasks`; `0` is unbounded; a `variants` key not in `variants` is refused |

Prompt, label and annotation values, agent config names and pod strings
(pod `labels` aside: they are literal, and a `{{` in one is refused)
holding `{{` are Go templates over the Kelos variables (`.task`,
`.comment`, `.message`, `.Title`, `.Body`, `.description`, `.description_format`, `.author`,
`.Context.comments`, `.transcript` (task runs), `.Number`, `.URL`, `.Branch`, `.Event`, `.Action`,
`.CommentURL`, `.CommentBody`, `.Payload...`) plus `.project`,
`.project_title`, `.workspace`, `.repository`, `.variant`, `.reviewer`,
`.profile`, `.mode`, `.model`, `.effort`, `.branch` and, for the runs of
a task while `GORDON_MCP_KEY_FILE` is set, `.mcp_token` (the task's agent
MCP token) and `.mcp_token_secret` (the Secret holding it; see "Agent MCP
server"), and for the runs of a task but
post-merge steps, `.session_id` (the task's Claude Code session id, see
"Agent session store") (`dispatch.Data`); a
template that does not parse refuses the config at startup, a missing
variable refuses the run. Gordon alone sets
`kelos.spe.quebec/profile`, `kelos.spe.quebec/mode`,
`task.spe.quebec/variant` (`task.spe.quebec/discuss`, the removed
discuss mode's, stays reserved and is never set),
`gordon.spe.quebec/managed` and the `gordon.spe.quebec/inbox` annotation
(the generation's marker that tells its own Task from another
submitter's), and refuses a configuration that sets one;
the ServiceAccount and Workspace come from the profile. A
pod is the family's, Workspace's, profile's and variant's pieces in that
order. A run that cannot be built, or whose Task references a Secret its
profile does not grant, is a `reject` (`task-spec-<code>`) with nothing
queued.

The variant limits and the branch check are exact across worker
replicas: each check and the create it admits hold a Postgres advisory
lock. The worker's own concurrency limits are not ("Worker replicas"). A held branch (an unfinished Task on the same
Workspace and `spec.branch`) keeps the submission in the outbox instead of
a `Waiting` Task in Kelos. The database must be UTF-8 (built Tasks are
`jsonb` with non-ASCII text).

A follow-up answers either a queued `/gordon` comment or a message sent through
Gordon (a `do` command, see "Task commands"), and its template data says
which. Every task run has `.message`: empty for a comment's follow-up
(and every other run), the message's id for a message's. A message's
follow-up has **no** `.comment` (the variable is unset, not empty),
`.author` is `policy.owner` and `.Body` the message's Markdown
(a comment's is HTML). The follow-up family
(`task-followup`) must therefore guard every use of `.comment`:

```
"task.spe.quebec/comment": "{{if .message}}{{else}}{{.comment}}{{end}}"
{{if .message}}Message: {{.message}} (sent through Gordon){{else}}Comment: {{.comment}}{{end}}
... the owner's {{if .message}}message (Markdown){{else}}comment (HTML){{end}} ...
```

A template that names `.comment` unguarded still builds every comment's
follow-up, and refuses a message's (`task-spec-task-template-invalid`:
no run, no write, the task's status unchanged, and the refusal in the
task's thread) rather than render a prompt around an empty comment.
`internal/dispatch/testdata/hollingsworth.json` holds the guarded
templates. The agent replies to a message as it does to a comment: with a
comment on the task.

### Cores and memory choices

A task's cores and memory limit live on its Gordon row: `tasks.cores`
and `tasks.memory` (v2 `0037_task_resources`) each hold the name of a
choice the dispatch file lists, a `core_choices` or `memory_choices` key
(`cores:2`, `memory:8`), never a value, so the trusted file keeps what a
choice means; NULL is no choice. A run's Task takes its task row's
choice (for a run on a pull request, its linked task's row, read with
the row's agent), else the default choice, each of the two apart: a row
choosing only cores leaves the memory limit to the default. A pull
request linked to no task keeps its composed pod's. A row naming a key
the file no longer has rejects the Task (`task-spec-unknown-core-choice`,
`task-spec-unknown-memory-choice`) rather than fall back on the default.
The worker reads the row with the fresh task, by its id; a
failed read retries the delivery.

The default choice is a setting at two levels, each NULL until the
owner sets it (v2 migration `202612242242_resource_default_settings.sql`):
the project's `default_cores` and `default_memory` (`project_settings`;
NULL follows the global one) and the global settings' (`global_settings`;
NULL leaves the file's `default_cores` and `default_memory` to decide).
The worker reads them with the row, by the row's project (a pull
request's run: its linked task's row's project, not the repository's). A
setting naming a key the file no longer lists is skipped for the next
level (a project's for the global one, the global one for the file's),
never refused: only a task's own choice is. Only the web app's
settings page edits them (`updateProjectSettings` and
`updateGlobalSettings`'s `resourceDefaults`, refused unless each names a
configured choice; left out, the stored ones stay), since only the web
mode reads the dispatch file; the `/v2/` settings routes answer them and
keep them on a `PUT`.

A task's `cores:*` and `memory:*` labels select nothing; only an
imported task or a push-task rule's `labels` can carry one. The file's
keys are also read under their former names, `core_labels` and
`memory_labels`, and a file setting a key under both names is refused.

The web app shows a choice by its value ("2 cores", "8Gi"); a task
with no choice of its own reads the same way, by its default's value
("2 cores"): the project's setting, else the global one, else the
file's, each skipped when the file no longer lists it, as a run
resolves it; or, while none of them sets one, "default cores" for
cores and plain "default" for memory. The
select's own no-choice option, among the others it offers, reads the
same: the default's value ("2 cores"), which gets no option of its own
(picking it means no choice), or plain "default" while none sets one; a
row naming a choice the file no
longer lists shows its name, its tooltip saying its runs are refused. A choice the row has
is never overwritten or cleared but by the owner. The web API answers a
task's choices (`Task.cores`, `Task.memory`) and lists the file's
choices in `newTaskOptions`, `Task.coreChoices` and
`Task.memoryChoices`, when the web mode is given the same file
(`GORDON_DISPATCH_CONFIG_FILE`).

The owner changes them with the `set-resources` command (the web app's
`setResources`, the `/v2/` API, a `/gordon set-resources <cores>
<memory>` comment; see "Task commands"): the worker checks each name
against its own dispatch file and writes the row through the outbox. A
change applies from the task's next run. Setting a choice back to none
lets the default choice decide again.

### Subscription accounts

A runner of the routing file may list the subscription accounts its runs
can use, each its credential Secret, and the one a run takes without a
choice:

```json
"claude-code": {"credential_secret": "claude-oauth",
  "accounts": {"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"},
  "default_account": "primary"}
```

An account name is a lower-case label of at most 63 characters
(`a-z`, `0-9`, inner `-`); `auto` is reserved for a later choice of the
account with the most room. The load refuses an invalid or reserved name,
an account without its Secret,
a Secret that is not a valid Secret name (a DNS subdomain),
two accounts of a runner on one Secret (one subscription counted as two budgets),
and a `default_account` the runner does
not list. A runner without `accounts` runs every task on its
`credential_secret`. A Secret name comes from this list alone, never from a command
or a webhook.

A task's choice lives on its row, `tasks.account` (v2
`202612192223_task_account`): the name of an account, NULL for none. The
owner sets it with the create task's `account` and the `set-account`
command (the web app's new task form and task page, `setAccount`, the
`/v2/` API, an ask's `set_account`; see "Task commands"), each refused for
an account the runner of the task's agent does not list (without an
agent: the project's default agent, else `default_variant`; with
several, the project's default agent, and every agent's runner that
lists accounts must list it too, a start naming an agent that is no
assignee being checked at dispatch alone). A run's
credential Secret is its task row's account's, else its runner's
`default_account`'s, else its runner's `credential_secret`; a run on a
pull request reads its linked task's row, as the cores and memory
choices do (a pull request linked to no task takes the default). A runner
without accounts ignores a task's choice (a codex reviewer on a pull
request whose task chose a Claude account keeps its own credential). A
runner that still lists accounts rejects the Task of a row naming one it
no longer lists (`task-spec-unknown-account`) rather than fall back on
the default (an account it lists that the owner turned off falls back,
below).
`set-agent` rejects (`unknown-account`) an agent whose runner lists
accounts but not the row's account, so a task cannot move to an agent
whose runs that refusal would hold: the owner sets the account first.
The run records the account in its profile (`account`, beside
`credential_secret`, which its completion records: the header's account limits read it, see "GitHub lifecycle"),
`runs.account` (v1 `202612192241_run_account`, generated from the profile,
so an older pod's insert fills it too; adding a stored generated column
rewrites `runs` once under an exclusive lock, which holds its reads and
writes for the rewrite)
shows it on the task page, and its Task carries the
`gordon.spe.quebec/account` label. Each account's Secret must be in the
dispatch file's `common_secrets` (and the admission policy's), or the
Task is refused `task-spec-secret-not-granted`.

The variant limit (`limits`) counts a run's Tasks of its account alone:
two accounts of a runner give each variant two budgets of the same size,
and a run of no account shares the one of the variant's Tasks without
the label. Ask Sessions and the global conversation, Kelos Sessions
rather than Tasks, keep their own credential and count against no limit.
When a runner first lists accounts, its Tasks still running from before
carry no label: a run of an account also counts those that run on its
account's credential Secret (`spec.worker.credentials.secretRef`), so
they hold the budget of the account whose Secret they use.

The owner turns an account off, or leaves it on until a date, without a
deploy: the global settings' `accounts` (`global_settings.accounts`, v2
`202612280032_account_settings`, the web API's `updateGlobalSettings`
and `PUT /v2/settings`), per account name `enabled` (default on) and
`enabled_until` (`YYYY-MM-DD`, none for no end). An account the setting
does not name is on. The routing file still declares the accounts; the
setting only marks them off. An account is offered while it is enabled
and before the end of its `enabled_until` day in `America/Los_Angeles`
(the next midnight there), read from the reader's clock: the worker's
when it decides, the web API's when it answers. An edit is refused for
an account no runner lists and for a runner's `default_account` turned
off or given an end (its runs of tasks choosing none would have no
account to fall back on). An account not offered is left out of the
task page's and the new task form's choices (`accountChoices`,
`NewTaskAgent.accounts`) and of the header's account limits
(`accountLimits`), but for a runner's default account, which a routing
change can make the default after the edit turned it off: its runs take
it all the same, so it stays in its runner's choices and limits;
`set-account` (an ask's `set_account` included) and a
create task naming it are rejected `account-disabled`, but for the
default account of the runner of the task's agent, which they accept as
its choices offer it, while an account
no runner lists stays `unknown-account`. A run whose task row (or linked
task's row) still names it is not refused: it runs on its runner's
default account (its `credential_secret` without one), and its profile
records the choice it replaced (`account_off`, beside `account`), so a
task pinned to an account does not stick on its end date. A restart
(a limit restart, or a `restart` command) moves its copy of the stopped
Task off an account not offered the same way: the copy's account label
and `spec.worker.credentials.secretRef` become the default account's
(the label dropped and `credential_secret` without a default), and its
profile records `account_off`; a limit restart whose read of the
settings fails waits for the next pass.

A restart also re-pins its copy to the routing configuration it is
decided under, so a chain started before a variant's pin changed does
not revive a retired model or image: by the run's variant (its
profile's, else the `task.spe.quebec/variant` label), the copy takes
the variant's current `model` (`spec.worker.model` and every
`AGENT_MODEL` env entry, the init containers' included), its runner's
current `image` (its `arch_images` entry when the stopped Task ran
one: that of the arch its pod's affinity pins, else, of arches sharing
that image, the first by name) and
`credential_type`, and the Secret of its account label (its
`credential_secret` without accounts, no Secret for an account the
runner no longer lists); `gordon.spe.quebec/config-version`
records the current routing version before its `/`, the dispatch
version of the pod and prompt it keeps after it. The prompt, branch,
effort, other pod pieces and agent configs stay the stopped Task's. A
copy of a variant or runner routing no longer knows, or whose runner's
`type` changed, is submitted as it was.

### Run names, branches and the task's branch

A task's runs are named `grdn-<Gordon id>-...` (`grdn-<task>` in this
document), the task's id. They push `kelos/task-<Gordon id>`, an
imported task's included: nothing names a run or a branch by a Vikunja
id. A run on a pull request leads with the Gordon id its
`kelos/task-<Gordon id>` head names, row or not; any other head,
`kelos/vikunja-<Vikunja id>` included, names no task (`notask-`), so a
pull request still open on such a branch gets no follow-up, review,
conflict run, readiness or merge handling of its task. The name parsers
(review-round cap, conflict start notice, limit-restart groups,
`task_pull_requests` linking) read the `grdn-` lead, plus the `notask-`
and older `pr-` names: a run named `task-<Gordon id>-...` or
`vik-<Vikunja id>-...` before is not found as its request's run, nor
counted by the review-round cap. The cancel guard alone still deletes
`task-<Gordon id>-...` and `notask-<former key>-...` Tasks carrying the
task's label; a `vik-` or `vikunja-` named Task is not cancelled. A limit restart of a task run stored before
every run had a Gordon id is named `notask-<former key>-...` and keeps
the `kelos/vikunja-<former key>` branch it pushed then. An imported
task's next run starts `kelos/task-<Gordon id>` afresh: commits left on
its `kelos/vikunja-<Vikunja id>` branch are not carried over. The Kelos
Task labels (`task.spe.quebec/task`, ...) and a prompt's `.task`
carry the task's Gordon id too, as every table naming a task does (see
"Tasks keyed by their Gordon id").

Every template has `.task_branch`: the task's agent branch, whether or
not the run clones it, `""` for
a run on a pull request (a follow-up's or conflict run's `.Branch` is
the pull request's head; a review run's is `""`). A prompt that
names the task's branch quotes it rather than spell
`kelos/vikunja-{{.task}}`, which is no task's branch. Agent-pod scripts
read the task from `.task`, never from `KELOS_TASK_NAME`.

A run naming a Gordon task (a task's run, or a pull request run whose
head names a task) has `.gordon_task`: that task's Gordon id, the
`task_id` of the agent MCP tools, so a prompt links the task's page as
`https://gordon.spe.quebec/tasks/{{.gordon_task}}` (the web app has no
page keyed by `.task`). Any other run leaves it unset, and a
template naming it refuses that run.

### Task label keys

The Task label and annotation keys a dispatch configuration and
Gordon share live under `task.spe.quebec/`
(`internal/tasklabel`); they were `vikunja.spe.quebec/`. Gordon writes
`task.spe.quebec/variant` itself (`task.spe.quebec/discuss`, the removed
discuss mode's, stays reserved); the
dispatch configuration sets the others (`task`, `project`, `role`,
`workspace`, `reviewer`, `pr` labels; `pr`, `repository`, `sha` and
the correlation annotations).

Gordon reads every key under `task.spe.quebec/` only, and a limit
restart copies the stopped Task's annotations under it.

## Image builds on push

With `GORDON_IMAGE_BUILD_CATALOG_FILE` set, the worker takes in image
build requests, each queued on the image build scheduler
("Image build queue") by a `queue-image-build` outbox action (target
`image-build/<image>/<environment>`, value the request id): submitting
an id the scheduler already knows changes nothing, so a redelivery or a
retried action queues nothing twice; one already known as a build of
another image or environment is refused, a permanent failure. Unset, none of this runs: a push to
a repository with no push-trigger rule is ignored `family-not-routed`,
and a signed request `image-builds-off`.

- **Pushes.** A `push` to a branch of a catalogued image's
  `onPush.branches`, in its repository, is the `image-build-push`
  family: a branch-head request (kind `branch-head`, source `push`,
  requested by `github:<pusher>`, id `push-<first 12 of the SHA>-<first
  6 hex of SHA-256(image NUL environment)>`) of the pushed
  SHA for each image without `onPush.filePatterns`, and for each whose
  patterns admit the push's net change: the files whose content differs
  between its `before` and `after`, read with the GitHub App
  (`compare/before...after`, plus `compare/after...before` when GitHub
  answers `behind` or `diverged`, a force push), a renamed file under
  both names. The payload's commit files are not used: a merge lists
  every file it brought in. Every image of the branch is queued when
  there is no `before` to compare with
  (`push-branch-created`) or the comparison failed or listed GitHub's
  300-file maximum (`push-changes-unknown`, logged as a warning), the
  family's reason saying why when an image of the branch has file
  patterns (without one, every image is queued anyway): a needed build
  is never left out. A tag, a deleted branch or a push no
  image takes queues nothing. The push-trigger rules ("Push-trigger
  rules") decide the same delivery, each its own family.
- **Signed requests.** A request on the `image-build` source (signed
  with `GORDON_IMAGE_BUILD_KEY_FILE`, answered 202 once stored, a redelivery of the same body 200) is the
  `image-build-manual` family: a manual build (source `api`) of the body's
  `ref`, under its `id`. The body is a JSON object of strings
  `id` (1 to 30 of `[a-z0-9-]`, starting and ending with a letter or
  digit), `image` and `environment` (a catalogued image and its
  environment), `ref` (at most 200 characters) and `requestedBy` (at most
  100), each required, on one line; other fields are ignored. A body with
  problems queues nothing: the decision is a reject
  `image-build-invalid` whose `problems` list each bad field (`id: ...`,
  `image: ...`, `environment: ...`, `ref: ...`, `requestedBy: ...`).
- **Reconcile.** At start and every
  `GORDON_IMAGE_BUILD_RECONCILE_INTERVAL`, the worker reads the head of
  each `onPush` branch of each image with `onPush.coalesce` with the
  GitHub App and queues it (source `reconcile`, requested by
  `gordon:reconcile`, id `reconcile-...`) unless its key already has
  that SHA pending, running, last built or cancelled, or has a pending
  build of the branch: it catches a lost push delivery and the head that
  moved while a build ran. It does not apply file patterns. A branch's
  failed read is logged and the others go on.
- **TestFlight.** A catalogue entry with `"artifact": "testflight"` (the
  default, `image`, is a container image) is an iOS app uploaded to
  TestFlight by mactest's `testflight` target: it sets no `platforms`
  (an image needs at least one), and its pushes, signed requests, request
  ids, reconcile and required checks are an image's, on the same queue
  and the same `GORDON_IMAGE_BUILD_MAX_RUNNING` cap. Its `onPush.maxAttempts`
  defaults to 1: an upload is not idempotent (each attempt takes a new
  build number), so a failed one is not repeated. With `onPush.coalesce`,
  the reconcile ticker's own request id makes one more attempt at a head
  whose push build failed, as it does for an image; leave it off.
- **Required checks.** A due branch-head build waits until its image's
  `onPush.requiredChecks` passed on its SHA, read with the GitHub App
  (one page of 100 check runs; the highest check-run id per name, so a
  re-run counts, as Hollingsworth's dispatcher did).

The `image-build-runner` profile stays gone, and a routing configuration
still holding `image_builds` loads, the block ignored (above).

## Image build queue

The image build queue runs in the
worker (`internal/buildqueue`, `internal/buildcatalog`,
`internal/buildtask`, `internal/buildrun`). With `GORDON_IMAGE_BUILD_CATALOG_FILE` set, every
`GORDON_IMAGE_BUILD_TICK_INTERVAL` the worker observes the build Tasks
(with a Task template), then ticks the scheduler:

- **Store.** `image_builds` holds one row per build request, both the
  queues and their history.
  Its `artifact` (`image` or `testflight`, migration
  `202612292243_image_build_artifact`) is the catalogue entry's when the
  row is inserted, and never changes; a row inserted before, or by an
  older pod, is an `image`. Partial unique indexes keep at most one `running` row per
  key `(image, environment)` and one pending (`queued` or `waiting`)
  branch-head row per key and branch, whatever writes the row.
- **Lock and lease.** Every scheduler read and write of `image_builds`
  runs in a transaction holding one advisory lock (`gordon/image-builds`),
  which serializes them across worker replicas. A tick first takes or renews the `image-builds` row of
  `worker_leases` for `GORDON_LEASE_TTL` as `GORDON_WORKER_ID`, in an
  upsert of its own outside that lock, and does nothing while another
  worker holds it; its claims (and the waits it records) are written in
  one transaction that, once it holds the lock, refuses to start when the
  lease is lost and otherwise share-locks the lease row until it commits,
  so no other worker takes the lease meanwhile and a worker that lost it
  decides nothing. Submit, completion and cancel take the lock but not
  the lease. A worker shutting down releases the lease once its last
  tick returned, so another replica's next tick takes it at once.
- **Scheduling.** One FIFO queue per key, at most one running build per
  key and `GORDON_IMAGE_BUILD_MAX_RUNNING` across keys, the longest
  waiting key first.
  A key also stays held, and its Task counts against the cap, while a
  build Task of the key has not ended though its row is no longer
  `running` (requeued after an unrecorded start, cancelled, failed past
  its deadline): each tick lists the live build Tasks first and claims
  nothing when that list fails.
  A manual request is its own row, due at once. A
  branch-head request merges into its key and branch's pending row (the
  newer SHA replaces it, the request id joins `merged_ids`); it is due at
  once when nothing of its key is ahead of it, else after the image's
  `onPush.quietSeconds`, never later than `maxWaitSeconds` after its first
  request. A due branch-head row waits (`waiting`, with the reason) until
  every `onPush.requiredChecks` check run on its SHA passed.
- **Retries.** A failed branch-head build is queued again for the same
  SHA, attempt + 1, after `GORDON_IMAGE_BUILD_RETRY_BASE_DELAY` doubled
  per earlier attempt (capped at `GORDON_IMAGE_BUILD_RETRY_MAX_DELAY`; a
  `registry-rate-limited` failure waits the runner's `retryAfterSeconds`
  when longer; a `github-rate-limited` one too, past that cap, up to
  1 h 5 min or the cap when longer, so the retry, which redoes only the
  promotion once the image was pushed, lands after the limit's reset),
  until the image's `maxAttempts` (`retry-exhausted`); not
  when a newer head is pending.
  A failed manual build is retried the same way (same ref, same delays,
  up to its image's `maxAttempts`, the catalogue default without
  `onPush`) only when the runner classified the failure
  `registry-rate-limited`, `github-rate-limited` or `github-unreachable`;
  any other manual failure is final.
  An entry without `onPush`, or no longer in the catalogue, takes its
  artifact's default: 3 attempts for an image, 1 for a TestFlight upload.
- **Start failures.** A build whose Task fails to start goes back to
  `queued` with `start failed: <error>`, due again after
  `GORDON_IMAGE_BUILD_RETRY_BASE_DELAY`. When a start's outcome cannot be
  stored, its Task is stopped and the build goes back to `queued` with
  `start not recorded`, due after the same delay; a build whose Task
  could not be stopped stays `running` for the start-up recovery.
  A build whose requeue fails as well stays `running`, holding its key
  and a slot, until a later tick of the same worker writes the requeue;
  a worker restart before that forgets it, and the recovery fails the
  build with `task lost`.
- **Cancel.** A queued or waiting build is cancelled at once; a running
  one has its Task's deletion queued first. The owner's cancel is the
  `cancel-build` command (`cancelBuild`, "Builds"), carried out by a
  `cancel-image-build` action.
- **Tasks.** With `GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE` or
  `GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE` (and the Kelos
  API), a start queues a `create-build-task` action and a stop a
  `delete-build-task` one, through the outbox like every other write,
  keyed by the Task, the build id and the attempt, on one inbox row the
  migration `202612132205_image_build_actions` adds (`source` `gordon`,
  `delivery_key` `gordon/image-builds`, done from the start); a deletion
  waits for its attempt's creation. The template is filled with the
  request id, image, environment, ref (the SHA once resolved) and attempt,
  each JSON-escaped; it may set no name, no namespace but `kelos-agents`
  and no `gordon.spe.quebec/` label, and must render a positive whole
  `spec.worker.podOverrides.activeDeadlineSeconds`. At start, its
  `kelos.spe.quebec/profile` must name a routing profile whose
  ServiceAccount the pod runs as, and every Secret it references must be
  granted by the dispatch configuration's common secrets or that
  profile's (the golden Task: `internal/dispatch/testdata/image-build/`).
  Task names are the ones `image_build_cli.py` computes:
  `img-<image>-<build id>-<8 hex of sha256(image NUL id NUL attempt)>`,
  the image cut so the name fits 63 characters.
  A build's Task is rendered from its artifact's template; a start of a
  build whose artifact has none is refused (`start failed: no build task
  template for testflight builds`, or `image builds`), so it goes back to
  `queued` and is claimed again once its retry delay passed.
  A TestFlight runner reports as an image's does (`status`, `error`,
  `failureClass`), and adds the build number it uploaded as
  `testflightBuild` (digits), which the Builds page shows. Gordon labels each Task
  `gordon.spe.quebec/image-build` (the build id) and
  `gordon.spe.quebec/image-build-attempt`; a Task of that name already
  there is adopted only with both labels equal. A creation runs only
  while the build runs that attempt (cancelled once it moved on, deferred
  while it is queued again for it); a deletion only once it moved on
  (deferred while it still runs or waits for that attempt), deleting the
  Task it read, by UID, only when its labels are the attempt's.
- **Observation.** Each tick lists the Tasks carrying
  `gordon.spe.quebec/image-build` (after reading the running builds'
  creations): an ended Task reports the runner's result JSON
  (`status.results.result`; `no result` when it
  is missing or still `running`); one running past its creation plus
  its artifact's template's `activeDeadlineSeconds` (none once that
  template is gone) plus 10 minutes fails its build (`deadline`)
  and is deleted; a running build whose Task is gone while its creation
  is settled (done, dead-lettered or cancelled), or which has no Task
  name and no creation two minutes after its start, fails as `task
  lost`. A Task still running for a build no longer running that attempt
  (cancelled while its Task was created) is deleted. The run streams
  follow these Tasks ("Run events").

Without any Task template, a claimed build goes back to `queued` with the
reason `start failed: image build Tasks are not wired: no task template`
(or `no Kelos API` in place of `no task template` with a template and no
Kelos API; claimed again once its retry delay passed). The intake ("Image
builds on push") queues builds already.

## Builder probes

With `GORDON_BUILDKIT_SERVERS` and `GORDON_BUILDKIT_CERT_DIR` set, the
worker probes each builder at start and then every
`GORDON_BUILDER_PROBE_INTERVAL` (`internal/builders`), as the runner's `docker buildx inspect --bootstrap` does: an mTLS
connection in TLS 1.2 only, verifying the server against `ca.crt` under
the address's host name and presenting `tls.crt`, and one `ListWorkers`
call, nothing else. A probe is `healthy` when it answers, `refused` on a
TLS or certificate error (or gRPC `Unauthenticated`/`PermissionDenied`,
or the worker's own certificate files failing to load),
and `unreachable` otherwise, past its 10 s timeout included. The probes
never gate a build.

A round's results replace each platform's row of `builder_probes`
(state, workers, the error, `checked_at`, and `since`, kept while the
state holds), in one transaction under the advisory lock
`gordon/builder-probes`, which also deletes the platforms no longer
configured; a probe older than its row (a slower replica's round) is
dropped, and a round cut short by shutdown records nothing. Each worker
replica probes. A change of state is logged (`warn` unless healthy), never
the certificate. The web mode, another pod, reads the table for the
Builds page's builders ("Builds").

## Push-trigger rules

The routing configuration's `push_tasks` (`profile.PushTask`, none by
default) create a task (in Gordon alone: "Tasks Gordon creates") when a
push to a branch touches a path:

```json
{"push_tasks": [{
  "name": "agentshared",
  "repository": "sperano/hollingsworth",
  "branch": "main",
  "paths": ["helm/kelos/agentshared/**"],
  "project_id": 1,
  "title": "Sync agentshared from hollingsworth {short_sha}",
  "description": "<p>Run <code>scripts/sync-agents-shared</code>, then open the PR.</p>",
  "labels": ["auto-merge"],
  "agent": "claude-opus"
}]}
```

| Field | |
|---|---|
| `name` | `[a-z0-9-]`, at most 40 characters, unique: the task's mark and the action key carry it |
| `repository`, `branch` | `owner/name` and an exact branch name (no glob) |
| `paths` | at least one file pattern: `*` and `?` stay within a segment, `**` spans directories, no `{a,b}` |
| `project_id` | a configured project: the task's start command starts the implementation run there |
| `title`, `description` | `{short_sha}` (7 characters), `{sha}`, `{repository}` and `{branch}` are replaced; the description is HTML |
| `labels` | the task's labels (in Gordon); `no_agent_label` and `chain_label` are refused (the task would never start) |
| `agent` | a configured variant |

A rule failing these checks stops the worker at start.

- **Push** (`push-task`): a push to the rule's repository and branch whose
  commits changed a file a pattern matches queues `create-push-task` for
  the rule and the pushed commit (`after`). A tag or deleting push is
  ignored (`push-not-a-branch`, `push-deleted`), another branch or no
  matching file `push-not-matched`, a repository without a rule
  `family-not-routed`. GitHub lists at most 2048 commits in a push
  payload: a payload listing that many counts as matching every rule of
  the branch, since a file changed only by a commit past them is not
  seen.
- **Create** (`create-push-task`): Gordon reads the project's newest
  task carrying the rule's mark, `gordon:push-task=<rule>@<sha>` (written
  as the description's last line), in its own rows: one it created for
  the rule (create key `push-task:<rule>/<sha>`; a mark pasted into
  another Gordon-only task counts for nothing), or one imported from
  Vikunja (before Gordon created its tasks itself) that
  `policy.service_user` created (its creator is read from its
  row: a mark pasted into another imported task counts for nothing
  either; of the newest 50 carrying the mark, the newest that counts). An undone one for another
  commit is the dedupe: nothing is created, since its agent syncs from
  the branch when it runs. Otherwise it creates the task in Gordon, in
  the backlog, with `labels` (as `policy.service_user` made
  them), its agent `agent` and mode do. Only this read and the create
  hold a lock on the project; the create key keeps a retry from creating
  a second task for the commit. Then it queues the task's `start` command
  with `agent` (Gordon's own, idempotency key `gordon-push-task`, so once
  per task), decided as any start. A task done, or whose row says its run
  started (`running`, `review`, `ready_to_merge`, `waiting_on_you`), is
  left alone.
- **Catch-up** (`push-task-catch-up`): a task update of a done task
  Gordon created with a rule's mark (in that rule's project) reads the
  branch's head and the files changed since the marked commit
  (`GET /repos/{repo}/branches/{branch}`, then
  `/compare/{sha}...{head}`, as the App with read-only Contents). When
  the head moved and a changed file matches the rule's paths (or GitHub
  lists its cap of 300 files), the rule's task is created for the head,
  with the same dedupe; otherwise `push-task-current`. A branch that
  cannot be read retries the delivery.

## Alert triage

Off unless the routing file has an `alert_triage` block. Alertmanager
posts every alert (firing and resolved) to the receiver; the worker
batches the new causes into cluster-triage runs, read-only, and turns
repeats and resolutions into model-free comments.

```json
"alert_triage": {
  "project": "hollingsworth",
  "variant": "claude-opus",
  "effort": "high",
  "profile": "cluster-triage",
  "debounce_seconds": 300,
  "cooldown_seconds": 21600,
  "max_runs_per_day": 12,
  "max_causes_per_run": 25
}
```

`project` is a configured project (the batch tasks' and their runs'),
`variant` a configured variant, `effort` optional (the variant's
otherwise), `profile` a routing profile that must be read-only (the
`triage` mode refuses a writing one: `kelos-triage`'s
ServiceAccount and the clone-only Workspace). The last four default to
the values shown; none may be negative, and neither
`debounce_seconds` nor `cooldown_seconds` may exceed 9223372036 (the
longest duration Go holds). The worker refuses to start
when the block's run could not resolve, when the dispatch configuration
has no `alert-triage` template, or when that template's prompt does not
quote `{{.alerts}}`.

- **Intake.** `POST /webhook/alertmanager` (or `/v1/webhook/...`) with
  `Authorization: Bearer <token>`, the token in
  `GORDON_ALERTMANAGER_TOKEN_FILE` (re-read per request); 401 without
  it, 403 with another, 413 above 4 MiB. The body must be an
  Alertmanager v4 notification with 1 to 1000 alerts (400 otherwise).
- **Sanitizing** (`internal/alert`). Each alert keeps its status,
  `alertname` (a Prometheus name), `severity` (lowercase letters),
  fingerprint, start and end, and the labels `namespace`, `pod`,
  `container`, `job`, `instance`, `node`, `service`, `deployment`,
  `statefulset`, `daemonset`, `cronjob` and `job_name`, each value a
  Kubernetes name (`instance`: a host or IPv4 address with an optional
  port). A label failing its check is dropped; an alert whose status,
  name, fingerprint or times fail is dropped (counted `dropped`).
  Annotations, the generator URL, the group's labels and every other
  label are never stored: labels can come from any scraped pod, and
  what is kept reaches a prompt. The receiver stores the sanitized
  notification in place of the payload, named by its digest (an
  unchanged resend of a group is a duplicate, 200); one with no alert
  left is answered 202 `ignored` and not stored.
- **Causes.** Each alert is recorded under its cause key,
  `alert/<alertname>/<namespace>/<target>` (`-` for a missing part),
  the target resolved like the pod watcher's fingerprint but from the
  labels alone: a `deployment`, `statefulset`, `daemonset` or `cronjob`
  label, a `job_name` (a CronJob's Job to its CronJob), else the pod
  name's workload (a ReplicaSet pod's generated suffixes dropped, a
  StatefulSet's ordinal, a DaemonSet's or Job's suffix), else the
  `instance`, the scrape `job` or the `node`. A firing (fingerprint and
  start) counts once; its resolution once. Before each alert pass takes
  its lock, and outside its transaction, Gordon drops the firings
  resolved more than 30 days ago (`store.AlertFiringRetention`); a
  firing never resolved is kept. The
  causes and batches stay: one row per distinct cause and at most
  `max_runs_per_day` batches a day, and a cause's count keys its
  "fired again" comments.
- **The alert pass** (a reconciler pass, one at a time across replicas
  under an advisory lock, in one transaction, after the retention drop
  above). For each cause with new
  events, its triage task is the newest open task carrying the
  `cluster-triage` label whose description holds the key (on its own:
  `…/web` is not found in `…/web-api`):
  - fired again with an open triage task: a comment on that task, "fired
    again at …, ×N" (N: the cause's firings so far), and no run;
  - fired with no open task (new, or every triage task closed: a
    regression): queued, unless a batch took it within the cooldown;
  - resolved with an open triage task: a comment "resolved at …"; the task
    stays open for the owner to close. A cause never triaged that fires
    and resolves while queued within the debounce is taken off the queue
    and only logged; any other resolution is only logged.
- **Batches.** Once the oldest queued cause has waited the debounce,
  the queued causes, oldest first and at most `max_causes_per_run`,
  become one batch: a Gordon task in `project` (in the backlog, mode
  do, titled `Alert triage: <alertnames>`, its Markdown description
  listing the keys, create key `alert-batch:<batch id>`) and a synthetic
  `alertmanager` delivery (`X-Gordon-Synthetic: alert-batch`, never
  stored by the receiver) whose decision dispatches the task's
  `alert-triage` run, `grdn-<task>-<project>-triage-b<batch>`, and makes
  the task running. The run's Task comes from the dispatch
  configuration's `alert-triage` template, whose data adds `task`,
  `batch`, `alerts` (one Markdown line per key, in backticks) and
  `causes`: never an alert's free text. Its run ends the task waiting on
  the owner, with its run events, report and `/cost` page like any task
  run's. Batch tasks
  are omitted from the board, inbox, task search and project lists,
  but their direct pages, relations, run events and `/cost` remain.
  When a `cluster-triage` task is created, each whole cause key in its
  description links it to that cause's latest batch preceding the task
  and records a one-line notice there, atomically with task creation.
  A retry repairs missing links using the stored task and its creation time,
  without duplicate relations or notices. A retry of a soft-deleted triage
  task creates no relations or batch notices. Exact-cause lookups use the GIN
  index built before the backfill by `202612200417_alert_batch_links.sql`;
  `202612200427_alert_batch_cause_index.sql` ensures it exists for databases
  that already ran the earlier backfill.
  This transactional index build deliberately takes a `SHARE` lock on
  `alert_batches`: writes from old pods wait until the backfill commits;
  reads continue. Lock acquisition times out after 500 ms so deployment can
  retry; that timeout does not bound the build once locked. Build time grows
  with batch history. The migration runner
  commits schema changes and their version together, so it cannot use
  `CREATE INDEX CONCURRENTLY`.
  These are shared-cause
  links, not proof of which run filed the task. Historical links are
  backfilled by `202612200417_alert_batch_links.sql`, choosing the latest
  batch preceding each triage task; tasks without matching cause keys
  cannot be inferred.
  Self-matches are excluded before choosing the latest batch;
  `202612200515_alert_batch_self_fallback.sql` repairs historical cases
  where a self-match hid an older batch for the same cause.
- **Settling a batch.** Each alert pass also reads the open batches (at
  most `store.MaxOpenAlertBatches`, 100, the unsettled first, each
  oldest first; a settled one whose task carries the no-agent label is
  not read until the label goes). A batch's run files its
  tasks through `file_triage_task`, each holding the cause keys it
  covers; Gordon pairs them by that text, as it does a cause's later
  firings, never by what the run reports:
  - **Links.** Each `cluster-triage` task, of any project, whose
    description holds one of the batch's keys (on its own, as above)
    and that was created since the batch (filed by its run) or is open
    and older (found open), is related (`related`) to the batch's task,
    from the first pass that sees it, so the batch's relations and graph
    list them while the run works.
  - **Summary.** Once the batch's newest triage run finished (a limit
    restart's retry is a run of its own), no run of the task is live (an
    owner's follow-up included), and no `file_triage_task` command
    received before the run ended is still to create its task (its
    delivery undecided or its `create-task` unwritten), a notice on the
    batch's task gives one line per cause: its key, then "FILED" with the
    tasks created for it, else "ALREADY OPEN" with the open ones found,
    else "NOTHING FILED", each task linked to its page when
    `GORDON_WEB_URL` is set. The cluster triage has no comment tool, so
    an open task it found is named, not commented on. A failed run's
    summary opens with "RUN FAILED": the batch stays open, never closed
    by Gordon, until a retry of the run succeeds.
  - **Close.** A succeeded run's summary settles the batch
    (`alert_batches.settled_at`): it links nothing more. With no task
    linked, it is closed at once (done, or won't do under the won't-do
    label), after a notice saying its run filed nothing; otherwise it
    is closed, after a notice, on the first pass that finds every task
    related to it closed (done or won't do) and no run of it live. A
    batch task carrying `policy.no_agent_label` is the owner's: it
    settles but Gordon does not close it while it carries the label;
    once the label goes, it closes as above (with no task linked, after
    the nothing-filed notice).
- **The limit.** At `max_runs_per_day` batches in the rolling 24 hours
  (the alert triage's own, apart from the pod watcher's), nothing is
  dropped: the causes stay queued, one notice on the newest batch's task
  says "limit reached" with how many wait (once per limit episode), and
  they go first once a batch ages out.
- **Comments** are notices on the task's thread, signed by
  `policy.service_user`, recorded once per key
  (`gordon/alert-fired/<cause>/<N>`, `gordon/alert-resolved/<cause>/<end>`,
  `gordon/alert-limit/<batch>`, `gordon/alert-summary/<batch>/<run>`,
  `gordon/alert-batch-done/<batch>`), their times in Los Angeles time, then
  UTC.

What the deployment must add for it: the token Secret mounted on the
receiver and the same token in Alertmanager's receiver; the
`alert_triage` block, its read-only routing profile and the
`alert-triage` dispatch template (with the cluster triage's AgentConfig,
so the run can file tasks through Gordon), and an admission rule for the
`triage` mode; Alertmanager's pods admitted to the receiver's port.

## Implicit owner requests

`policy.implicit_requests` (default `false`) makes an owner comment
without `policy.trigger` a request, as if it started with it:

- on a task (Gordon takes no Vikunja comment any more; a `do` message
  sent through Gordon is the owner's request on a task), a
  `owner` comment on a configured project's task
  with one agent assignee, not done (nor won't do) and without
  `no-agent` (the mode follows the labels, as for `/gordon`). On a closed
  task a `do` message is refused (`task-done`), decided on the task as it
  is when the command is processed: the owner asks, or files a new task;
- on GitHub, a `github_owner` conversation comment or review on an open
  pull request by a pull-request author that is an agent pull request:
  one linked to a task, from a `kelos/task-<Gordon id>` branch (a
  `kelos:<variant>` label makes none). An inline comment that belongs to a
  review is not a request (its `submitted` review is, once per review);
  a review without a body is one only when it has inline comments, which
  the worker reads (`GET /pulls/{n}/reviews/{id}/comments`) on an agent
  pull request only.

An implicit comment that meets none of this is ignored without a 👀; a
`/gordon` comment keeps it. Request keys and their
dedupe are unchanged, and the GitHub reconciliation recovers implicit
requests with the same predicate (nothing recovers a missed
comment on a task). Loop safety rests on no automation commenting as
either owner.

## Renovate major tasks

The routing configuration's `renovate_major_tasks` (`profile.MajorTask`)
opt a repository into one task (in Gordon alone) per major update a Renovate pull
request proposes. A routing file without the key, or with `[]`, opts in
no repository: no major-update task is created. A rule opting in
Hollingsworth:

```json
{"renovate_major_tasks": [{
  "repository": "sperano/hollingsworth",
  "project_id": 3,
  "author": "renovate[bot]",
  "label": "major"
}]}
```

| Field | |
|---|---|
| `repository` | `owner/name`, listed once, taken by a configured project (Gordon reads only those repositories' pull requests) |
| `project_id` | a configured project: the tasks are created there |
| `author`, `label` | the pull requests' GitHub login and the label Renovate puts on major updates; both required |

A rule failing these checks stops the worker at start.

- **Decide** (`renovate-major-task`): a `pull_request` delivery `opened`,
  `reopened`, `labeled` or `edited` (Renovate retargets an open pull
  request in place) whose own author and labels are the rule's reads the
  pull request fresh; any other delivery reads nothing for it. The fresh
  pull request decides: another author is `major-task-author`, no label
  `major-task-no-label`, closed `pull-request-closed` (stale), and a body
  whose update table (`| Package | ... | Change |`) lists no major row
  `major-task-no-update`. A row is major when its `Update` column says
  so or, without that column, when the target's major (its first run of
  digits) differs from the current one. Each major row queues
  `create-major-task` for the pull request and the update's key,
  `<package>@<target major>`. The review family is unchanged: the
  pull request still gets skipped review checks by `review_skip_authors`.
- **Create** (`create-major-task`): Gordon reads the pull request again
  as the App (a retargeted one no longer listing the update creates
  nothing), then, under a lock on the project, looks for the update's
  task, done or not: the one it created (create key
  `major-task:<repository>/<package>@<major>`), or one of the project
  imported from Vikunja whose description carries the mark
  `gordon:renovate-major=<repository>:<package>@<major>` and that `policy.service_user`
  created, read from its row (a pasted mark counts for nothing). One found is the dedupe: a
  redelivery, the `labeled` after `opened`, a rebase or a newer patch of
  the same major target creates nothing; a newer major target has its
  own key and gets its own task. Otherwise it creates the task
  `Major upgrade: <package> <from> → <to>` in Gordon, in the backlog,
  without labels, its agent the project's `auto_assign_variant` (none
  without one); an agent starts only once the owner starts it, with the
  release notes in its prompt. Its description links the pull request,
  renders the body's `### Release Notes` section from Markdown (raw HTML
  dropped, images turned into links) and ends with the mark.

## Tasks Gordon creates

Every task Gordon creates (a web app or cluster-triage `create-task`, an
agent's subtask, a push-trigger rule's task, a Renovate major task, a
`create-subtask`) is created in Gordon alone: a row of `tasks` without a
`vikunja_id`. Its creating action's command key is
its `create_key` (unique: `task:`, `subtask:`, `push-task:`,
`major-task:` or, for an alert batch's task, `alert-batch:` and the key), by which a retry finds it.

- **Task id**: everything naming a task (commands' `task` and request
  keys, the ledger, run identities' `task_id`, `.task`, MCP tokens and
  their Secrets, the transcript, post-merge steps, sessions, run events
  and deliveries, ntfy sends, agent subtasks and wakes, `task/<id>`
  action targets) holds its Gordon id (`tasks.id`); see "Tasks keyed by
  their Gordon id".
- **Task key columns**: every table naming a task names the column
  `task_key` (`agent_sessions`, `ntfy_sends`, `post_merge_steps`,
  `pull_request_files`, `run_deliveries`, `run_streams`,
  `task_pull_requests`, `transcript_entries`; a build's run stream keeps
  0); it holds the task's Gordon id.
- **Reads** (every task): the router reads a
  task from its row by its id (`worker.RowTasks`): its labels
  (`task_labels`, with who made each), its agent as its one assignee, its
  relations from `task_relations`, no Kanban bucket, done once `done` or
  `wont_do`, its creator Gordon's user for a push or Renovate task, the
  Vikunja creator copied into `tasks.created_by` for a task imported from
  Vikunja. A key naming no task is read as not found. A run's prompt quotes
  no imported comments (`.Context.comments` is `""`; the transcript quotes
  the task's messages).
- **Writes**: the lifecycle's actions write Gordon's tables: labels to
  `task_labels` (a flag's label sets its flag), the agent to its row, a
  mark-done closes the row (`wont_do` with the `Won't Do` label, else
  `done`), a relation to `task_relations`, a move-task its row's project; a
  bucket move, a reaction and the status projection have nothing to write.
  After each such write Gordon queues the task's task update (source
  `task`, kind `task/updated`, keyed by the action), so what
  follows a write (the requeues of the tasks a done task blocked, its
  parent's chain, the done cleanup) happens; the action is not applied
  before that update is queued.
- **Templates**: `.task` is the task's Gordon id; `.gordon_only` is always
  `true`: no task id may be used to read a tracker (a pod script reading
  one renders no `VIKUNJA_TASK_ID`).
- A Gordon-only task has no Kanban card: it starts on a start command
  (the web app's, a create-task's `send`, a push rule's) and waits for
  its blockers as a queued task does; an ops task's start runs its
  target's run (see "Ops runs").

### Tasks keyed by their Gordon id

Every stored reference to a task holds its Gordon id (`tasks.id`),
an imported task's included: the thread, `task_pull_requests`,
`pull_request_files`, `post_merge_steps`, `ntfy_sends`,
`run_deliveries`, `run_streams`, `agent_sessions`, `agent_subtasks` and
`subtask_wakes`, run identities' `task_id`, a run's Task (its MCP token
Secret and task label), actions' `task/<id>` targets and commands'
tasks. The imported tasks' Gordon ids were drawn from 1 up, in
Vikunja's range, so a former Vikunja id may be another task's Gordon id:
nothing reads a task by its former Vikunja id. A stored key that names
no task sits past 2^52, where no task's id is, and stays unread.

Task and ask tokens are MAC'd under `gordon-mcp/v2/...` (identity tokens
under `gordon-mcp/v1/identity/`): a task token MAC'd under
`gordon-mcp/v1/task/` named its task by its former key and is refused.

## Task lifecycle

Every task is read from its row by its Gordon id and every lifecycle
write goes to Gordon's own tables (labels to `task_labels`, relations to
`task_relations`, the agent, the project and the close to the row), each
followed by the task's task update (source `task`). No task has a Kanban
bucket: the router reads none, and a fresh task carries at most one
agent, its row's. The executor refuses a bucket move, a reaction on a
comment, a status label projection and the unanswered notice of a
`/gordon` comment; a drag's stop notice, a doing-unassigned or a
blocker-wait notice fails permanently (`no text for notice kind`). An
imported task is named by its Gordon id like any other (see "Tasks
keyed by their Gordon id"); its labels and the creator its push or
Renovate mark is checked against are its import snapshot's.

Gordon decides the task lifecycle as durable actions on its families;
the routing configuration's `policy` carries the
labels (`agent_error_label`,
`auto_merge_label` and its trusted `auto_merge_label_creator`,
`service_user`, and `pr_readiness`: the pr-open notice promises a
ready-to-merge one). Gordon's state is the task row's status: Gordon writes no `in progress`,
`action-needed` or `queued` label and reads none, and moves no card into
Doing when a task's run starts, a chain's included (Chains, below). The policy's `discuss_label`, `in_progress_label`,
`action_needed_label`, `queued_label` and `cancel_reaction`, its
buckets (`doing_bucket`, `review_bucket`, `backlog_bucket`), and
`vikunja_web_url`, are removed:
a routing file still setting them loads, and the worker logs them once
at start (`ignoring removed routing fields`).

- **Start** (`task-implement`): a `start` command
  starts a task, and a task with blockers whose row is `queued` (a start
  waiting for them) is started again on each update; a `queued` task
  without blockers (a limit stop) waits for its restart; any other update
  starts nothing (`no-start-waiting`). The waiting start is decided from
  the fresh task's labels and agent, never from `in progress`.
- **Blockers and start notices** (`task-implement`): a run
  (an ops run included, below) waits, unsubmitted, while a task blocking it (any project) is open,
  its row `queued`; a blocker getting done requeues the tasks it blocked.
  A requeued task waiting for no start (its row `waiting_on_you` or
  `backlog`; not archived) gets, once that blocker is done and none is
  open, the `blocker-done` notice (`post-notice:task/<id>:blocker-done:<blocker>`)
  linking the blocker, and nothing starts; a task no start would run
  (done, `no-agent`, a chain parent, no agent assignee, an ops target
  unknown or not covering its project) gets none. Once submitted, the
  run is announced: the stale `agent-error` label off and the start
  notice; no label goes on (its status shows `running`). Follow-ups announce their start the same way. Each
  waits for its run's submission: a refused submission announces nothing.
- **Ops runs** (`task-implement`): a task of mode `ops` names an ops
  target, the backend its run may change: `cluster`, `aws` or
  `ansible` (`tasks.ops_target`, NULL for every other mode). Only the
  owner's web commands set them: a `create-task` of mode `ops` with
  `ops_target`, and `set-mode` (see "Task commands"); the event parser
  refuses both on any other row (an agent's, an ask's, the `/v2/` API's,
  Gordon's own), so the owner check is the command's source. Each target
  keeps its own backend: its own policy projects, profile, mode,
  ServiceAccount, family and run name, and a run never gets more than one
  target's credentials:

  | Target | Projects | Profile | Mode, family | Run |
  | --- | --- | --- | --- | --- |
  | `cluster` | `policy.ops_projects` | `ops_profile` (grants `cluster-write`) | `ops`, `task-ops` | `grdn-<task>-<project>-ops-<short variant>` |
  | `aws` | `policy.aws_apply_projects` | `aws_apply_profile` (grants `aws-apply`) | `aws-apply`, `task-aws-apply` | `grdn-<task>-<project>-aws-apply-<short variant>` |
  | `ansible` | `policy.ansible_apply_projects` | `ansible_apply_profile` (grants `ansible-apply`) | `ansible-apply`, `task-ansible-apply` | `grdn-<task>-<project>-ansible-apply-<short variant>` |

  (the short variant is the variant without its vendor prefix:
  `claude-opus` is `opus`). A target covers the projects its key lists;
  none turns it off. An ops task's start runs its target's run instead
  of its implementation run; one whose target does not cover its project
  runs nothing (`ops-target-not-covered`), nor one naming no known target
  (`ops-target-unknown`, a row an older release wrote). Only the owner
  starts it: the web app's or the `/v2/` API's `start`, or the first
  message of the owner's ops `create-task` (`gordon-new-task`); an ask's
  start and a chain step's are refused (`ops-not-owner`). A blocked ops
  task waits in Gordon like any task, its row `queued`, and its blockers
  getting done start it, so the three families' Tasks need no
  `wait-for-blockers` init container: Hollingsworth's refuses the
  `grdn-<task>-...` run names and fails the run at init. `chain` wins
  over the ops mode.
  The ops run is the task's implementation run for the start notice,
  cancel, failures and limit restarts; follow-ups, reviews and conflict
  runs on it use their usual profiles. The worker refuses a target whose
  projects name an unknown project or whose profile is missing,
  read-only, ServiceAccount-less, not granting its capability, shares its
  ServiceAccount, or is another target's, `review_profile` or a project's
  (on or off), and a target's capability in any profile but its own, so
  no profile grants two of them.
- **One responder per task**: a run of a task (implementation,
  follow-ups) is submitted only while no other run of the task
  answers it: none whose Kelos Task has not finished (checked against
  Kelos under the admission lock, so a create not yet recorded counts,
  and so does a run cancelled while Kelos still deletes its Task),
  and none queued before it (an earlier generation still submitting, its
  submission pending, running or ambiguous; a dead-lettered one holds
  nothing). A second message on a task, a follow-up during a `do` run
  included, is thus queued and starts as the next turn once the run
  before it ends, in the order the messages came, unless the run
  answering the task takes it while it runs ("Messages into a live
  run"); until then the owner
  takes a queued follow-up back with `retract` ("Task commands"). Its prompt is rendered
  when it is decided, so the turn before it reaches it through the
  resumed session, not through the prompt's transcript. Commands never
  queue: they decide at once. PR follow-ups and conflict runs are not
  task responders; the branch hold below keeps them apart from the
  task's runs.
- **Held runs**: a run of a task
  (implementation, follow-ups) whose submission is held back
  (its variant limit full, its branch held, another run answering its
  task first) gets no notice on its task: its action's deferral reason
  says why. No label is written: the task stays `running`. The first
  deferral of any action, and each change of its reason, is logged at
  info (`action held back`), later ones at debug.
- **Done cleanup** (`task-done-cleanup`): a task marked done is a
  close: its live implementation runs are cancelled. A done
  task with no live run has nothing to close (its row's status is the
  decision's, below).
- **Chains** (`task-chain`): decided from the
  parent's row status, its fresh state, its fresh subtasks and comments;
  one subtask at a time. A chain steps while its row is under way
  (`queued`, `running` or `waiting_on_you`): a `start` command (below)
  starts it, its row `running`, or `queued` while a task blocking it is
  open; a `cancel` command pauses it, its row back in `backlog`. The chain starts its next subtask with a
  `start` command it queues in its own decision's transaction (Gordon's
  own, idempotency key `gordon-` and a digest of the deciding delivery,
  naming the parent and its agent); the subtask's own decision of it
  gives it the chain label when it has subtasks of its own (it then runs
  as a chain too), the parent's agent when it has none, and the parent's
  auto-merge label, then starts its run or its own chain and posts the
  parent's chain-started notice, in the decision that makes the subtask
  `running`: the notice never lands before the row says it started. A
  subtask is in flight while its pull request is open (`pr open`) or its
  row says it started (`running`, `review`, `ready_to_merge`,
  `waiting_on_you`); one with
  the chain-started notice and not in flight was stopped by the owner and
  holds the chain. A start the subtask refuses posts nothing, and the
  chain's next decision queues it again. Once every subtask is finished
  (done, won't do, a rejected proposal, or archived with its row
  closed), whatever the parent's row says (under way, idle, or `review`
  from before), the closed chain-done notice, then the parent marked done
  after it, at every level: a chain above moves on. A parent with a
  live run of its own (`run.TaskFamilies`), its pull request open
  (`pr open`), or the `no-agent` label is left open
  (`complete-held`); a held subtask (stopped by the owner, archived with
  its row open) keeps the chain from completing; a related task is not
  counted. An archived parent is never closed nor sent a notice. Changes
  of a subtask requeue its parents (at most two levels: a relation cycle
  cannot loop).
  The chain is a scheduler over the subtasks' blocked-by graph: each
  decision plans every subtask as a node (finished: done; in flight;
  held: stopped by the owner or
  `no-agent`; blocked, with the open tasks it waits on, inside the graph
  or not; on a cycle; or startable) and records the plan as the family's
  `schedule`, in subtask index then id order. A project's
  `parallel_subtasks` (routing configuration, default `false`) chooses
  the mode: `false` keeps the rules above, one subtask at a time; `true`
  starts every startable subtask at once (a blocked-by edge is the only
  thing that orders them) and posts one stopped notice per held subtask.
  Either mode's started notice is `Next up:` and the subtask's link. A blocked-by
  cycle among the open subtasks (or a subtask both blocking and blocked by
  one outside task) that no subtask in flight will break gets one
  `chain-cycle` notice naming its members, and the parent goes
  `waiting_on_you` once nothing else can start. When the decision is
  recorded, under a per-project advisory lock, a subtask whose start
  command is still pending or whose run is not finished is in flight and
  not started again, whichever decision asks; and a parallel chain starts
  no more subtasks than the project's `concurrency_slots` leave free
  (Project settings: its runs not finished plus the chain start commands
  not decided yet; 0 is unbounded), the rest recorded `waiting_slot`.
  When the observer records a run of a parallel project finished (or its
  Task gone), it requeues that project's parents under way that have a
  subtask in the backlog, keyed by the run's generation; the reconciler's
  slot-wake pass does the same once per `GORDON_RECONCILE_INTERVAL` for
  every parallel project with a free slot, the backstop for a lost
  wake-up, a vanished Task or slots raised. A sequential chain ignores
  the slots.
- **Failures** (`task-failure`): a Gordon run whose Task Failed gets the
  failed notice (the Task's status message; the worker reads no pod log)
  and `agent-error`. Any run's end leaves its task `waiting_on_you`, or
  `review` while its agent pull request is open (below), unless it
  stopped at its subscription limit, which queues it; its status label
  shows which.
- Every notice is posted once, on the task's thread in Gordon (a
  `notice` transcript entry, source `gordon`, by `service_user`,
  detail the notice's kind, key the action's: "Task transcript"); its text is byte-exact to
  `internal/notice/testdata`. The entry's key makes a second
  record of the action add nothing; before recording, Gordon also looks
  on the thread for a readiness notice it recorded about the same head
  under another payload. Only Gordon's records count: a comment, whoever wrote it, a marker or a notice's text never stands for
  a notice. Notices carry no marker.
- **Status** (`tasks.status`): Gordon's own decisions and run events set
  a task row's status in their transactions, never a label or bucket: a
  started run makes the task `running`, a blocker wait `queued`; a start command that dispatched makes it `running`, one
  waiting for its blockers `queued`, a cancel command `backlog`; a chain is `running` while it starts or waits for
  a subtask, `queued` while it waits for its blockers or its subtasks',
  `waiting_on_you` while a notice holds it for the owner, `backlog` once
  paused and, complete, `done` with its close (a chain under way changes
  only from a status under way, so a decision read before a pause cannot
  undo it); a post-merge step run makes it `running`, its
  steps waiting for the go or failed `waiting_on_you`, all done `done`; an
  agent PR opened (or reopened) puts it in `review`, merged `done` (or
  `waiting_on_you` when it bound post-merge steps), closed unmerged
  `waiting_on_you`; a readiness decision of its one pull request moves
  it from `review` to `ready_to_merge` when the ready-to-merge label
  would go on (the head's ready verdict, or a head already announced
  ready with no conflict and no agent Task on it), and back to `review`
  on any other verdict or while an agent Task works on the pull request
  (a check run deciding several of them changes none: the backstop's
  decision of each does); a task follow-up run makes an idle, in-review
  (`review` or `ready_to_merge`: the owner asks for a change) or
  reopened task `running`;
  an ask's attempt makes an ask-mode task `running` from `backlog` or
  `waiting_on_you`, and its reply, recorded with no other ask on the
  task unanswered, `waiting_on_you` from `running` or `backlog`, as does its
  dead-letter (`ActionFailed`, in the same transaction) from `running`;
  an ask's reply on a task in any other mode changes no status (a
  never-started task stays startable), and notifies the owner instead
  (see "Web API": `notifications`);
  the close command makes it `wont_do` at once, the complete command
  `done`; a task marked done is
  `done`, or `wont_do` with the `Won't Do` label; the end of a task's own
  run (its agent run or a follow-up) leaves a queued or running task
  `waiting_on_you`, or `review` while its agent pull request is open
  (the newest pull request event of its transcript opened it), a limit
  stop `queued`. Each change applies only from
  the statuses it names (a finished run never takes a task out of review),
  and a decision about a task without a row reads it as not found: every
  row is created by Gordon (a new task in `backlog`) or was imported
  (see "Archived tasks and imported history").
### What the task lifecycle families need

| Family | Needs |
|---|---|
| `task-implement` | dispatch config and Task `create`; Tasks without the `wait-for-blockers`, `announce-start` and `sillage-marker` init containers; the task rows (the start reads the row's status) |
| `task-followup` | as above |
| `task-wake` | as above; its dispatch template (see "Agent subtasks") |
| `task-subtasks` | nothing more: its starts are `start` commands, decided like the owner's |
| `task-done-cleanup`, `task-chain` | the task rows |
| `task-failure` | the task rows |
| `push-task`, `push-task-catch-up` | `push_tasks` in the routing configuration; `push` deliveries of the rules' repositories; the App's read installation on them (catch-up); each rule's labels visible to Gordon's user and its agent with access to the project |
| `renovate-major-task` | `renovate_major_tasks` in the routing configuration; `pull_request` deliveries of the rules' repositories; the App's read installation on them |

## GitHub lifecycle

Gordon decides and executes the GitHub lifecycle as durable
actions on the GitHub families, PR readiness (below) included.
Its writes act as the GitHub App
(`GORDON_GITHUB_APP_DIR`); readiness reads check runs, commit dates and
review threads as the App too, and every other read uses the App's
read-only installation tokens. The
routing configuration's `policy` carries the round caps
(`max_rounds_per_pr`, `suggestions_max_rounds`; `0`, or the key
omitted, for none; `values-hollingsworth.yaml` sets `50` and `4`).

- **PR follow-ups** (`pr-followup`): an owner request gets 👀 (GraphQL
  `addReaction`), any request the conversion of its pull request to a
  draft (a draft is left alone); no start notice is posted on the pull
  request. No draft label is added: nothing queues an add-label action
  on a pull request, and the GitHub writer has no handler for one.
  `policy.draft_label`
  is still accepted: decoded into a removed field, logged once at start
  (`ignoring removed routing fields`) and otherwise ignored. Drafting is
  unconditional, with no per-project switch: every follow-up that is
  not capped drafts its pull request. A review bot's request is stopped before it
  is submitted once the pull request took `max_rounds_per_pr` bot rounds
  (bot reviews named by a run of the ledger, or by a start notice a
  pull-request author posted before Gordon stopped posting them), or, for a suggestions-only review, once
  `suggestions_max_rounds` other heads had suggestions rounds; the cap
  notice is posted once per pull request. Both caps are the pull
  request's own, derived from its history: reaching one writes nothing to
  the linked task, so the task's other pull requests (a second one, or a
  replacement) keep their own rounds. A capped request is never drafted.
  The owner's requests are never capped.
  A CI fix's head (below) counts as a round of `max_rounds_per_pr` too.
  So does a thread fix's head (below).
- **CI fixes** (`pr-followup`, kind `ci`): a readiness decision (a
  completed check run or the backstop) of an agent PR whose expected
  checks all completed and one of whose `policy.readiness.ci_checks`
  concluded `failure` or `timed_out` (a reviewer's check never counts:
  its verdict starts its own follow-up) submits one follow-up run for
  that head, `<lead>-<workspace>-followup-<pr>-ci<sha8>`, and drafts the
  pull request for it, while no agent Task of the task or the PR is
  active (`tasks-active`; the next check run or backstop decides
  again). Its request quotes each failed check with its conclusion,
  check run id and page, and asks the agent to read the log (`gh run
  view --job <id> --log-failed`) and to fix a failure even in a file the
  pull request did not touch. A head is fixed once, whatever became of
  its run (`ci-fix-ran`); a new push is the next round. Once the PR's
  review-bot rounds, CI fixes' heads and thread fixes' heads reach
  `max_rounds_per_pr` no run starts, and the CI cap notice (`ci-cap`)
  is posted once per pull request instead (`ci-round-cap`). A review bot's request capped with
  CI fixes among its rounds posts the review-bot cap notice naming the
  failed CI checks too (`review-cap:ci`). The readiness read loads the PR's
  linked task (agent, labels, cores and memory, account) and the
  accounts off only when such a check failed or a review bot's thread
  is unresolved (a thread fix, below). The run renders the
  `pr-followup` template, its Event `check_run`, its Request the head's
  checks page.
- **Thread fixes** (`pr-followup`, kind `thr`): a readiness decision
  whose verdict waits on review-bot threads alone
  (`review-follow-up-pending`, every pending bot's latest review without
  findings it acts on, no review of a bot with findings still waiting
  for its follow-up) submits one follow-up run for that head,
  `<lead>-<workspace>-followup-<pr>-thr<sha8>`, and drafts the pull
  request for it, as a CI fix does. It answers the unresolved threads a
  review follow-up left open, which no review event would start again
  (a later review of the same bot approved). A failed CI check is the
  head's fix first. A head is answered once: once its thread fix ran,
  whatever became of it, its threads alone no longer hold the verdict,
  as a review whose follow-up ran no longer does. At
  `max_rounds_per_pr` no run starts and the threads are the ROUND LIMIT
  REACHED verdict's. A review bot's request capped with thread fixes
  among its rounds posts the review-bot cap notice naming the unresolved
  review-bot threads (`review-cap:threads`, or `review-cap:ci-threads`
  with CI fixes too). The readiness read loads the PR's linked task when
  a review bot's thread is unresolved too. The run renders the
  `pr-followup` template, its Event `pull_request_review_thread`, its
  Action `unresolved`, its Request the pull request's files page, and
  its request lists each thread's link.
- **A review check left unfinished**: a `pr-review` run can end,
  Succeeded or Failed, without posting its review or completing its
  `review/<reviewer>` check run, which then holds the readiness gate
  (`checks-unfinished`) for good. When the run observer sees a review
  run's Task end, it queues one `complete-review-check` for that run and
  head (its key names both, so a re-observed end queues nothing more).
  A review the subscription limit stopped is the limit restarts': the
  restart pass queues the same action when it gives up on the review or
  cannot name its restart, with the stopped Task's end.
  When written, it reads the pull request and the check's runs on that
  head fresh, as the App: if the pull request is still open on that head
  and the check's latest run is unfinished and started before the Task
  ended (a later one is a newer review's), it posts a notice on the pull
  request (kind `review-unfinished`: how to re-review the head) and then
  completes that run as `failure`; otherwise it writes nothing. A Task
  deleted before the observer saw it end (Hollingsworth's succeeded-task
  cleaner) queues nothing.
- **Marking a follow-up's draft ready**: the conversion records the draft
  as Gordon's (`pull_request_drafts`, written before each attempt of the
  mutation) and drafts nothing once its run has finished. When a
  follow-up's Task Succeeds, the run observer queues one `mark-ready` for
  that run (its key names the run, so a redelivered or re-observed end
  queues nothing more); it marks the pull request ready (GraphQL
  `markPullRequestReadyForReview`, as the App with the conversion's
  scope) only if the record is there, the pull request is still an open
  draft and no other follow-up of it is active or queued, then clears the
  record it read. A Failed follow-up leaves the draft and the record, and
  its failure notice says the pull request is left a draft. A follow-up
  that ends unseen (its Task deleted before the observer saw it finish:
  Hollingsworth's succeeded-task cleaner deletes Succeeded `pr-followup`
  Tasks every 10 minutes, faster than an observer pass can lag) or
  stopped (cancelled, retracted, delivered into a live run) queues
  nothing at its end; the reconciler's draft sweep
  (`lifecycle.DraftSweep`, each `GORDON_RECONCILE_INTERVAL`) queues the
  `mark-ready` for those: a draft record whose pull request's latest
  follow-up finished, its last observed phase not Failed, and has no
  follow-up unfinished, both the run's end and the record older than
  `lifecycle.DraftSweepGrace` (2m), gets one `mark-ready` on that run's
  generation, keyed by the run and the record's time, decided when
  written as above. A draft the
  owner made has no record and is never marked ready. Every fresh read of
  the pull request (a routed event's, the readiness gate's, the sibling
  reads) clears the record of a merged or closed pull request without a
  write, and of one found ready (the owner marked it ready by hand) once
  the record is older than the read by `worker.DraftClearMargin` (2m), so
  a read racing Gordon's own conversion leaves it. Known races: a request
  decided while the pull request was still a draft, in the instant before
  it was marked ready, runs on a ready pull request (it queued no
  conversion, and its end finds no record); and an owner who marks the
  pull request ready and back to a draft within the margin keeps Gordon's
  record, so the next follow-up's success marks it ready.
  Gordon reads no `kelos:follow-up` label: a draft carrying it is the
  owner's, never marked ready by Gordon. The agent does not mark the pull
  request ready, so the pr-followup prompt needs no `Draft label` or
  `Fix suggestions label` line.
- **Fix suggestions**: a review bot's suggestions (its
  `suggestions_pattern`), not only its blocking findings, start a
  follow-up, and the readiness gate waits for it, only on a pull request
  linked to a task whose fix-suggestions flag (`tasks.flag_fix_suggestions`)
  is on and that has not reached its suggestions cap (its cap notice); a
  pull request linked to no task never counts them. On a capped pull
  request the suggestions left unaddressed are its round limit
  ("Readiness") while the flag is on, and nothing once the owner turns it
  off. The flag is the owner's preference and only the owner changes it:
  the `set-fix-suggestions` command ("Task commands"; the web app's
  `setFixSuggestions` mutation), both ways, at any time. A new task row
  takes its project's `fix_suggestions` setting (on by default, and on for
  a project without settings, "Project settings"); no cap touches it. The v2 migration
  `0017_fix_suggestions` adds the flag and the project setting and
  backfills both ON: every task row and every project that exists when it
  runs. An open pull request whose task's flag the old label did not
  carry (the label removed by hand, or never put on) therefore starts
  having its suggestions fixed with its next suggestions-only review, up
  to its own suggestions cap (`suggestions_max_rounds`); one already
  capped under the label stays capped (its cap notice). The owner turns
  the flag off for one task with `set-fix-suggestions`
  (`{"command":"set-fix-suggestions","fix_suggestions":false}` on
  `POST /v2/tasks/{id}/commands`, or the web app's
  `setFixSuggestions(id, key, on: false)`), and for the new tasks of a
  project with its `fix_suggestions` setting (`PUT
  /v2/projects/{name}/settings`, "Project settings"), which changes no
  existing task's flag. The `kelos:fix-suggestions` pull request label is
  deleted from the repositories, and `policy.fix_suggestions_label` is
  no longer read: a label of that name, put back by hand, changes
  nothing.
- **Reviews** (`pr-review`): once a review run is submitted, Gordon's older
  runs of the same pull request and reviewer are cancelled (a queued
  submission is never created) and the unfinished review Tasks of that
  pull request and reviewer created before it are deleted; a limit restart supersedes nothing. A skipped PR's
  required checks are posted completed `skipped`, once per head. A PR
  whose author is in `review_skip_authors` is skipped; so is a non-draft
  PR whose author is in `pull_request_authors` and whose head branch,
  in the PR's own repository, starts with `image-build/` or `onboard/`
  (`skip-branch`; a fork's branch of that name is reviewed). The
  `kelos:no-review` label and `policy.no_review_label` are not
  read: the label adds no trust, since whoever can push such a branch
  can label its PR.
- **Conflicts** (`pr-conflict`): the conflict reconciliation
  queues each confirmed conflict as a synthetic `pull_request` delivery
  (action `gordon-conflict`, which only a synthetic delivery is routed
  with); the router re-reads the pull request and submits
  `grdn-<task>-<workspace>-conflict-<PR>-<base8>-<head8>` (past the
  63-character limit, the workspace's 8-hex SHA-256 code in place of the
  workspace; on a branch other than `kelos/task-<Gordon id>`,
  `notask-<route hash>-conflict-<PR>-<base8>-<head8>`) while it is still the
  same open agent PR in conflict on the same base and head (a moved
  episode is stale, mergeability still computing a retry), on the head
  branch, in the variant of its linked task (below; a pull request linked
  to no task is no agent's to fix: the scan skips it and the router
  ignores it, `no-linked-task`), with the follow-up execution profile, and announces it on the pull
  request once submitted: a short `conflict-started` notice saying an
  agent is resolving the conflicts, naming the Kelos Task (a limit
  restart posts none). An episode whose run finished is run again only
  once its Task is gone (its TTL).
  A conflict whose head has an unsettled speculative resolution (Sibling
  pull requests, below) is not queued: its replay or fallback brings in
  the sibling's merge, and the scan counts it as unknown.
- **A run on a pull request takes its linked task's fields**, never the
  pull request's labels: Gordon links an agent pull request to its task by
  its `kelos/task-<Gordon id>` head branch (`task_pull_requests`). After the
  fresh pull request, the worker reads the task's row (`tasks.agent`), its
  project's default agent (`project_settings.default_agent`, the project
  being the repository's, or the conflict Workspace's; without a settings
  row the global implementation agent, `global_settings.default_agent`,
  see "Default agents") and the task's
  fresh labels (a key naming no task has none); a failed
  read retries the delivery. A follow-up or conflict runs as the row's
  agent, else the project's default agent, else `default_variant` (a name
  that is no configured variant falls through); a follow-up on a pull
  request linked to no task (opened by hand on another branch) takes the
  project's default agent. The task row's cores and memory choices,
  else the default ones, select the cores and the memory limit of
  follow-up, review and conflict runs (`core_choices`, `memory_choices`;
  "Cores and memory choices"), and its account choice their credential
  ("Subscription accounts"). A branch naming a
  task whose row belongs to a project of another repository (none of the
  routing projects of the pull request's repository) takes nothing from
  it: neither its row's agent, fix-suggestions flag and cores and
  memory choices nor its labels
  (the worker logs `linked task belongs to a project of another
  repository: ignored`), so the run is the project's default agent's, with
  no cores or memory selected and suggestions not counted, as on a pull request
  linked to no task. The
  retired `kelos:<variant>` pull request labels (deleted from the
  repositories) and `policy.variant_label_prefix` are not read: two of
  them on a pull request are no conflict.
- **Failed PR runs**: a Failed `pr-followup` or `pr-conflict` run gets a
  failure notice on its pull request (its
  Task's status message and the link to its task's page only on a private repository).
  Such a `pr-followup` or `pr-conflict` run of a task (its identity's
  Gordon id, or its `kelos/task-<id>` branch) has this notice offer the
  `restart` command before the manual retry. A Task the subscription limit stopped is never
  reported failed, on a pull request or a task: the limit restarts
  take it.
- **Limit restarts** (`limit-restart`): each reconcile,
  Gordon's failed runs of the configured projects are decided once: a Task the subscription limit stopped (the agent image's
  `limit-resets-at`/`limit-type` outputs, or the agent's "hit your ...
  limit" answer) is restarted as `<name>-retry<n>` (its spec, labels,
  correlation and Gordon annotations, its model, image and credentials
  re-pinned to its variant's current ones as under "Subscription
  accounts", `kelos.spe.quebec/limit-restarts`
  and `limit-restart-of`) `GORDON_LIMIT_RESTART_GRACE` after the reset, as a
  run of the stopped run's generation (submitted through the outbox, its
  limits and held branch, followed by the observer, stopped by a cancel),
  once no Task of its group (the task, the reviewer's pull
  request, the pull request's follow-ups) is pending or running; older
  stops of the group are superseded, and after `GORDON_LIMIT_RESTART_MAX`
  restarts the task, or the pull request of a PR follow-up or
  conflict, gets the gave-up notice. A task run's
  restart gets the reaper's restart notice and a start notice; a PR
  follow-up's or conflict's nothing on the pull request.
- **Run completions**: the observer records every run generation it sees
  finish in `run_completions` (family, project, Task uid, phase,
  completion time and the Task's outputs, the agent's `response` left
  out of them, and `credential`, the credential Secret its run's profile
  names; and its end: the Task's status `message`, the agent's final
  answer as `response`, its last `store.MaxCompletionResponse` bytes,
  `started_at`, the Task's creation, and `head_sha`, the head its run
  worked on), once: the usage accounting's (Gordon 10) input, the web
  app's account limits (`accountLimits`: a failed completion carrying
  `limit-type` or `limit-resets-at` is a limit stop on its credential)
  and a run's end on its task page (`Run.end`).
- **Merge-close** (`merge-close`): a merged agent PR marks its
  task done, takes the lifecycle labels off and posts the merged notice;
  then, when the task's thread has a message (an imported comment, an
  agent's reply or the owner's message sent through Gordon, its Markdown
  rendered; never a notice Gordon recorded) whose first line is an after-merge
  heading (a line ending with a colon, "Once the PR is merged, run:",
  "After merge:", or the phrase alone, "Post-merge"; a sentence such as
  "After merging I will watch the deploy" is not one), Gordon reposts the latest one, linking
  the PR and the task's page in the web app (none without
  `GORDON_WEB_URL`), with its HTML comments dropped so a marker in
  them is never read as Gordon's. A steps message is reposted once
  (`<!-- gordon:merge-steps comment=<id> -->`, or `entry=<id>` for a
  message Gordon recorded), the marker read only in a notice Gordon
  recorded: a later PR of the task merged without new
  steps reposts nothing.
- **Recovery**: with `GORDON_GITHUB_RECONCILE_INTERVAL`, missed owner
  requests, review-bot findings and merge-closes are queued again (see
  the variable). Their request keys are the webhooks', so nothing is
  answered twice.
- Every write first reads what it changes; a notice is found again, on a
  comment by a pull-request author (the App's bot or a Workspace token's
  user): by the comment `notice_posts` recorded for it, or its exact text
  since a post whose answer was lost, so it is never written blind. A
  marker, or a notice any other writer posted, counts for nothing.

### PR readiness

`pr-readiness` is a
model-free family decided from fresh state, its writes through the
outbox. A completed `check_run` (every open candidate on its head; the
deliveries must be mirrored to the receiver) and the readiness backstop
(`GORDON_READINESS_RECONCILE_INTERVAL`) queue a decision; each reads the
pull request (files, mergeability, creation time) and, with review bots,
its reviews and conversation with the App's read token; its head's check
runs, commit date (only when a CHECKS MISSING notice may be due) and, with
review bots, review threads as the App, with narrower read scopes; the Kelos Tasks of the
repository's Workspaces and of the task (`list` on `tasks`), the task
with its label creators, its thread's messages (Gordon's transcript)
and, with ntfy, whether the head was delivered (`ntfy_sends`). The
routing configuration's `policy` carries it: `ready_to_merge_label`,
`round_limit_label`, `pr_readiness` (must be `true`: the pr-open
notice's promise) and `readiness` (`ci_checks` per
repository, a repository without an entry is refused; `cubic_repos`,
`settle_seconds`, `missing_check_minutes`, `merge_method`, `notify`).

- **Verdict**: an open, non-draft, mergeable head whose check runs are all
  complete and settled, whose CI and applicable reviewer checks
  (`review/<reviewer>` of the reviewers the review family starts on its
  files) passed, with no active Task of its task or reviewing, following
  up or fixing a conflict of the PR (Gordon's queued runs included) and no
  bot review waiting for its follow-up, is ready. Findings a round limit
  left unaddressed (`max_rounds_per_pr`, the suggestions cap notice while
  the task's fix-suggestions flag is on), a
  failed reviewer check among them, are the ROUND LIMIT REACHED verdict
  instead: never notified nor merged. A head whose CI check failed is
  not ready (`checks-unacceptable`) and may get a CI fix (above).
  A head held by review-bot threads alone may get a thread fix (above).
- **Writes**, each found again before it is made: the PR CREATED notice
  if missing (first), READY TO MERGE / ROUND LIMIT REACHED once per head
  (the deduplication key, before the labels), CHECKS MISSING once per head
  after `missing_check_minutes`, the verdict labels (the other verdict's
  off, then the verdict's own on; a not-ready head takes a verdict label
  off; no `action-needed`), the ntfy send of a ready head
  and, on a task carrying the `auto_merge_label` its
  `auto_merge_label_creator` created, the merge (`PUT .../merge` with the
  head SHA pinned and `merge_method`, its own Contents and Pull requests
  write token). An announced head is notified and merged only once the
  full gate passes again. A head counts as announced only through the
  notice entry Gordon recorded on the task's thread.
- **ntfy**: under the task's lock, a `pending` row in `ntfy_sends` (the
  task, the head, the attempt number) before the send, its outcome
  `delivered` after it or `failed` on a failed send (retried); each
  outcome write is tried three times. One send whose outcome was
  never recorded stops every later send of the head, since it may have
  been delivered.
  Redirects are never followed (the token stays on the configured host).
- **Merge**: a merged, closed or pushed-since PR is left; a
  merge GitHub declines (403, 405, 409, 422) gets AUTO-MERGE REFUSED on
  the task once per head, quoting GitHub's answer, and the next scan
  tries again; a rate limit or 5xx is retried; an ambiguous merge is
  recovered by reading the PR.
  The owner's merge (`merge-now`, the `merge` command) is the same
  pinned merge; GitHub's refusal of it gets MERGE REFUSED instead
  (notice `merge-now-refused`), and nothing tries it again.
  Each distinct answer is reported, not only the head's first, so a
  merge sent again and refused for another reason gets its own notice.
- **Sibling pull requests** (migration `0012_pull_request_files`): each
  agent pull request Gordon reads is recorded with its state and, from a
  read with files (opened, synchronize, ready for review, readiness), its
  changed files. When two open pull requests of subtasks of the same
  parent change a common file, the parent gets one SIBLING PULL REQUESTS
  OVERLAP notice per pair, and the later one's merge when green waits
  (MERGE WHEN GREEN WAITS on its task, once per head) until the earlier
  one is merged or closed, or its task is done, won't do or back in the
  backlog, unless a trial merge of the two heads is clean (next item).
  Earlier is the scheduler's order: blocked-by among the
  siblings, then position, then id; a cycle is cut in position order, so
  the first one never waits. Only Gordon's merge waits: labels, the ready
  notice and a merge by hand are unchanged. A merged or closed pull
  request queues a readiness decision of its siblings' open ones, and a
  readiness read re-reads an overlapping sibling still recorded open, so
  a missed event never holds a merge for good. The web app marks the
  subtasks whose pull requests overlap (`ScheduleNode.overlapsWith`).
- **Sibling trial merges and branch updates** (migration
  `202612141817_sibling_merges`): before the later head waits, Gordon
  tries the merge of the two heads (`trial-merge`, once per pair of heads,
  only for a head ready and asking for merge when green). GitHub's merges
  API takes only a branch as its base, so the trial creates a `[skip ci]`
  commit of the later head's tree on that head, a short-lived branch
  `gordon-trial-<pr>-<head8>-<sibling>-<sibling head8>` at it, merges the
  earlier head into it (201 clean, 409 conflict, any other refusal failed)
  and deletes the branch, even after the attempt timed out or was
  cancelled. A clean trial lifts the wait; a conflict or a
  failure keeps it and posts MERGE WHEN GREEN WAITS; while the trial is
  queued the merge waits silently. A sibling head not read fresh is not
  tried and holds.
- Once an overlapping sibling pull request merged, each open sibling pull
  request changing a common file gets an `update-branch` (once per pull
  request and merged sibling): unless the head already holds its base
  branch (compare, `current`), GitHub's update-branch pinned to the head
  merges the base into it (`updated`), so its checks run again; a 422 on
  an unmoved head is recorded `conflict` and left to the conflict run,
  another refusal (a workflow file) `refused`. Gordon's merge when green
  waits for a branch update queued and not recorded, and for one GitHub
  accepted until its push lands (at most `route.BranchUpdateLanding`).
  The push of an accepted update starts no reviewer when it brings in
  only the base and every review check the pull request expects passed on
  the head it updated: each is posted skipped, naming that head;
  otherwise it is reviewed as any push. Only the base: a merge commit
  whose first parent is the head Gordon updated, whose second is on the
  base branch, and which changes, against that second parent, exactly the
  files the updated head changed, each with the updated head's status
  and blob or, for a file the base changed too, the same hunks (compared
  without their line numbers), and a renamed file renamed from the same
  path; a
  listing GitHub truncates, or a shared file whose blob differs and has
  no patch, is reviewed. A head that moved after an
  ambiguous update is not taken for Gordon's: its push is reviewed.
- Both write through the outbox (keyed by the pull request, its head and
  the sibling's head or merged pull request), need `contents` and `pull
  requests` write (the merge's token), are held back (deferred, not
  failed) while the conflict runs fill `GORDON_CONFLICT_MAX_RUNS` or the
  core budget is below `GORDON_CONFLICT_RATE_FLOOR`, and once recorded
  queue a readiness decision of the head.
- **Speculative conflict resolution** (migration
  `202612152307_sibling_resolutions`), only while the dispatch file has
  the `pr-conflict-sibling` template: when the earliest sibling holding a
  head's merge has a `conflict` trial with it (not `failed`) and its task
  is ready to merge, Gordon starts the resolution of that pair of heads,
  once (`sibling-resolve`): a branch
  `gordon-resolve-<pr>-<head8>-<sibling>-<sibling head8>` at the head,
  then a `pr-conflict` run named `<lead>-<workspace>-resolve-<pr>-<sibling
  head8>-<head8>` on that branch, from the template (fields `sibling`,
  `sibling_url`, `sibling_head`, `side_branch`, and `head_sha` the head it
  starts at), which merges the sibling's head into it, resolves the
  conflict and pushes there, never to the pull request. GitHub refusing
  the branch settles it `failed` and queues a readiness decision of the
  head, as any fallback does (below). Its run is decided from a synthetic
  delivery (`gordon-sibling-resolve`) against the fresh pull request,
  stale once its head moved.
- While that resolution is not settled, the head is not branch-updated
  after the sibling's merge (its merge when green waits), and the conflict
  reconciliation leaves its conflict alone. Once the sibling merged,
  `sibling-replay` waits for the run to end, then checks that the
  sibling merged with the head the run used, the pull request is still at
  its head, and the side branch moved and holds both heads. Gordon
  squash-merges, so the base holds the sibling's change but not its head,
  and GitHub's update-branch would redo the conflict the run resolved: the
  replay instead creates a commit of the base tip's tree whose parents are
  the tip and the sibling's head (it changes nothing, and records that the
  base holds that head), merges it into the side branch (the merges API),
  and fast-forwards the pull request's branch to that merge (a ref update,
  not forced): one push, `replayed`, reviewed as any push (it carries
  agent code, and no branch update is recorded for it). The pull
  request's diff against its base is then its own change plus the
  resolution. When the base moved on past the sibling's merge, the merge
  brings that in too; a change of it conflicting with the resolution
  refuses the merge (409).
- Any check that fails, or a write GitHub refuses (the merge's 409, a
  refused fast-forward, a workflow file the App may not write), settles
  the resolution `failed`; a push to either pull request, a sibling closed
  or merged with another head settles it `discarded` (`sibling-discard`,
  once its run ended). Both delete the side branch, queue a readiness
  decision of the head (its branch update follows, and its conflict run
  on a conflict), and kick the conflict reconciliation of the base.
  A replay deletes the side branch too. A side branch whose pull request
  closes or merges before either stays until deleted by hand.
- The three write through the outbox, keyed by the pull request, its head
  and the sibling's head, with the trial merges' `contents` and `pull
  requests` write.

### What the GitHub families need

| Family | Needs |
|---|---|
| `pr-followup` | dispatch config and Task `create`; the App; Tasks without the `pr-task-dedup`, `review-round-cap` and `announce-github-start` init containers; the GitHub reconciliation |
| `pr-review` | dispatch config and Task `create`; the App; `list` and `delete` on `tasks`; Tasks without the `pr-task-dedup` and `pr-review-supersede` init containers |
| `pr-open` | the task rows |
| `merge-close` | the task rows; the GitHub reconciliation |
| `pr-conflict` | dispatch config and Task `create`; the App; Tasks without the `announce-github-start` init container; the conflict reconciliation |
| `limit-restart` | dispatch config, Task `create` and `list`; the task rows |
| `pr-readiness` | the App; Task `list`; the readiness backstop; `pr_readiness` and `readiness.ci_checks` in the policy; `check_run` deliveries mirrored; with `readiness.notify`, the ntfy publisher |

## Worker replicas

The worker runs as several replicas (each its own `GORDON_WORKER_ID`,
the pod name) on one database, and a rollout adds one more for a while.
Every loop below is safe with any number of them: none performs an
external write twice.

- **Inbox.** Claims take disjoint rows (`FOR UPDATE SKIP LOCKED`), each
  under a lease token every completing write matches. Two deliveries
  about one task are decided as one process decides them at
  `GORDON_WORKER_CONCURRENCY` above one: in either order, with the
  exclusion at the commit (an owner request's `requests` key, the run
  row lock and the conditional run upsert, the task row lock), so a run
  is recorded once and a second one's submission is dropped.
- **Outbox.** Claims are disjoint and fenced the same way; an action is
  unique per `(inbox_id, key)`, so a pass that queues a deterministic key
  on two replicas queues it once. An ambiguous action, or one whose
  worker died, is recovered before any retry. Kelos creates hold the
  admission lock and look the Task's name up first; a merge is pinned to
  the head and found merged on recovery; notices are posted under the
  target lock after a second look; ntfy and web pushes reserve their send
  (`ntfy_sends`, `web_push_sends`) before sending.
- **Reconciler passes** (every `GORDON_RECONCILE_INTERVAL` on each
  replica). Queue upkeep is conditional updates on the database clock.
  The observer reads every run on every replica: its hooks before the
  record are idempotent (keyed actions and entries), the run's status
  change is skipped once another replica recorded the run finished, and
  the hooks after the record (the review check, the freed slot) and the
  ended count follow only the replica whose record finished the run.
  The limit restarts claim a run with a conditional update; the slot,
  steps and subtask wakes queue synthetic deliveries by deterministic key
  (a wake fires from its row's `pending` state under a row lock); the
  alert pass holds its advisory lock; the global Session's replacement is
  keyed by revision and template.
- **Other loops.** The GitHub reconciliation and the readiness backstop
  queue synthetic deliveries by deterministic key. The conflict
  reconciliation runs one pass at a time across replicas (an advisory
  lock on a session of its own, `gordon/conflict-pass`), so two passes
  never fill the same room under `GORDON_CONFLICT_MAX_RUNS`; a kick is
  heard only by the replica that decided the push. The image build
  scheduler holds the `image-builds` lease, run streams their own leases
  ("Run events"), the builder probes their advisory lock. Rate limit
  readings are written newest first, never summed. The MCP server keeps
  no session in memory: either replica answers any request.
- **Per process, so multiplied by the replicas**: `GORDON_WORKER_CONCURRENCY`,
  `GORDON_PROJECT_LIMIT`, `GORDON_UPSTREAM_LIMITS` (reads and actions in
  flight), the long-running budget, `GORDON_RUN_EVENTS_FOLLOWERS` and
  the MCP server's in-flight caps. The Kelos variant limits and the
  conflict runs' cap are the database's, whatever the replicas. Each
  replica also runs its own periodic passes: the GitHub listings of the
  GitHub reconciliation, the readiness backstop and the conflict
  reconciliation, and the observer's Task list, double with two
  replicas; the decisions they lead to do not (their delivery keys
  deduplicate them). Prometheus counters are per pod: `sum()` them, but
  not the queue gauges, which every pod reports for the whole database.

On SIGTERM `/readyz` answers 503 and the loops claim nothing more. Work
in flight runs for `GORDON_SHUTDOWN_GRACE`; work still running then is
cut and handed back, on a context of its own for up to 3 s: an inbox
item is released due at once, its attempt not counted
(`gordon_inbox_retries_total{reason="shutdown"}`), and an action is
recorded ambiguous, recovered after its backoff by whichever worker
claims it. Run streams and the image build lease are released; session
advisory locks go with their session. Only a hand-back the database
refuses leaves a row leased until `GORDON_LEASE_TTL`.

Database connections: each pool grows to `max(4, CPUs of the node)`
(pgx's default; a `pool_max_conns` parameter in the URL caps it), and
each worker also opens one session outside the pool per lock it holds
(admission, target or conflict pass): at most
`GORDON_WORKER_CONCURRENCY` plus one. The worker role's connection limit
must cover every worker pod of a rollout (replicas plus the surge), each
at its pool plus those sessions.

## Probes and metrics

Each admin path below (`/healthz`, `/readyz`, `/metrics`) is also served
under `/v1/` (`/v1/healthz`, `/v1/readyz`, `/v1/metrics`) with identical
behaviour.

- Liveness `GET /healthz` (200 while the process serves).
- Readiness `GET /readyz`: 503 while draining (after SIGTERM), when the
  database does not answer, or when either migration track is behind the
  binary. `web` checks no database (even with the API on): 503 `web app
  not built` when the image embeds no app (a binary built without `npm
  run build`), otherwise ready until it drains.
- `GET /v2/health` on the receiver's v2 listener (`GORDON_V2_LISTEN_ADDR`),
  not the public or admin one, without an identity: JSON `{"status","reason","api","build","schema","required"}`.
  200 `ok` when the database answers and both tracks (`schema.v1`,
  `schema.v2`) are at least `required`; otherwise 503 `unavailable` with
  `reason` `database unavailable`, `schema not migrated`, `schema behind`, or
  `busy` (more than four checks in flight). `schema not migrated` means a
  track's version table does not exist; any other failure to read it is
  `database unavailable`. `build` is the commit the image was built from
  (`-dirty` for a modified tree), else its module version, else `unknown`.
  Hollingsworth routes it to probes without forward-auth.

- `GET /metrics` (Prometheus; all labels from fixed sets):
  `gordon_intake_requests_total{source,result,reason}`,
  `gordon_decisions_total{source,family,outcome,executed}`,
  `gordon_decision_latency_seconds{source}`,
  `gordon_inbox_retries_total{source,reason}`, `gordon_inbox_failures_total{source}`,
  `gordon_deferred_total{queue,limit}`,
  `gordon_queue_depth{queue,state}`, `gordon_queue_oldest_age_seconds{queue,state}`
  (the actions queue's `pending` counts the actions the worker could claim, aged from when each became
  due, zero while in backoff; `held`, the pending actions waiting by design: held back by a limit (a held
  branch, a full concurrency limit) until their next attempt, aged from the hold's start, or waiting for
  their prerequisite, aged from their creation),
  `gordon_action_attempts_total{kind,result}`, `gordon_action_duration_seconds{kind}`,
  `gordon_action_latency_seconds{kind}`,
  `gordon_action_claim_latency_seconds{kind}` (time from due until claim: waiting for an outbox slot, or behind its `after_key`),
  `gordon_upstream_requests_total{provider,result}`, `gordon_upstream_request_duration_seconds{provider}`,
  `gordon_kelos_requests_total{op,result}`, `gordon_kelos_request_duration_seconds{op}`,
  `gordon_kelos_submissions_total{result}` (`created`, `recovered`, `collision`, `deferred-limit`,
  `deferred-branch`, `deferred-task`, `deferred-admission`,
  `deferred-repository` (a run whose Workspace's repository the App's installation cannot see yet, held
  queued with a notice on its task instead of a Task whose clone would fail),
  `refused`, `ambiguous`, `error`), `gordon_kelos_unstarted_tasks`
  (Tasks without a phase 15 minutes after their creation at the last admission check, not counted against
  their variant's limit), `gordon_run_observations_total{state}`,
  `gordon_reconcile_runs_total{result}`, `gordon_reconcile_duration_seconds`,
  `gordon_reconcile_last_success_timestamp_seconds`, `gordon_leases_expired_total{queue}`,
  `gordon_bodies_pruned_total`,
  `gordon_github_reconcile_runs_total{result}`, `gordon_github_reconcile_queued_total`,
  `gordon_conflict_reconcile_runs_total{result}`, `gordon_conflict_reconcile_queued_total`,
  `gordon_conflict_reconcile_deferrals_total{reason}` (`cap`, `rate_floor`: passes that held conflicts back),
  `gordon_readiness_reconcile_runs_total{result}`, `gordon_readiness_reconcile_queued_total`,
  `gordon_repository_not_installed{repository}` (1 for a configured repository the App's installation
  could not see at its last scan, GitHub's 422 "does not exist or is not accessible to the parent
  installation": a project onboarded before its repository is created; the GitHub, conflict and
  readiness scans skip it, logging it at INFO once per pass, without counting an `error` pass; 0 once a scan lists it),
  `gordon_limit_restart_decisions_total{result}` (`restarted`, `superseded`, `gave-up`, `name-too-long`, `none`),
  `gordon_task_sync_runs_total{result}` (`ok`, `error`, `skipped`: another replica's pass was running), `gordon_task_sync_changed_total`,
  `gordon_mcp_tool_calls_total{tool,result}` (a tool name or `other`; `ok`, `invalid`, `refused`, `not_found`, `unavailable`),
  `gordon_run_stream_follows_total{result}` (`ended`, `error`, `lease_lost`, `stopped`), `gordon_run_streams_pruned_total`,
  `gordon_run_streams_waiting{class}` and `gordon_run_streams_waiting_oldest_age_seconds{class}` (`task`, `other`,
  `backfill`: the streams a claim could take now and the longest wait of each class; see "Run events"),
  `gordon_agent_session_requests_total{op,result}` (`put`, `get`, `latest`, `ask_put`, `ask_latest`, `ask_token`; `ok`, `invalid`, `refused`, `not_found`, `unavailable`), `gordon_agent_sessions_pruned_total`,
  `gordon_agent_message_requests_total{result}` (`ok`, `invalid`, `refused`, `not_found`, `unavailable`),
  `gordon_runs_ended_total{family,phase}` (`Succeeded`, `Failed`, `gone`: its Task deleted before it was seen
  finish), `gordon_review_run_checks_total{result}` (each ended review run's `review/<reviewer>` check on its
  head: `completed`, `unfinished`, `missing`, `error` when unread; `unfinished` and `missing` also log
  `review run ended with its check unfinished` with the run, repository, PR, head and phase),
  `gordon_check_runs_open_too_long{kind}` (`review`, `other`: check runs the readiness gate last read
  unfinished on a head within the last hour, started over an hour ago),
  `gordon_ask_oldest_open_age_seconds{kind}` (`ask-session`, `chat-session`:
  the oldest ask still tried, neither answered nor dead-lettered; see "Ask lane"),
  `gordon_ask_stall_notices_total` (asks whose task got a no-reply notice),
  `gordon_web_request_duration_seconds{route,method,status}` (`web` only: both its listeners' requests, event streams
  excluded; `route` is `app` (the app's files and pages), `graphql`, `attachment`, `upload` or `api_other`
  (an unknown `/api/` path); `method` `GET`, `HEAD`, `POST` or `other`; `status` `2xx`, `3xx`, `4xx` or `5xx`),
  `gordon_web_streams_total{route,status}` and `gordon_web_streams_open{route}` (`web` only: the event
  streams, `task_events` and `graphql_stream` (a GraphQL operation POSTed for server-sent events), ended and open;
  long by design, so counted apart from the histogram; a refused stream ends at once with its `4xx` or `5xx`),
  `gordon_web_streams_refused_total{route}` (`web` only: the event streams, `task_events` and `graphql_stream`,
  refused 503 `busy` because all 16 stream slots were taken),
  `gordon_alerts_received_total{status}` (`receiver` only: the alerts of each Alertmanager notification stored,
  counted once, by `firing`, `resolved` or `dropped` (failed the sanitizing); see "Alert triage"),
  `gordon_alert_causes_queued` (causes waiting for a triage batch after the last alert pass),
  `gordon_alert_triage_runs_dispatched_total` (batches queued, one triage run each),
  `gordon_alert_triage_deferrals_total` (alert passes that held due causes back at the daily run limit),
  `gordon_alert_triage_passes_total{result}` (`ok`, `error`),
  `gordon_alert_comments_total{kind}` (`alert-fired`, `alert-resolved`, `alert-limit`, `alert-summary`,
  `alert-batch-done`: the comments the alert pass recorded),
  plus the Go and process collectors. `gordon_action_attempts_total`'s
  `kind` includes `assign`, `sync-label`, `cancel-run`, `retract-run`, `supersede-reviews`, `notify`, `merge-pull-request`, `merge-now`, `close-pull-request`, `create-push-task` and `create-major-task`.

Suggested alerts: `gordon_queue_oldest_age_seconds{state="pending"}` above
the retry cap,
`gordon_queue_oldest_age_seconds{queue="actions",state="held"}` above the
longest agent run (a hold that never lifts),
any `gordon_queue_depth{state="failed"}` (a dead-lettered
action counts there for `GORDON_DEAD_LETTER_RETENTION` after it failed) or
`{queue="actions",state="ambiguous"}`, reconciliation not successful for
several intervals (`gordon_github_reconcile_runs_total{result="error"}`,
`gordon_conflict_reconcile_runs_total{result="error"}` and
`gordon_readiness_reconcile_runs_total{result="error"}` too, once on, and
`gordon_task_sync_runs_total{result="error"}`),
`gordon_repository_not_installed` at 1 for a couple of hours (a configured
repository never created or added to the App), a rising
`gordon_run_stream_follows_total{result="error"}`, `gordon_limit_restart_decisions_total{result="gave-up"}`,
any `gordon_intake_requests_total{result="unavailable"}`,
any `gordon_review_run_checks_total{result=~"unfinished|missing"}` or
`gordon_check_runs_open_too_long{kind="review"}` (a reviewer exited without
completing its check),
`gordon_kelos_submissions_total{result="refused"}` (the Kelos API refused
a submission's request: the lookup or the admission list before the
create, through RBAC or authentication, or the create, admission included),
`gordon_ask_oldest_open_age_seconds{kind="ask-session"}` above the
Sessions' longest `turn_timeout_seconds` (an ask no turn ever answered),
`gordon_run_streams_waiting_oldest_age_seconds{class="task"}` above a
minute (a task run the owner waits on shows no output),
`gordon_alert_triage_passes_total{result="error"}` rising, and
`gordon_alert_causes_queued` above zero for hours (the alert triage held
at its daily limit).

## The /v2/ listener

`/v2/` authenticates only through Authentik forward-auth: Gordon verifies
no token. The gateway sets `X-authentik-username`, and the receiver trusts
it because only the gateway's proxies (and Gordon's own pods) can reach
`GORDON_V2_LISTEN_ADDR`; keep that NetworkPolicy in place, or any pod that
reaches the port can name itself the owner. Every route but `/v2/health`
needs exactly one non-empty `X-authentik-username` naming
`policy.owner` (the name Vikunja signed in with through Authentik), checked before the route's in-flight cap; refusals are
`{"error"}`: 401 `no authenticated identity` without it (or with several),
403 `forbidden` for anyone else, 503 `v2 API not configured` while
`GORDON_ROUTING_CONFIG_FILE` is unset. An edit records the caller
(`updated_by`). Agents get no `/v2/` access through this; one that needs
it later gets its own Authentik identity.

## Project settings

Each configured project has a `project_settings` row: its default agent,
mode (`ask` or `do`), effort (empty: the agent's own), reviewer
names, concurrency slots (0: unbounded), the fix-suggestions flag its
new tasks take ("GitHub lifecycle") and its auto-merge setting (below).
At start the worker seeds the
row of every project of the routing configuration that has none: the
global implementation agent when it is a configured one (see "Default
agents"), else the
project's `auto_assign_variant` (else `default_variant`), and that variant's
effort, mode `ask` (a project without an `ask_session` creates its
tasks in `do`), the common reviewers then the project's stack reviewers,
the agent's variant limit from the dispatch configuration's `limits`,
fix suggestions on, and auto merge following the global setting.
It never rewrites a row, so an edit survives restarts and configuration
changes; a project removed from the configuration keeps its row.
The mode and reviewers are stored only: routing, the review family and
the limits still read the configuration. The slots cap the parallel
chains of the project (`parallel_subtasks`, Chains above) and nothing
else: a sequential chain and every other run go by the variant limits.

Auto merge is a setting at two levels: the project's `auto_merge`
(`true`, `false`, or null to follow the global one) and the global
settings' `auto_merge` (`global_settings`, one row, v2 migration
`202612240425_auto_merge_settings.sql`, seeded on: the new-task form's
default before it). A `create-task` that does not say whether its task
takes auto merge takes the project's setting, else the global one, read
at the decision with the other defaults: the web app's form and quick
add start from it (`newTaskOptions.defaultAutoMerge`), and an agent's
`create_task`, `create_subtasks` and `file_triage_task`, which never
say, take it. It gives the task the trusted auto-merge label only while
`auto_merge_label` and its creator are configured; without them it is
ignored, where an explicit `auto_merge` is refused.

### Default agents

Three default agents, each set in the global settings and, for chat and
planning, overridden per project (v2 migration
`202612282247_agent_defaults.sql`; every column NULL until the owner sets
it, so nothing changes before):

- The implementation agent: a new task naming none takes its project's
  `default_agent`. The global `default_agent` (`global_settings`) is what
  a project without a settings row takes, before its
  `auto_assign_variant` and `default_variant`, and what the seed gives a
  new project's row; an existing row keeps its own. A global agent the
  routing file no longer has is skipped.
- The chat agent: the Session that answers a task's `ask` and the
  project chat.
- The planning agent: the Session that answers a `plan-now` and the
  ask-first ask (the ask under `gordon-ask-first`).

A Session's agent is the routing file's, so the chat and planning agents
pick one of the project's ask Sessions (its `ask_session` and
`fan_out_sessions`) by the agent it runs, never an agent of their own.
Each is tried at two levels: the project's `chat_agent` / `plan_agent`
(`project_settings`), then the global one; a level naming an agent none
of the project's Sessions runs is skipped, and without either the
project's `ask_session` answers. An edit of a project's chat or planning
agent is refused unless one of its Sessions runs it; a global one need
only be a configured agent, since another project may have a Session on
it. The worker reads both levels with the fresh task of an `ask` or a
`plan-now` (`AgentDefaults`; a failed read retries the delivery), and the
ask's spec, its reply's author and its planning token take the chosen
Session's agent. A `fan-out` still asks every Session.

A task's conversation is the latest file Gordon stores for it (see "Ask
conversations"), not the Session's: whichever Session answers resumes
it, as far as its runner reads a file another runner wrote; the thread
(`read_transcript`) holds every earlier turn either way.

The web app's settings page sets them (`updateGlobalSettings`'
`agentDefaults` and `updateProjectSettings`' `sessionAgents`, each kept
when left out; given, it replaces each of its agents, one it leaves out
cleared), and shows each project's Sessions and the ones answering
now (`projectSettings`' `sessions`, `chatSession` and `planSession`);
`openProjectChat` names the chat agent's Session.
`globalSettings`' `defaultVariant` is the routing file's
`default_variant`, which the page names as what an implementation
agent of none falls back to.

`GET /v2/projects/{name}/settings` reads a project's row, `PUT` replaces it
with a JSON object of `default_agent`, `default_mode`, `default_effort`,
`reviewers`, `concurrency_slots`, `fix_suggestions` and `auto_merge` (a
boolean or null; all required), plus
optional `color` (omitting it preserves the stored color; an empty string
clears it), plus
optional `chat_agent` and `plan_agent`, which go together (omitting both
keeps the stored ones; one without the other is a 400; `""` follows the
global one; each must be the agent of one of the project's ask
Sessions, see "Default agents"). It takes nothing else and is at most 64 KiB. The edit is checked
against the routing configuration: a configured variant, an effort its runner
takes, configured reviewers each once, 0 to 100 slots, and a color that is
a lowercase `#rrggbb`, one of `violet`, `teal`, `orange`, `pink`, `blue`,
`green`, or empty. Both routes need
the owner's identity ("The /v2/ listener") and answer the stored row:
`{"project","color","default_agent","default_mode",
"default_effort","reviewers","concurrency_slots","fix_suggestions",
"auto_merge","default_cores","default_memory","chat_agent","plan_agent",
"updated_at","updated_by"}`
(`default_cores` and `default_memory` read only, `""` for none: see
"Cores and memory choices"),
where `updated_by` is the Authentik username of the last edit, empty for a
row not edited since its seed. Refusals are `{"error"}`: 400 an invalid
body or edit, 401 or 403 the identity, 404 a project without a row, 413 a
larger body, 503 when the routes are off, the database fails or four
requests are already in flight.

`GET /v2/settings` reads the global settings, `PUT` replaces them with
`{"auto_merge"}` (a boolean, required) and an optional `accounts` (the
subscription accounts' settings, see "Subscription accounts"; omitted,
the stored ones are kept), and
optional `default_agent`, `chat_agent` and `plan_agent`, which go
together (omitting all three keeps the stored ones; a partial set is a
400; `""` for none; each must be a configured agent), nothing else, at most 64 KiB,
last write wins, keeping the cores and memory defaults; both answer
`{"auto_merge","default_cores","default_memory","accounts",
"default_agent","chat_agent","plan_agent","updated_at","updated_by"}`
and share the project routes' identity check, bound and refusals (no
404: the row always exists; an invalid `accounts` is a 400 naming the
account).

The web app's settings page (`/settings/{project}`) edits the same row
through the web API's `updateProjectSettings` mutation, which runs the
`/v2/` route's checks and write (`internal/settings` `Apply`) as the web
role, with the owner as `updated_by`. The two differ in one thing: `PUT`
is last write wins, and the mutation, given the `updatedAt` its caller
read (`ifUpdatedAt`, which the page always sends), is refused with
`the settings were edited since you read them` when the row changed
since, writing nothing. See "Web API".

## Task transcript

Each task has a transcript: one ordered list of what happened on it, each
entry with its source (`vikunja`, `github`, `gordon`), kind, author and
time. Its `vikunja` entries (the task's creation, `task_created`, and
its Vikunja comments) were imported from Vikunja: nothing appends one
any more (Gordon takes no Vikunja webhook).
The worker appends, in the transaction that records a delivery's
decision and whatever the outcome, on an agent
pull request (an allowed author's `kelos/task-<Gordon id>` branch), each
posted comment and submitted review (`owner_message` by `github_owner`,
`review_verdict` for a review bot's review with detail `blocking`,
`suggestions`, `approve` or `unknown`, `agent_reply` by another allowed
author, `comment` otherwise) and its opening, reopening, merge or close
(`pr_event`). Database triggers append the run events (`run_event`:
`queued`, `started`, `succeeded`, `failed` or `stopped`, ref the Task name,
author the variant) and the subtask events on each parent (`subtask_event`:
`added`, `removed` or the subtask's new status, ref its Gordon id, body its
title). A `/v2/` command adds a `command` entry (source `gordon`, detail the
command and its arguments, `start claude-opus`, `set-relation blocked_by
12`, `set-flag local on`, `retract message 42`, `set-resources cores cores-8 memory default`, `set-account primary`, `set-account default`; an agent command's text and subtask title stay
out); a `/gordon` command comment is its comment's entry.
A `set-relation` that acted (an agent's too) also adds a `command`
entry to its other task's thread (key the command's and `/other`, detail
the inverse relation back, `set-relation blocking <the task's key>`). A
`create-task` has no task yet and adds nothing, unless it is branched
from a message: its parent's thread then gets the `command` entry (key
`command/project/<project>/web-<key>`, detail `create-task`, ref
`entry/<the message's entry id>`, body the title), its refusal notice
like any command's, and, once the task exists, a `subtask_event`
(detail `branched`, ref `task/<Gordon id>`, body the title, key the
command's and `/created`), by which the thread links the message to
its subtask. An `ask` is
an `owner_message` instead (source `gordon`, author `owner`,
detail `ask`, body its Markdown text), whatever its outcome, and so is a
`do` (detail `do`, ref `message/<id>`, the id a `retract` takes). A
command of the owner's that did nothing also adds a `notice` (source
`gordon`, author `service_user`, key the command's and
`/refused`): detail `refused <reason>`, or `unchanged <reason>` when the
task was already as asked (the duplicates of "Task commands"), body the
sentence as literal Markdown (`re-review was refused: no-open-pull-request`). It is where a
command sent through Gordon learns its refusal, since no comment
exists for a notice to answer; Gordon's own commands and an
agent's add none (an agent's verdict is noted on its inbox row only,
where `get_request_status` reads it). Gordon's notices (`notice`, source `gordon`, author
`service_user`, detail the notice's kind, body its Markdown, key
the action's; notices recorded before were HTML, and every reader takes
both) and the agents' `post_comment` replies (`agent_reply`, source
`gordon`, author the agent, body its Markdown, key the action's) are
recorded by the action that writes them. The
Session's reply an `agent_reply` (source `gordon`, author the Session's
variant, detail `ask`, or `ask <status>` for a turn that did not
complete, ref the Session's name), recorded when its turn ends (see "Ask
lane"). Only
configured projects and repositories get entries; a resend
of a comment adds nothing. Entries keep their bodies (body retention does
not reach them) and start with the deployment; an imported task's
history comes before them ("Archived tasks and imported history"). With a personal access token an agent posts on GitHub as the
owner, so its replies read as `owner_message`.

`GET /v2/tasks/{id}/transcript?after=<entry id>&limit=<n>` reads a task's
entries by its Gordon id, in transcript order: the entries the import
recorded older than every live entry (`historical`) first, by `at`
(then id), then the others in recording order (id; `at` is the
delivery's received time, so it can run backwards). The cursor `after`
is an entry id; an id that is no entry at all stands among the live
entries, and any entry's id (another task's too) stands where that
entry reads:
`{"task_id","entries":[{"id","at","source","kind",
"author","detail","ref","body"}],"next"}`, where an empty `author`,
`detail`, `ref` or `body` is left out, at most `limit` (default 200, 1 to
1000) entries after the entry id `after`; `next`, set on a full page, is
the next page's `after`.
Every writer holds the task's transcript lock (an
advisory lock) from its insert to its commit, so a task's ids follow the
commit order and a cursor never skips an entry committed late. Bodies are HTML
for `vikunja` (imported), Markdown for `github`, without NUL characters (PostgreSQL
text refuses them). It needs the owner's identity ("The /v2/ listener");
refusals are `{"error"}`: 400 a bad id, `after` or `limit`, 401 or 403 the
identity, 404 an unknown task, 405 a method other than `GET` or `HEAD`
(with `Allow: GET, HEAD`), 503 when the route is off, the database fails
or four requests are already in flight.

### Prompt transcript

A task run's prompt (`implement` and the follow-ups,
`ops`, `aws-apply` and `ansible-apply` included) quotes its task's
transcript as `.transcript`: the worker reads it from the store when it
builds the Task, leaving out the entries keyed by the delivery being
decided (an earlier attempt may have recorded it; the prompt quotes that
event as `.Body`); the owner's notes (`owner_message`, detail `note`)
are quoted with the rest. Entries are oldest first, separated by a blank line,
each a header line, `[<time, UTC>] <who and what> <<URL>>`, then its body
(imported HTML, GitHub Markdown) on the next lines: `eric (owner)`,
`eric (owner, note)` for the owner's note,
`claude-opus (ask, note for the owner)` for a note an ask recorded,
`claude-opus (agent)`, `gordon (Gordon notice)`, a plain author for
another comment, `<bot> review, verdict blocking`, `pull request merged
by <login>`, `run <Task name> (<variant>) started`, `subtask <id>
"<title>" done`, `command "start claude-opus"`. A `task_created` entry is
only its header (`eric created the task "<title>"`): the prompt quotes
the current description. A GitHub comment by anyone but the owner or an
agent (a review bot's plain comment included; its review keeps its
body) keeps its header and URL, but its body is replaced by a note
(anyone can comment on a public repository), and a quoted
`</transcript>` is escaped (`<\/transcript>`) so that no body ends the
template's block. The newest entries whose rendering fits
`transcript_max_bytes` are kept (at most `dispatch.TranscriptEntryLimit`
are read; the newest alone over the cap is kept truncated, ending with a
note, so a positive cap below `transcript.MinMaxBytes`, that note's
length, is refused at startup), and a note comes first when older entries are left out, when
the transcript lacks the task's creation (the task predates the
transcript: its earlier comments were never recorded), or when the read
failed (the prompt then holds only that note, and the agent reads the
transcript through the Gordon MCP server).

## Run events

With `GORDON_RUN_EVENTS=on`, the worker reads each run's output from its
pods and stores it in Postgres as it flows, so a finished run stays
readable after Kelos deletes its Task (72 hours after it finished). The
reading is `internal/podlog`'s: a run is a Kelos
Task found by UID in `kelos-agents`; its attempts are the `kelos-agent`
container instances of the pods its Job controls (Task, Job and pod
matched by UID, checked again before each log read); each attempt's log
is read with timestamps, followed while the container runs and read
again after a break without repeating lines, and parsed by its runner's
adapter (Claude Code, Codex, OpenCode; any other runner's lines are kept
raw) into `lucarne.transcript/v1` events
(`internal/podlog/contract/README.md`), the schema stored streams and the
web app already use. A hub in the worker follows at most
`GORDON_RUN_EVENTS_FOLLOWERS` runs, polling each Task and its pods every
2 s, and numbers every update in a random epoch per run it opens (a
worker restart, or a run it dropped, starts another).

Each worker follows at most `GORDON_RUN_EVENTS_FOLLOWERS` runs: every
10 s it claims the runs of a task (its own runs, and the runs on its pull
requests: reviews, follow-ups, conflicts, stored under the task) whose
Kelos Task UID it knows that are not finished, or finished with their Task still present (a stream it
already started is claimed even once its Task is gone, so its follow
records the end), one lease per run (`GORDON_LEASE_TTL`, renewed while it follows;
every write is fenced by it, so two replicas never follow one run). A run
it has not read yet starts from its snapshot (the hub's run, attempts and
retained events, waiting up to 3 s for the logs of finished attempts),
then its updates after the snapshot's cursor; each update is written as
it arrives (`run_streams`: the Run, the cursor, counts and the end
reason; `run_attempts`: each attempt's latest state; `run_events`: each
event as encoded, deduplicated by its event id). A follow that fails
resumes from the stored cursor 30 s later; a `reset` (a cursor of another
epoch, or a follower more than 1024 updates behind), a new epoch or a
`seq` that does not follow the last loads the snapshot again (events
already stored, or older than one stored, are skipped: those were pruned
past the caps). The `end` update (`run_finished`, `run_deleted`), a Task
the namespace no longer holds (`run_not_found`) or a cursor at the end
(`stream_closed`) ends the stream for good. Runs of no task, and runs
whose Task was gone before they were followed, are not followed, except
the image builds: before each claim the worker lists the Tasks
labelled `gordon.spe.quebec/image-build`
in the Kelos namespace and records
a stream for each it does not hold yet (task `0`), claimed and followed
like a run's, in the same follower slots. A claim takes the streams by
class, the least recently updated first within each: `task`, the live
runs of a task's own families (implementation, follow-ups,
wakes: the runs the owner waits on); `other`, every other live run (a
pull request's reviews, follow-ups and conflicts) and the builds; then
`backfill`, finished runs whose Task is still there or whose stream
already started. A quarter of the
followers (rounded down) is kept for `task` streams, so long pull-request
runs or a backlog of finished runs never hold every follower while a task
run starts. The Builds page reads a build's stream (`buildOutput`, see
"Builds").

Each stream keeps at most the hub's own bounds (20 000 events, 32 MiB of
events); past them its oldest events are deleted, down to nine tenths,
and counted (`run_streams.dropped`; `source_dropped` is what the hub had
dropped before the follower read it). A stream, its attempts and its events are
deleted `GORDON_RUN_EVENTS_RETENTION` after its last write. The web role
reads them (`TaskRunStreams`, `RunStreamOf`, `RunEvents` and
`TaskUsage`, the session and step usage events summed per attempt, in
`internal/store`), and the web API serves them (`runStreams`,
`runEvents`, `cost` and the task event stream: see "Web API").

The hub reads the Kelos API server (`GORDON_KELOS_API_URL`, its token
and CA files) as the worker's ServiceAccount, and needs in
`kelos-agents`, besides the Task access the worker has: `get` on `batch`
`jobs`, `get` and `list` on `pods` and `get` on `pods/log`. Without them
every follow fails `forbidden` and is retried 30 s later; turn the run
events on with the Role that grants them.

## Web API

The web mode serves the web app's API under `/api/` on its public
listener, same origin as the app (its Content Security Policy allows
only `'self'`), when `GORDON_DATABASE_URL_FILE` is set. It reads, and
stores the model-free commands (one mutation each, see "Task commands")
in the inbox like `/v2/`'s; webhooks, `/v1/`, `/v2/` and the agent MCP
server do not change.

- **Who**: every request needs exactly one non-empty
  `X-authentik-username` equal to the routing file's
  `policy.owner`: 401 without one (or with several), 403 for
  anyone else. The forward auth in front of the mode sets it; keep the
  mode reachable from the gateway's proxies only (a NetworkPolicy), or
  anyone who reaches the pod can name the owner. This listener never
  reads `Authorization`; an API token authenticates only on the token
  listener (see "API tokens"). Refusals are
  `{"error"}` JSON; every answer has `X-Content-Type-Options: nosniff`.
- **`POST /api/graphql`**: GraphQL over a JSON body
  (`Content-Type: application/json`; no GET, so a cross-site form or link
  cannot run a query or a mutation), at most 64 KiB (413 above with a length; the
  transport's error without one), complexity at most 8000 (each field
  counts one, aliases included, and `transcript` and `runEvents` their
  limit, `inbox` 800, its `readyToMergePullRequests` 200 and its `unreadChats` 50, `board` 4000 and its `pullRequests` 2000, its `queueBlockers` 800 and its `planning` 800, `runStreams` 100 and `cost` 200 more: the rows
  they can read; each mutation 1000, so a request holds at most four), 10 s, at most eight requests in flight (503
  `busy`). Introspection is on. The schema is
  `internal/graph/schema.graphqls`, one query per screen: `task(id)` (the
  thread page: fields, `relations`, `siblings` (the other subtasks of
  its parents), `pullRequests`, `builds` (the image builds the merges of
  its pull requests started; see "Builds"),
  `runs`, `runStreams` (the stored output
  of its runs, see "Run events": the 100 most recently created streams,
  oldest first, Lucarne's run and attempts as JSON text), `cost` (what
  those streams' runners reported in their usage events, per attempt,
  run and task: an attempt's last session-scope usage, else the sum of
  its step-scope usage; a cost the runner did not report is `UNKNOWN`,
  never 0; a sum with no known cost is `UNKNOWN`, and one with a known
  cost is `PARTIAL` when a part's cost was not reported, a run is still
  followed, events were dropped from a step sum, or older streams are
  left out)
  and a `transcript(after, limit)` page, 1 to 1000 entries, default 200),
  `runEvents(taskUid, after, limit)` (a page of one stream's stored
  events, Lucarne's events as JSON text with their position, 1 to 1000,
  default 500; empty for a stream the store does not hold),
  `inbox` (`waitingOnYou`, `readyToMerge` and `review`, at most 200 each, most recently
  changed first, without the tasks awaiting approval;
  `awaitingApproval`: the open tasks waiting for the owner's go, whatever
  their status (an agent's proposed subtask, or a do task whose plan
  waits: never started (a status approve-plan refuses as `in-progress`,
  or a run of the task recorded), no revision approved, no planning
  request under way, its `planAwaitingApproval`),
  its 200 most recently changed; neither a snoozed task nor one waiting on you while an
  open task, neither done nor won't do, blocks it; `readyToMergePullRequests`:
  the ready tasks' agent pull requests, read at once, which the inbox links on
  their rows; `unreadChats`: the chats, the global one and the projects',
  with agent replies past the owner's read mark, at most 50, the most
  recent reply first, each with its count of unread replies), `board(project)` (one column per status in schema
  order, each with its `total` and its 200 most recently changed tasks,
  without the tasks of its two lanes,
  `needsApproval`: the open tasks waiting for the owner's go, whatever
  their status (the inbox's `awaitingApproval` rule, unapproved plans
  included),
  but a plan kept for later, which stays in its status's column while
  the inbox still lists it,
  with its `total` and its 200 most recently changed,
  `blocked`: the Queued tasks an open task blocks or snoozed until none
  does (they start by themselves once it is done; a blocked Backlog or
  Waiting on you task stays in its column), but those of `needsApproval`,
  with its `total` and its 200 most recently changed,
  `parents`: each of those tasks' parent, the lowest id when it has
  several,
  and `pullRequests`: those tasks' agent pull requests, read at once,
  which the board's cards and the list's rows link),
  `taskGraph(id)` (a task, its subtasks, the blocked-by edges between
  them, `lastMessages`: each subtask's newest owner message, agent
  reply or comment, and `schedule`: from the ledger, whether the
  project's chains run side by side, its `slots` (concurrency slots and
  its runs not finished) and each subtask's state, finished, in flight,
  blocked by a sibling, on a cycle or ready, with the siblings it waits
  on, or `PROPOSED`, an agent's subtask waiting for the owner's go),
  a task's `agentSubtasks` (its agent's proposals, each with its state,
  created task, blockers and outcome once settled, and its pending
  `wake`), `proposalState` (an agent subtask's own), `ownProposal` (an agent subtask's
  own proposal id, state and parent, what the task page's go or no-go sends), `commandOutcome(id, key)` (what task `id`'s
  transcript says of the command a mutation stored under `key`:
  `WAITING` before the worker decided it, `RECORDED`, or `REFUSED` with
  the decision's `reason` and `unchanged` for a task already as asked;
  for a command the transcript holds nothing of (on a task no configured
  project holds, or dead-lettered), its inbox row answers: `REFUSED`
  with the verdict the decision noted on it, `FAILED` with the
  dead-letter's reason, `RECORDED` once decided; the graph page, which
  follows no event stream, asks it after each relation it sends, and the
  thread page for each command the stream has not answered),
  `createTaskOutcome(project, key)` (what the `createTask` stored in
  `project` under `key` became, from its inbox row: `WAITING` until its
  task is created, then `RECORDED`, or `REFUSED` with the decision's
  reason, or `FAILED` when the command or its `create-task` action was
  dead-lettered;
  a `RECORDED` one carries the created task's Gordon id in `task`, read
  by its create key, null while no task is stored under it;
  the new-task form and the quick-add line ask it until
  the task is created or said not to be, and the new-task dialog and
  `/new` then open the created task's page) and `projects`. The worker notes
  a command's outcome on its inbox row's `last_error` once done: the
  verdict of an owner's or an agent's command that did nothing
  (`refused <reason>`, `unchanged <reason>`), and a `create-task` action's `created` or
  `failed <why>`. Ids are Gordon's, as strings; the pages number
  every task `#<Gordon id>`.
  An unknown task is `null`. A database failure answers the
  error `database unavailable` (logged with its cause, which the answer
  never carries); a bad id or limit, an empty `board` project (`null`
  is every project but the archived ones), a bad command key, a command on no task (or a
  relation to none: `no such other task`), a `createTask` in no
  configured project (`no such project`), arguments the `/v2/` API
  refuses too (`bad command: <its reason>`), and a query the schema
  refuses, keep their own message.
- **Mutations**: one per owner command of "Task commands", each storing
  that `/v2/` command on the task `id` (inbox source `command`, header
  `X-Gordon-Web-Command`, idempotency key `web-<key>`; `key` is 1 to 124
  characters of `A-Z a-z 0-9 . _ : ~ -`), which the worker decides from
  the fresh task like any command: `startTask(id, key, agent)` `start`
  (the task drawer's Dispatch, opened by a drag to running), `cancelTask`
  `cancel`, `restartTask`
  `restart`, `closeTask`
  `close` (the task drawer's Close, opened by a drop on the closed
  view, not a drag), `completeTask` `complete`, `rereview`
  `re-review`, `mergeWhenGreen`
  `merge-when-green`, `cancelMergeWhenGreen` `cancel-merge-when-green`,
  `mergePullRequest` `merge`,
  `setRelation(id, key, kind, other, remove)`
  `set-relation` (`kind` `PARENT`, `SUBTASK`, `BLOCKED_BY`, `BLOCKING`
  or `RELATED`; `other` a Gordon id, stored as is, in any
  project; the task itself is refused here, a relation that would close
  a cycle by the worker, `relation-cycle`),
  `runSteps` `run-steps`, `retract(id, key, comment, message)` `retract`
  (`message` a Gordon message id; `comment`, deprecated, is refused:
  no follow-up answers a comment any more) and `sendMessage(id, key, mode, text)`: `ask` for `mode:
  ASK`, `fan-out` for `mode: FAN_OUT` (refused before it is stored on a
  task whose project has fewer than two ask Sessions), `do` for `mode:
  DO`, `note` for `mode: NOTE`; `approveSubtasks(id, key, proposals, start)` `approve-subtasks` and
  `rejectSubtasks(id, key, proposals)` `reject-subtasks` (`proposals`
  proposal ids, null for every one still proposed;
  `start`, false by default, also starts the task's chain);
  `setFixSuggestions(id, key, on)` `set-fix-suggestions`;
  `setAgent(id, key, agent)` `set-agent`, which `Task.agents` (every
  configured agent, sorted; none in a project the routing file lacks)
  offers; `setMode(id, key, mode, opsTarget)` `set-mode` (`DO`, or `OPS`
  with one of `Task.opsTargets`, the targets covering the task's project;
  any other mode is refused before it is stored), which the task page
  offers on an open, unarchived do or ops task with no live run as "do"
  and "ops · <target>" (`Task.opsTarget` and `TaskSummary.opsTarget`
  show an ops task's target, the header beside its mode);
  `setAccount(id, key, account)` `set-account` (an account's name, `""`
  for none), which `Task.accountChoices` lists (the accounts of the
  task's agent's runner, else the project's default agent's, else
  `default_variant`'s, as `set-account` checks them, by name, the default
  marked; none in a project the routing file lacks) and `Task.account`
  answers; each `NewTaskAgent.accounts` lists an agent's, `Run.account`
  the account a run ran on, and `AccountLimit.account` and `.default`
  name the header's accounts ("Subscription accounts");
  `setResources(id, key, cores, memory)` `set-resources` (each a
  choice's name, `""` for none), which `Task.coreChoices` and
  `Task.memoryChoices` (the dispatch file's choices, sorted as
  `newTaskOptions` sorts them; none in a project the routing file lacks,
  or without `GORDON_DISPATCH_CONFIG_FILE`) offer, the task page on an
  open, unarchived task, a running one included (it says the change
  applies from the next run), each select sending the task's whole
  choice with the one picked changed; the header shows `Task.cores` and
  `Task.memory`, `default` for none; `moveTask(id, key, project)` `move`, which `Task.moveProjects`
  (every configured project but the task's own, in the routing file's
  order; none in a project it lacks) offers, the task page only on an
  open, unarchived task with no live agent run and not in review, after
  a confirmation; `deleteTask(id, key)` `delete`, which the task page
  offers on any task neither archived nor deleted (`Task.deleted`, also
  on `TaskSummary`), always after a confirmation. `Task.messageModes` lists the modes the reply box offers a task:
  `DO` then `NOTE` in a configured project (`DO` only on a started task, row `running`, `review`, `ready_to_merge` or `waiting_on_you`: left out on a task not started and on a closed one, where the worker refuses it), `ASK` first where the project has an
  `ask_session`, none in a project the routing file lacks (the web app's
  reply box defaults to chat, turns chat off with the reason where the
  project has no chat lane, and shows no box for no mode); `FAN_OUT`,
  which the reply box does not send, is never listed. A
  transcript entry's `key` is what deduplicates it: the entry of a
  command a mutation stored is keyed `command/task/<task id>/web-<key>`,
  the task id its Gordon id, and its refusal's notice that and `/refused`, by which the page shows
  each message and command it sent as waiting, recorded or refused. The
  web role's insert policy names the web commands. Owner comments are unchanged:
  on GitHub a comment is still a do request under the
  rules of "Implicit owner requests", `/gordon` included; only the reply
  box defaults to ask. The
  answer (`{task, command, duplicate}`) says only that it is stored, and
  `duplicate` is a key already sent for the task. `createTask(project,
  key, title, description, fields)` stores a `create-task` on the project
  instead (inbox kind `command/project`, delivery
  `command/project/<project>/web-<key>`): `project` one of the routing
  file's project names, `title` and `description` (Markdown, never
  parsed for tokens) as an agent's `create_subtask`, and `fields` the
  typed fields, each optional: `agent` (a configured agent), `mode`
  (`ASK`, only in a project with an `ask_session`, `DO`, or `OPS` with
  `opsTarget` `CLUSTER`, `AWS` or `ANSIBLE`, one of
  `newTaskOptions.opsTargets`, the targets covering the project, which
  then lists `OPS` among its `modes`; `AWS_APPLY` and `ANSIBLE_APPLY` are
  refused),
  `effort` (one the agent takes), `cores` and `memory` (names from the
  dispatch file's choices; omitted leaves the default choice to select), `local`, `manualSteps`, `autoMerge`
  (true: the trusted auto-merge label from the start, refused with
  `auto-merge-not-configured` without the label and its creator
  configured; false: none; omitted or null: the project's auto-merge
  setting, see "Project settings"), `relations` (at most 16 `{kind, other}`, `other` a Gordon id, no task twice),
  `branchedFrom` (the id of the transcript entry the task is branched
  from, *branch into subtask*: the task then has exactly one `PARENT`
  relation, and the entry is one of that parent's thread, or the
  mutation is refused) and
  `attachments` (at most 10 upload ids `POST /api/uploads` answered,
  each once, each stored, or the mutation is refused) and
  `send` (the form's *Run* start, a do task or, with an ops
  kind picked, an ops task; the quick-add line's Shift+Enter, in the
  line's mode: the first message follows the creation; without
  it the task waits in the backlog) and
  `askFirst` (no longer sent by the web app, whose quick-add line and
  full form offer *Plan* instead; kept for other clients: see
  "Ask-first tasks") and
  `planNow` (the form's *Plan* start and the quick-add line's
  Ctrl+Enter: see "Planning requests"). A field left out takes the
  project's default when the worker decides the command, not when it is
  stored; the mutation refuses (`bad command: <why>`) what the worker
  would refuse with the settings read now. Its answer is `{project,
  command, duplicate}` (no task id: the task shows once it is created).
  Once the task's row is stamped, the worker copies each upload into
  Gordon's attachments of the task (listed and served like an imported
  one; an
  upload is copied once, so a retry copies nothing twice), and only then
  queues the first message, so the run it starts finds them. An upload
  gone, or copied into another task already, fails the command for
  good: the task stays recorded in its parent's thread, its first
  message is not sent.
- **`attachUploads(id, uploads)`**: attaches files to an existing task,
  as the task page's *Attach files* does: the uploads (1 to 10 ids
  `POST /api/uploads` answered, each once) are copied into the task's
  attachments at once, in one transaction, by the web role (not a
  command), and answered as stored, in
  order. An upload attached to this task already is answered as it is;
  an unknown one (`no such upload`) or one attached to another task
  (`an upload is attached to another task already`) refuses them all; an
  archived task is refused (`the task is archived: it takes no change`,
  checked in the copy's transaction under a lock on the task's row), as
  is a list that is empty, too long or names an upload twice.
- **`POST /api/uploads`**: stores the body as a file to attach to a
  task (a new one before it exists, or an existing one through
  `attachUploads`), by the owner (the attachment's author). An upload
  never copied into a task (the page closed first, or the copy refused)
  stays stored: no role deletes uploads and nothing sweeps them, an
  accepted cost of at most 10 MiB each, owner-only. The file name is the
  `X-Gordon-File-Name` header, percent-encoded (`encodeURIComponent`),
  any directory dropped: 1 to 255 bytes, no control character. The
  header doubles as the CSRF guard: a cross-site form cannot set it, and
  a cross-origin request that does needs a preflight nothing answers.
  `Content-Type` is stored normalised, its media type lower-cased and
  its parameters re-formatted (`application/octet-stream` when it is
  missing or does not parse); it is metadata only, as
  `GET /api/attachments/{id}` serves only an allowed image inline. At
  most 10 MiB, two uploads at once. Answers 201 `{id, fileName, size}`;
  400 a bad file name or an empty body, 413 a larger body, 404 when the
  mode stores no upload, 405 another method, 503 two uploads in flight
  or a failed write. An upload no task names is kept.
- **The new-task form's reads**: `newTaskOptions` is each configured
  project with the defaults a task naming nothing takes
  (`defaultAgent`, null when the settings name an agent the
  configuration lacks, `defaultMode`, `defaultEffort`), the `modes` a
  new task may take there, every configured agent with its
  `efforts`, and the dispatch file's cores (`cores { name cores }`,
  fewest first) and memory (`memory { name memory }`, smallest first)
  choices, ties by name: none without `GORDON_DISPATCH_CONFIG_FILE`.
  `Task.cores` and `Task.memory` are the names of the task row's
  choices, null for none ("Cores and memory choices"). `parseQuickAdd(line, project)` parses a quick-add line
  (at most 2048 bytes) and stores nothing: the `title` left once the
  tokens are taken out, the fields they set and, in a project, the
  defaults of the others, the `relations` with their tasks' titles, the
  `chips` (each token's `kind`, `text`, `value`, its `start` and `end`
  in the line in UTF-16 code units, end exclusive, and its `error` when
  it names nothing: `no agent "nobody"`), the `problems` no chip
  carries (no project, an empty title) and `ok`, whether the line can
  be saved. `autoMerge` is the project's auto-merge setting (else the
  global one, and off while auto-merge is not configured), as
  `newTaskOptions`' `defaultAutoMerge` says (the new-task form's
  checkbox starts from it, and from the new project's when the project
  changes); `*auto-merge` and `*no-auto-merge` override it.
  Tokens start a word: `+project`, `@agent`, `*mode` or
  `*flag` (`ask`, `do`; `local`, `manual-steps`,
  `auto-merge` or `automerge`, an error chip while auto-merge is not
  configured; `no-auto-merge` or `noautomerge`; a second of these is an
  error chip), `!effort`, `cores:<choice>`, `mem:<choice>`,
  `#<id>` (related), `#parent:<id>`, `#blocked:<id>`, `#related:<id>`
  (Gordon ids); `\@word` and a `"quoted span"` are text. `project` is
  the project of a line without a `+project`. The web
  role's row policy (`gordon_web_commands_only`) refuses any other inbox
  row: an agent's command, a chain step, another key, header or kind.
- **Imported tasks**: `Task.archived` and `TaskSummary.archived` (read
  only: the worker refuses every command on it but a cancel of a live
  run and the owner's go or no-go on its agent's subtasks, see
  "Archived tasks and imported history"),
  `Task.description` and `Task.descriptionFormat` (see "Task
  descriptions"), `Task.attachments` (`uploadId` the upload an uploaded one was
  copied from, else null; `url` `/api/attachments/<id>` when the
  content is stored, else `missing` `too_large` or `not_found`). The
  web app has no page for a Vikunja task link (`/vikunja/tasks/<id>` is
  not found).
- **Search**: `searchTasks(query, limit)`, the web app's `/search`:
  every task but the deleted ones (closed and archived included) whose
  title or description holds every whitespace-separated word of `query`,
  case-insensitively (an HTML description's tags are not text); a query
  that is one Gordon id (`12`, `#12`) also finds that task, listed first.
  Then the tasks whose title holds every word, then the others, each most
  recently changed first. `query` is at most 200 bytes (a blank one finds
  nothing, without a read) and `limit` 1 to 200 (50 by default). Words
  are looked for in `tasks.search_text`, a stored generated column (the
  lowercased title and description, an HTML one's tags stripped and its
  entities decoded at write time), one `LIKE` per word (`%`, `_` and `\`
  matched literally), which the trigram index `tasks_search_trgm` serves
  when the database has `pg_trgm` (see "Database rights"); without it, a
  sequential scan of that column.
- **`GET /api/attachments/{id}`** (and `HEAD`): a stored attachment's
  content (imported or uploaded), streamed from its chunks with its `Content-Length`. A PNG,
  JPEG, GIF, WebP or SVG is served inline under its type (a body's embedded
  image); anything else as `application/octet-stream` with
  `Content-Disposition: attachment`, whatever its stored name. A served
  attachment carries `Content-Security-Policy: default-src 'none';
  sandbox` (an SVG `default-src 'none'; style-src 'unsafe-inline';
  sandbox`: its own styles apply, no script runs, nothing loads) and `Cache-Control: private,
  max-age=86400, immutable` (stored content never changes). 400 a bad
  id, 404 no stored content, 405 another method, 503 when the read fails
  or eight API requests are in flight; these errors carry `Cache-Control:
  no-store`.
- **`GET /api/tasks/{id}/events`**: a `text/event-stream` of one task.
  It opens with `retry: 3000`, then `event: task` (the task's
  `TaskSummary`, as the schema names its fields), then each transcript
  entry after `Last-Event-ID` (a reconnection) or `?after=<entry id>`
  (both absent: from the first) as `event: entry` with the schema's
  `TranscriptEntry` as data. It also follows the stored output of the
  task's runs still followed upstream (stream `ended` empty; the eight
  newest at most) and of the runs the cursor names: `event: run` with the
  schema's `RunStream` as data (again whenever it changes), then each of
  its events after the cursor's position as `event: run-event`
  (`{"taskUid","pos","event"}`, `event` Lucarne's event as JSON); once a
  run's stream has ended and its last event is sent, the stream stops
  following it. Every entry and run event carries `id:` the stream's
  cursor after it: the entry id alone, or `<entry id>,<task uid>:<pos>`
  for each followed run (`0` for the entry before the first). Every 2 s
  it reads the task again (`event: task` when any field changed), the
  entries recorded since and the followed runs; an idle stream gets a
  `: keepalive` comment every 14 s. A run's start and end also arrive as
  its `run_event` entries. Each poll also sends the task's ask drafts
  (see "Ask lane") whose body changed since the stream last sent them, as
  `event: draft` without an `id:` (`{"key","author","body","at"}`, `key`
  the reply's transcript key); a reconnection sends every one again, and
  a draft gone (its reply recorded) is announced by the reply's entry
  only, and one deleted with its dead-lettered ask not at all.
  Each poll also sends the task's plan stamp when it changed since the
  stream last sent it, as `event: plan` without an `id:`
  (`{"latest","approved","applied","planningState","planningAt"}`: the
  latest and approved plan revisions, `0` for none, whether the approved
  one was applied, and the latest planning request's state and last
  change, `""` and `null` for a task never planned), so the page reads
  its plan again after a revision that moves neither the task nor its
  entries; the stream's opening sends it only for a task with a plan or
  planning, and a reconnection sends it again.
  After 30 minutes it sends `event: reconnect`
  (`{}`) without an `id:` and closes; the browser's EventSource reconnects
  from its last cursor, and the task page suppresses the first retry status
  for this planned rotation. A read failure is logged and closes the stream;
  a task that disappears gets `event: gone`
  (`{"error":"no such task"}`) before the close. Refusals: 400 a bad id
  or `after`/`Last-Event-ID` (anything the stream would not have sent),
  404 an unknown task, 405 a method other than `GET`, 503 when the first
  read fails or 16 streams are already open. The mode's shutdown ends
  open streams (the browser reconnects to another pod).
  A stream whose client or gateway closes the connection gives its slot
  back at once, not at its next write.
- **GraphQL streams**: `POST /api/graphql` with `Accept:
  text/event-stream` (gqlgen's SSE transport; a browser's `EventSource`
  cannot POST, so the page reads it with `fetch`) runs the operation as
  a stream: `:` first, then each answer as `event: next` with the
  GraphQL response as data, a `: ping` comment after 14 s without one,
  and `event: complete` at its end. The only subscription is `builds`
  (see "Builds"). A stream holds one of the 16 stream slots (503 `busy`
  when none is free), not a query slot, and has no 10 s bound: it ends
  when the client goes, after 30 minutes, at the mode's shutdown, or,
  opened with an API token, within 20 s of the token's revocation or
  expiry (it checks the token every 20 s). Same size and complexity bounds as a query.

### Builds

The web mode reads Gordon's own image builds from the database: the
`image_builds` rows the worker's scheduler keeps ("Image build queue")
and the `builder_probes` rows its probes write ("Builder probes"),
plus, for each build's node, its Task's newest `run_streams` row and
that stream's `run_attempts`. It holds no other client: the web role
only reads those tables.

- **`builds`** (query): `snapshot`, one read of the store (a read-only
  repeatable-read transaction): `generatedAt` (the read's time),
  `builders` (the latest probe of each platform; empty while the probes
  are off or before their first round) and `queues`, one per
  `(image, environment)` holding builds, sorted by image then
  environment, each with its `running` build, its `pending` ones in start
  order and its last 10 `finished` ones, newest first; a catalogued image
  that never built has no queue. `result` is the runner's JSON as text,
  `state`, `kind` and `source` the store's strings. An API token may read
  it.
  `artifact` is the build's (`image` or `testflight`): the page names a
  TestFlight upload, with its `testflightBuild` number once the result has
  one.
- **`builds`** (subscription, see "GraphQL streams"): the builds at once,
  then again whenever they changed: the worker, another pod, signals
  nothing, so the stream reads the store again every 5 s
  (`graph.BuildsPollInterval`) and answers only a read that differs from
  the last answer (its `generatedAt` aside). A failed first read fails
  the stream; a later one is skipped.
- **`build(id)`** (query): the build a request id names, its own row or
  the branch-head row that absorbed it (`mergedIds`); null when none.
  Open to API tokens: the laptop CLI (`image_build_cli.py`) follows the
  build it requested by its id. Refused `a build id must be 1 to 30 of
  a-z 0-9 -, starting and ending with a letter or digit` otherwise.
- **`cancelBuild(id, key)`**: an owner command, `cancel-build` (see "Task
  commands"), stored in the inbox under `command/global/web-<key>` and
  answered at once (`build`, `duplicate`). The worker decides it against
  the build's fresh row: refused `image-builds-off` without a catalogue,
  `build-not-found` for an id no build has (nor merged), `build-finished`
  for a finished build (not cancellable); otherwise a
  `cancel-image-build` action cancels the row as the owner
  (`cancelled_by` the routing's `policy.owner`), deleting its
  Task through the outbox when it runs. A build that finished between
  the decision and the action is left as it is, the action made.
  Refused for a bad id (as `build`) or key; weighs 1000 like the other
  mutations. An API token may send it, like every other command.
- **`cancelBuildOutcome(key)`** (query): what became of the cancel stored
  under `key`, read from its inbox row: `WAITING` until the action is
  made (then `RECORDED`), `REFUSED` with the decision's reason, `FAILED`
  with why once the command or its action is dead-lettered. The page
  polls it, as the new-task form polls `createTaskOutcome`.
- **`buildOutput(taskName)`** (query): the run stream the worker stored
  from the pods of a build's Kelos Task ("Run events"), by the build's
  `taskName`, its events then read with `runEvents` by its `taskUid`;
  null while Gordon holds none (not followed yet, `GORDON_RUN_EVENTS`
  off, or past its retention); refused `a build task name must be 1 to
  63 bytes` for an empty or longer name. The page shows it under a
  build's row on demand (*Output*), in the task pages' run view, read
  again every 3 s until the stream ends.
- `Task.builds` reads the builds of the task's merge commits
  (`pull_request_merges`): those of the commit, and the branch-head rows
  that merged a `push-` or `reconcile-` request of it, oldest first.

### Pods

The pods page lists the live pods of the agents' namespace, when
`GORDON_PODS_NAMESPACE` is set: what each is for, what it asks for and
what metrics-server says it uses. The web mode reads them itself, when
the page asks (no cache, no watch; the page reads again every 10 s).

- **`pods`** (query): `status` (`OFF` without `GORDON_PODS_NAMESPACE`,
  `UP`, or `DOWN` when the pod list or the run lookup failed, the cause
  logged as `pods unavailable`, never shown), `namespace`, `metrics`
  (false when metrics-server did not answer: every `usage` is null, the
  cause logged as `pod metrics unavailable`), `truncated` (the namespace
  held more than 500 pods: one list asks for 500) and `pods`, the
  pending, running and unknown ones by name (never those that ended).
  Each pod has its `phase`, `node`, `createdAt`, `startedAt`, ready
  containers, restarts, its containers' summed `requests` and `limits`
  and its `usage` (CPU in millicores, memory in bytes), and what it is
  for: a run's pod (label `kelos.dev/task`) by its stored identity
  (`kind: RUN`, a sentence such as "implementation of gordon task 7
  with claude-opus", `taskId` the Gordon id, `project`, `agent` the
  variant, `detail` the sentence naming the task by its title,
  'implementation of gordon task "Fix the login" with claude-opus',
  which the page shows on hovering the link (null when the title is
  unknown: a failed title read is logged as `pod task titles
  unavailable` and leaves every `detail` null); a run Gordon has no row of is, when
  `image_builds` holds a build of that Task name (see "Builds"; a failed
  read is logged as `pod image builds unavailable`), the image build: "image
  build of gordon for production, main at 70778fd (push)", the
  environment, ref, branch, commit and source each left out when unset,
  the branch also beside a ref equal to it;
  otherwise named "run <name>"); a warm
  ask Session's (label `kelos.dev/session`) by the routing project
  naming it (`SESSION`, "gordon chat bot with <variant>"), the global
  chat's Session (`SESSION`, "global chat", no project or agent); any
  other by its `app.kubernetes.io/name` (`OTHER`). Weighs 1000 (a pod
  and its run's row each).
- **`Run.pod`** (a task's `runs`): the name of each run's live pod while
  the run is not finished, from one list of the task's live runs' pods
  (label `kelos.dev/task`, the most recently created when a run has
  several); null without `GORDON_PODS_NAMESPACE`, and every run's null
  when the list fails (logged as `run pods unavailable`). A run's pod, or
  its having none, is reused for 3 s (`pods.RunPodsTTL`), so page loads
  within that time list only the runs not read in it; a failed list is
  not reused. The thread
  shows it in the block of a run that started with no output stored yet
  ("waiting for output"), and reads the runs again every 10 s until each
  such run has its pod.
- **Kubernetes**: through `GORDON_KELOS_API_URL`, `GORDON_KELOS_TOKEN_FILE`
  and `GORDON_KELOS_CA_FILE` (the worker's names, in-cluster by
  default), so the web pod mounts its ServiceAccount token
  (`automountServiceAccountToken: true`) and its ServiceAccount needs,
  in that namespace only, `list` on `pods` and `list` on
  `pods.metrics.k8s.io`: nothing else (no `get`, `watch`, logs, exec or
  Secrets). The web pod needs egress to the API server.
- **Database**: the run lookup reads `runs`' `name` and `identity`,
  which the web role already reads.

### Task descriptions

A task's description is its row's (`tasks.description`, v2 migration
`0036`): the web app, the agent MCP server's `get_task`
and run prompts (`.Title`, `.description`, `.Body`) read it there.

- **Imported**: an imported task's description is the HTML its import
  wrote (`HTML`).
- **Edited in Gordon**: **`editDescription(id, description)`** (Markdown,
  at most 16 KiB, UTF-8 without NUL) writes it at once (no command) and answers the task.
  The description becomes `MARKDOWN` (`descriptionFormat`, `HTML`
  otherwise). The
  edit joins the task's transcript as a `command` entry (detail
  `edit-description`, author the editor: the owner, or an ask's agent
  through `edit_description`; body the new text), written by a
  trigger as its owner (on the transcript keyed by the task id); an edit
  to the same text records nothing. An
  archived task is refused (`the task is archived: it is read-only`).
  A task planned or started (out of the backlog, with a plan revision,
  or a planning request in any state) is refused too (`the task is
  planned or started: its description is locked`), checked on the
  task row it locks first, so a task started, archived or planned
  while the edit waits for that lock is refused, never edited.
- **Prompts**: `.description_format` is `HTML` or `Markdown`. While the
  row has no description, or its read fails, a run quotes the fresh
  task's title and description (`HTML`).

### Task titles

- **Edited in Gordon**: **`editTitle(id, title)`** (one line, at most 250
  bytes once its surrounding spaces are trimmed, UTF-8 without NUL)
  writes the task's title at once (no command) and answers the task. The
  edit joins the task's transcript as a `command` entry (detail
  `edit-title`, author the owner, body the new title), written by a
  trigger as its owner (v2 migration `202612282138_task_title_edits`,
  which also adds `title_edited_at` and `title_edited_by`); an edit to the
  same title records nothing. An archived task is refused (`the task is
  archived: it is read-only`).

### Project settings and new projects

The fields below read and write outside the task commands (settings,
marks, notifications, page views); all are the owner's only.

- **`projectSettings(project)`** reads the settings page: the project's
  row (null before the worker seeds it), its repository and Workspace from
  the routing file, the configured projects, what an edit may name (agents
  with their efforts, modes, reviewers, the most slots) and `askLane`.
  Without `project` it answers the first configured project, and null when
  none is; an unknown project is refused.
  **`updateProjectSettings(project, settings, ifUpdatedAt)`** replaces the
  row's settings (see "Project settings" for the checks and for
  `ifUpdatedAt`) and answers the stored row. It is the web role's
  `UPDATE` of `project_settings` (it also updates `api_tokens`' `last_used_at`
  and `revoked_at`). A refused edit names its field
  (`invalid project settings: default_effort …`).
  **`globalSettings`** reads the global settings (`autoMerge`, and
  `autoMergeConfigured`, whether the routing file names the auto-merge
  label and its creator, and `accounts`, every account a runner lists
  with its setting, whether it is a default and whether it is offered
  now) and **`updateGlobalSettings(settings)`**
  replaces them, as `PUT /v2/settings` does, with the owner as
  `updatedBy` (its `accounts`, a list of `{name, enabled, enabledUntil}`,
  each account once; null keeps the stored ones).
- **`projectList`** lists the projects that have tasks or are configured
  (an onboarded project with no task yet included) with the owner's
  marks: favorites first, then the others, archived ones last.
  **`setProjectFavorite(project, favorite)`** and
  **`setProjectArchived(project, archived)`** set one mark (`project_marks`,
  v2 migration `0022`); a project that is neither configured
  nor has a task is refused
  `no such project`. `board` without a project leaves the archived
  projects' tasks out; an archived project's own board still shows them.
- **`globalChat { session }`** reads the global chat's Session when
  Gordon owns it (see "Gordon-managed global Session"): the templates,
  the one chosen, the one running with its model, and `switching`.
  **`setGlobalChatTemplate(template)`** records the owner's choice
  (`global_session`, v2 migration `202612141819_global_session.sql`);
  the worker replaces the Session. A name no template has, or a
  `global_session` without templates, is refused.
- **`chatProjects`** lists the configured projects with an
  `ask_session`, in the routing file's order, and
  **`openProjectChat(project)`** answers a project's chat task (see
  "Project chats"), creating it on its first open, with the name and
  variant of the Session answering it; a project not configured is
  refused `no such project`, one without an `ask_session` refused too.
- **`snoozeTask(id, days | until | untilUnblocked)`** snoozes a task, and
  **`unsnoozeTask(id)`** ends its snooze (`tasks.snoozed_until` and
  `snoozed_for_blockers`, v2 migration `0025`, written directly: no
  command). Exactly one of `days` (1 to 365),
  `until` (a future time) or `untilUnblocked: true` (refused when no open
  task blocks it); a done or won't-do task is refused. The status and board
  are unchanged: a snoozed task only leaves the `inbox`. A
  timed snooze ends early on an owner message, a run's event, or a pull
  request's event or review; one until unblocked ends when the last open
  blocker gets done or won't do, or stops blocking it (triggers on
  `transcript_entries`, `tasks` and `task_relations`). Each field of
  `TaskSummary` says the snooze (`snoozedUntil`, null once over;
  `snoozedUntilUnblocked`) and `openBlockers`.
- **`setPriority(id, priority)`** sets a task's priority, `LOW`,
  `NORMAL`, `HIGH` or `URGENT` (`tasks.priority`,
  written directly: no command); `priority` is required, so a priority is
  never cleared. An archived task is refused. Nothing routes on it. `TaskSummary.priority`
  reads it, never null: every task is `NORMAL` unless the owner sets another
  (a NULL row, which a pod older than
  `202612290717_task_priority_default_normal.sql` writes during a rolling
  deployment, reads as `NORMAL`). A row still `medium` reads as `NORMAL`;
  a client sending `MEDIUM` is refused.
- **`tags`** lists the owner's tags by name (the first 500,
  `store.MaxListedTags`), each with its color and how many tasks
  (deleted ones left out) carry it;
  **`setTags(id, tags)`** replaces a task's tags (names trimmed,
  lowercased and each run of white space made one space; at most 10 of 1
  to 32 characters, without a comma or a control character; a new name
  creates the tag in the next preset color), **`updateTag(name, newName, color)`**
  renames and recolors one (its tasks follow; a null `color` keeps its
  own), and **`deleteTag(name)`**
  takes it off every task (`tags`, `task_tags`, v2 migration
  `202612200353_task_tags.sql`, written directly: no command). An archived task's tags are refused. Nothing routes on a tag:
  they are not the task's labels. `TaskSummary.tags` reads a task's, by
  name.
- **`notifications`** lists the owner's latest 50 unread notifications,
  newest first (a read one leaves the list), and how many are unread in
  all, leaving out a deleted task's;
  **`markNotificationsRead(upTo,
  task)`** marks read the unread ones whose id is at most `upTo` (only
  `task`'s when given) and answers how many (`notifications`, v2 migration
  `0046`, written directly: no command; run `gordon migrate` of this
  version first, or they are refused `permission denied`). A trigger on
  `tasks` adds one each time a task's status changes to `waiting_on_you`
  or `ready_to_merge`, whoever writes it, and marks that task's earlier
  unread ones read: at most one per task is unread. A row inserted already
  in one of those statuses adds none.
  An ask's recorded reply (no other ask on the task unanswered) that
  leaves an open task with no live run in its status (`backlog`,
  `queued`, `waiting_on_you`, `review`, `ready_to_merge`; not a do
  task's `running`, nor a chat task) adds a `waiting_on_you` one all the
  same, as the trigger would (v2 migration
  `202612270546_ask_answer_notification.sql`), so every answer reaches
  the bell. The web app's
  bell reads them every 30 seconds while the tab is visible and marks a
  task's read when its page is open. Rows are kept, a deleted task's
  too (its delete sets `deleted_at` and keeps the row; the reads leave
  them out; only a hard delete of the row cascades to them), and they
  grow with its status changes into those two statuses, far slower than
  its transcript.
- **`webPushKey`**, **`subscribeWebPush(endpoint, p256dh, auth)`** and
  **`unsubscribeWebPush(endpoint)`**: the VAPID public key a browser
  subscribes with (null while `GORDON_WEB_PUSH_PUBLIC_KEY_FILE` is
  unset), and the subscriptions the bell stores and removes
  (`push_subscriptions`, v2 migration `202612170228_web_push`): see
  "Web Push".
- **`recordPageView(route)`**: counts one view of a page of the web app
  on today's UTC day (`page_views`, v2 migration
  `202612230511_page_views`), by route pattern alone (`/tasks/:id/graph`:
  no task id, project name or query). The app sends it once per page it
  opens (`web/src/lib/route.ts` `patternOf`); a path with no page sends
  none. A route past `pageview.MaxRouteBytes` (64 bytes) or not one of
  `internal/pageview/routes.json` is refused (`route must be at most 64
  bytes`, `unknown route: not a page of the web app`), so the table
  holds a fixed set of keys. See "Usage report".
- **`markChatRead(task, upTo)`**: moves a chat task's read mark to its
  transcript entry `upTo` (`chat_reads`, v2 migration
  `202612252155_chat_reads.sql`, written directly: no command) and
  answers whether it moved: never back, nor past the chat's last entry.
  Refused for a task that is no chat (`the task is no chat`). The chat's
  page sends it with its last entry while the tab is visible; the
  inbox's `unreadChats` lists a chat with an agent reply past the mark.
  The migration marks every chat read through its last entry, so the
  replies recorded before it are not listed.
- **`askLane`** is what Gordon knows of the project's warm pod: the
  routing file's `ask_session` (Session name, agent, turn timeout) and,
  from the transcripts, the last ask sent to it and the last reply it gave
  (task, time, and the turn's status when it did not end normally). It is
  read-only. The web mode reads no Session object (the pods page lists
  only pods), so whether the Session exists, idles or is suspended is not
  shown here, and nothing restarts
  it or refreshes its clone; the Session is the deployment's object and
  `ask_session` the routing file's, changed by a pull request there.
- **`newProjectOptions`** is what the new-project form (`/projects/new`)
  offers: the onboarding project (null: the form is off), the GitHub owner
  (`policy.github_owner`), the visibilities and licenses, the
  AgentConfigs the configured projects use and the configured projects (a
  parent). **`onboardProject(key, project, start)`** checks the answers
  (`internal/onboard`: a name that is a lowercase DNS label of at most 63
  characters and no configured project or repository; for a new
  repository a visibility of `private` or `public`, a license of
  `gpl-3.0`, `mit`, `apache-2.0` or `none` and a one-line description of
  at most 350 characters, none of the three for an existing one; a title
  of at most 100; a parent that is a configured project; at most 16
  AgentConfig names and 32 check names of at most 100 characters, each
  once; a null list is left to the onboarding script) and stores one
  `create-task` in `GORDON_ONBOARD_PROJECT`, exactly as `createTask`
  does: title `Onboard <owner>/<name>`, mode `do`, `send` when `start`
  (the default), and a description that tells the agent to follow the
  deployment's onboarding skill and gives every answer under the flag of
  `scripts/onboard.py --declare-only --yes` that takes it. The answer is
  `createTask`'s. Gordon opens no pull request and holds no GitHub token
  for it: the task's agent opens the declaration pull request, the owner
  merges it, and the deployment's onboard runner applies it. A refused
  answer names its field (`invalid new project: visibility …`). Gordon
  cannot tell whether the repository exists, whether an AgentConfig it
  does not use exists, or what the checks are called: the script refuses
  those.

### API tokens (native clients)

Native clients (the macOS app, the terminal client) cannot follow the
forward auth's browser flow, so the owner mints them API tokens on the
settings page, and the web mode serves the same API to those tokens on
a listener of its own (`GORDON_API_LISTEN_ADDR`). Unset, the feature
does not exist: no listener, and minting is refused (`API tokens are
off: …`).

- **Minting is the web app's alone.** `apiTokens` (the owner's tokens:
  every live one, neither revoked nor expired, so each can always be
  revoked, then at most 100 revoked or expired ones, each part newest
  first; never a token; `enabled`, the
  `disabledReason`, `defaultExpiryDays` 90, `maxExpiryDays` 365 and the
  `prefix`), `mintApiToken(name, expiresInDays)` and
  `revokeApiToken(id)` carry the schema's `@forwardAuthOnly` directive
  (`internal/graph/tokens.graphqls`, `caller.go`): they answer only a
  caller the forward auth named, so a token cannot list, mint or revoke
  tokens and a leaked one cannot mint its successors. `subscribeWebPush`
  and `unsubscribeWebPush` carry it too, so a leaked token cannot point
  the worker's pushes at a host of its choosing.
  `recordPageView` carries it too: only the web app's pages count.
  Every other query
  and mutation is a token's too: a token acts as the owner on the whole
  API (reads, task commands, `createTask`, settings edits,
  `onboardProject`). The directive is the one place that narrows it; a
  test fails any root field whose return or argument types hold a token
  type without it.
- **A token** is `gordon_pat_` and 43 base64url characters (256 random
  bits), shown once in `mintApiToken`'s answer. `api_tokens` (v2
  migration `0016`) stores its SHA-256 digest only, its owner (the
  forward auth's username), its name (1 to 100 bytes, unique among the
  owner's live tokens, neither revoked nor expired, so a retried mint
  whose answer was lost is refused rather than leaving an unseen token;
  the web app then reads the list again and says to revoke it), its expiry (1 to 365
  days, 90 by default; never none) and its revocation, which is final (a
  trigger refuses to clear or move it). A fast digest is enough: a slow,
  salted hash protects low-entropy secrets a person chose, while
  guessing a preimage of a 256-bit token's digest is as hard as
  guessing the token. `lastUsedAt` moves at most once per 5 minutes
  (in the same statement as the lookup), not once per request.
- **The token listener** serves `/api/graphql` and
  `/api/tasks/{id}/events` exactly as "Web API" describes, and nothing
  else (404). Each request: every `X-Authentik-*` header is deleted
  first, whatever its case (nothing in front of this listener vouches
  for them); a request carrying `Origin`, `Sec-Fetch-Site`,
  `Sec-Fetch-Mode` or `Sec-Fetch-Dest` (a browser's) answers 403
  `browser requests are refused on the token listener: use the web
  app`, and no CORS header is ever sent; then exactly one
  `Authorization: Bearer <token>` header (the scheme in any case; never
  a query parameter or a cookie) is looked up by its digest, on every
  request (no cache), and compared in constant time. A missing,
  malformed, unknown, expired or revoked token, or one of another owner
  than `policy.owner`, answers 401 `missing, invalid, expired or
  revoked API token` with `WWW-Authenticate: Bearer realm="gordon"`; a
  database failure 503 `database unavailable`. A revocation holds at the
  next request, and an event stream a token opened checks it again
  every 20 s (every tenth poll of a task's stream; each check reads the
  token's row) and closes once it is refused. The forward-auth
  listener never reads `Authorization`: a token there is 401 `no
  authenticated user`.
- **Failures** are counted per client in fixed 1-minute windows. The
  client is the connection's address, or behind
  `GORDON_API_TRUSTED_PROXIES` the forwarded one; an IPv4 address as it
  is, an IPv6 one by its /64 (one host usually holds a whole /64). Past
  10 of its own, a client's requests answer 429 `too many failed
  authentications from this client: retry later` with `Retry-After`
  until the window ends, a valid token's included, without a lookup. At
  most 1024 clients a window are counted on their own; failures from
  any more share one overflow count, and once that is past 10 a client
  counted only there still has its token looked up: a valid token is
  served, a failing one answers the same 429. So other clients' failures
  never refuse a valid token, and memory stays bounded; the price is
  that, past 1024 failing clients in a minute, their lookups are no
  longer bounded. At most 8 lookups run at once, every client together
  (a request past them answers 503 `busy`): a client's count is read
  and a failure counted within that slot, so concurrent bad tokens
  cannot all pass the count before any failure is recorded. Without `GORDON_API_TRUSTED_PROXIES`, every client
  behind a proxy has the proxy's address and so one shared budget (10
  failures a minute from any of them answer 429 to all their tokens):
  the web mode then logs one warning at start (`token listener without
  GORDON_API_TRUSTED_PROXIES: …`) but starts, since a listener clients
  reach directly on the LAN needs no proxy. At most 20 failures a minute
  are logged (reason, client, the token's id when it was found), the
  rest counted in one line; a log line never holds a token or an
  `Authorization` header, and the log scrubber masks anything shaped
  like a token, wherever it starts.
- **Attribution**: every request a token authenticates logs one Info
  line, `API token request` with its `token_id`, method and path (never
  the token, its digest or the query string), and a command it stores
  (a task command or `createTask`) carries the token's id in its inbox
  row's `X-Gordon-Web-Token` header; the web app's own commands carry
  none.

**What the deployment must add** to expose it (nothing before; the
listener is off until `GORDON_API_LISTEN_ADDR` is set):

1. `GORDON_API_LISTEN_ADDR` (e.g. `:8083`) on the web Deployment, a
   container port and a Service port for it.
2. An HTTPRoute **without** forward auth (no `common.gatewayauth`
   SecurityPolicy) to that Service port only: its own host (e.g.
   `gordon-api.spe.quebec`) or a path prefix on `gordon.spe.quebec` that
   the forward-auth route does not cover. The gateway terminates TLS for
   it, as for every host; a native client then calls
   `https://<host>/api/graphql`.
3. A NetworkPolicy rule admitting the gateway's Envoy proxies to that
   port alone, and `GORDON_API_TRUSTED_PROXIES` set to their addresses
   (not the whole pod CIDR: any pod in a trusted range chooses its
   `X-Forwarded-For`).
4. `gordon migrate` before the web mode (the table and
   the web role's grants).

**What it must not do**: point the route without forward auth at the
forward-auth listener (`GORDON_LISTEN_ADDR`, the Service's existing
port), or let anything but the gateway's proxies reach that port: it
trusts `X-authentik-username` from whoever reaches it. The new route
names the token port alone. Per-client rate limits beyond Gordon's
failure budget belong to the gateway.

**Known limits**: a token is the owner on the whole API but for token
management; there are no scoped or read-only tokens. Both listeners
share one API, so its bounds too (8 GraphQL requests and 16 event
streams at once): native clients can take the slots the web app needs,
and the other way round.

### iOS universal links

The iOS client opens `https://<web host>/tasks/<id>` links itself once
iOS has read `/.well-known/apple-app-site-association` from that host:
`web.AppSiteAssociation` answers it with plain JSON
(`Content-Type: application/json`, no redirect) naming the app
(`web.AppID`) for `/tasks/*`, on both the forward-auth listener and the
token listener. The file reads no identity and needs no build.

**What the deployment must add**: a rule on the web host's routes, for
that exact path, **without** forward auth, to the token listener's
Service port (`GORDON_API_LISTEN_ADDR`): iOS fetches it anonymously and
does not follow a sign-in redirect. Never route it without forward auth
to the forward-auth listener (see "API tokens").

**Known limits**: Apple's CDN fetches the file for a store or TestFlight
install; it cannot reach a host on the LAN only. A development build whose
entitlement says `applinks:<host>?mode=developer`, on a device in
developer mode, fetches it directly instead.

### Web Push

The owner's notifications (`notifications`, see "Web API") also reach
the browsers subscribed to them, as system notifications, by Web Push
(RFC 8030), with the page closed:

- **Subscribing**: the bell's panel offers "Push notifications to this
  device" once the web mode has `GORDON_WEB_PUSH_PUBLIC_KEY_FILE`. A click
  asks the browser's permission, subscribes it with the VAPID public key
  through the app's service worker (`/sw.js`), and stores the
  subscription (`subscribeWebPush`: an `https` endpoint on a host name,
  never an address, and the browser's keys; at most
  `store.MaxPushSubscriptions` browsers). "Stop pushing to this device"
  removes it. A browser that renews its subscription has the service
  worker store the new one and then remove the old; the panel stores
  the browser's subscription again each time it reads the state, so a
  renewal the service worker could not store reaches Gordon then.
- **Sending**: the trigger or the answer that adds a notification also queues its
  `web-push` outbox action (key `web-push:gordon/notification/<id>`, on
  the `gordon/web-push` inbox row) in the same transaction, while at least
  one browser is subscribed. The worker sends it to every subscription,
  encrypted for it (RFC 8291) and signed with the VAPID key (RFC 8292),
  with a 24 h TTL, `Urgency: high` and the task as topic, so a device
  offline gets the task's latest only. Each send is reserved in
  `web_push_sends` before it is made, then gets its outcome, as ntfy's
  sends: a subscription delivered, or with a send whose outcome could not
  be recorded, gets no other send of that notification; a failed one
  makes the action retry the subscriptions that failed alone. A request
  that got no answer once connected (a timeout, a reset) may have been
  delivered: it stays unconfirmed and is not sent again. A push
  service answering 404 or 410 has the subscription deleted. A
  notification read (or superseded by its task's next) or a deleted
  task's before its action runs is not sent.
- **Addresses**: the worker connects only to public addresses: an
  endpoint whose name resolves to a loopback, private, shared
  (`100.64.0.0/10`), link-local or multicast address is refused when
  dialled, and no proxy is used.
- **What it says**: the kind and the task's title, the project, and the
  task's page, which a click opens (or focuses). The push services
  (Google's for Chrome and Android, Apple's, Mozilla's) cannot read the
  payload; they see its size, the endpoint, the VAPID token (Gordon's
  public key and `GORDON_WEB_PUSH_SUBJECT`), the `TTL` and `Urgency`
  headers, and the `Topic` header, which names the task's id
  (`task-<id>`).
- **Catches**: on iOS and iPadOS, Web Push works only in Gordon added to
  the Home Screen (16.4 or later) and opened from there; the panel says
  so in a browser without Web Push. Android delivers through Google's
  push service.

**Deploying it** (Hollingsworth):

1. A P-256 key pair as a Secret (OpenTofu `tls_private_key` with
   `algorithm = "ECDSA"` and `ecdsa_curve = "P256"`): its
   `private_key_pem` mounted on the worker as `GORDON_WEB_PUSH_KEY_FILE`,
   with `GORDON_WEB_PUSH_SUBJECT` (a `mailto:` of the owner), and its
   `public_key_pem` on the web mode as `GORDON_WEB_PUSH_PUBLIC_KEY_FILE`.
   The web pod never gets the private key. Rotating the key invalidates
   every subscription: each browser subscribes again from the bell.
2. The worker's egress to the push services on 443
   (`fcm.googleapis.com`, `web.push.apple.com`,
   `updates.push.services.mozilla.com`, `*.notify.windows.com`).
3. The forward auth lets `/sw.js`, `/manifest.json`, `/icon-192.png` and
   `/icon-512.png` through without a session: the browser fetches the
   service worker again to update it, and the manifest and icons when
   the app is added to the Home Screen, sometimes without the session's
   cookie or after it expired; a redirect to the login page fails the
   service worker's update. These four files are public parts of the
   build (no data). The page links the manifest with
   `crossorigin="use-credentials"` all the same.

ntfy (`GORDON_NTFY_*`, a ready head's publisher) is unchanged and stays
on beside it until Web Push has proved reliable on the owner's devices;
its settings will stay tolerated once it is removed.

## Archived tasks and imported history

Some task rows were imported, once, from the retired tracker; nothing
reads it now. Its settings (`GORDON_VIKUNJA_URL`,
`GORDON_VIKUNJA_TOKEN_FILE`) are tolerated ("Removed settings" above).
What the import wrote stays:

- **Rows and ids**: an imported task is named by its Gordon id
  (`tasks.id`) like any other ("Tasks keyed by their Gordon id"); its
  creator, copied from its import snapshot, is `tasks.created_by` (the
  owner checks read it).
- **Archived**: an imported task that was done is closed and archived
  (`tasks.archived_at`): read-only. The worker refuses every command on an
  archived task but a `cancel` of a run still live on it and an
  `approve-subtasks` or `reject-subtasks`, the owner's from any origin
  or an ask's for the owner, which decides its proposals (their
  subtasks are live tasks) and leaves its status alone
  (`task-archived`), and a `set-relation` whose other task is archived;
  a chain never starts an archived subtask, and the web app shows it
  read-only. Nothing archives or unarchives a task.
- **History**: each imported task's creation and comments are transcript
  entries recorded older than every live entry (`historical`), read first
  ("Task transcript").
- **Attachments**: an imported attachment is a `task_attachments` row
  without an `upload_id`, its content in `task_attachment_chunks`, or
  `missing` saying why not (`too_large`, `not_found`).
- **Attachment copies**: an attachment copied from another task's
  (`copy_attachments`) is a row with `copied_from` (the source's id, no
  foreign key: the copy outlives its source) and no `upload_id`, its
  content copied whole; `(task_id, copied_from)` is unique, so a retried
  copy stores nothing new.

## Task commands

The model-free commands. A start, a cancel and a close decide their
runs from the task row's status and the ledger; the others are the writes of a Gordon action (an
existing one, or `create-subtask`'s, `create-task`'s, `ask`'s, `set-fix-suggestions`'s, `set-agent`'s, `set-resources`'s, `set-account`'s or `move`'s own), so the family that
action belongs to, if any, does the rest from the update it causes
(`ask`'s `ask-session` belongs to none: it records its reply itself, see
"Ask lane"). A `do` is no write at all but the owner's message: it is
decided as the follow-up families decide a `/gordon` comment:

| Command | Does | Then |
| --- | --- | --- |
| `start` | the agent assigned when the task has none (`agent` from the body, else the project's `default_agent`, else (no settings row) the global implementation agent when it is a configured one: see "Default agents"), then the implementation run dispatched once the assignment is made; with a task blocking it open, only the assignment, the row `queued`. A `chain` parent instead starts its chain: the agent assigned when it has none, the row `running` (`queued` while blocked) and its own decision requeued so its chain steps (unless the start assigned the agent: that update decides it) | the start notice (no label); a queued start runs once its blockers are done |
| `restart` | the task's latest run (`task-implement`, `task-followup`, `task-wake`, `alert-triage`, or a `pr-followup`, `pr-review` or `pr-conflict` on its pull request, found by its Gordon id; the newest created) submitted again when it ended `Failed`: its failed Kelos Task deleted first (`delete-run-task`: only that run's generation and only once finished, by its uid; one gone already is done; nothing is cancelled), then the same run as `<name>-retry<n>` (its identity, profile and built Task copied from `runs.task`, marked as the restart command's generation: the same branch, prompt, agent, effort, review round and pull-request head, its model and image re-pinned to its variant's current ones, as under "Subscription accounts"), the `agent_error_label` taken off. `n` is the failed run's own retry count plus one, shared with the limit restarts: a restart counts toward `GORDON_LIMIT_RESTART_MAX` and resets no cap (a review round is counted from the pull request's reviews, which a failed run did not post). A task run's restart makes the row `running`; a pull-request run's leaves it. Refused with `never-ran` (no such run: send `start`), `running` (it, or an implementation run, is still pending or running), `not-failed` (it succeeded or was cancelled), `failed-run-pruned` (its built Task was dropped after `GORDON_BODY_RETENTION`), `restart-name-too-long`, `task-done` on a done or won't-do task, `task-deleted`, and as a `start` is: `proposal-not-approved`, the no-agent label, the project's start rules, and `ops-not-owner` for an ops run an agent or an ask sent | the start notice; the usual failure notice if the restart fails too |
| `cancel` | the live runs cancelled, the live pull-request runs the task leads (its `pr-followup`, `pr-review` and `pr-conflict` runs, found by its Gordon id) with them, and a stop notice posted that says to send `<trigger> start` for a new agent, the row back in `backlog`; with no live agent run, a `queued` start dropped back to `backlog`, or a `chain` under way paused (`backlog`), its live pull-request runs stopped as well under the same notice; in `review` or `ready_to_merge` (an agent run left live), or with no agent run live and nothing to drop or pause, only the live pull-request runs stopped, under the `pr-runs-stop` notice (it says to send `<trigger> re-review` to review the head again), the row left as it is (`pr-runs-stopped`); refused with `pr-open` in `review` or `ready_to_merge` with no live pull-request run, and `no-live-agent` otherwise | — |
| `close` | the live runs cancelled, the `Won't Do` label, the task marked done | the done cleanup |
| `complete` | the live runs cancelled, the task marked done (no `Won't Do` label: done, as a merged pull request or a finished chain closes it), the row `done`; refused with `task-done` on a done task | the done cleanup |
| `re-review` | a synthetic `pull_request` `synchronize` of the task's latest linked agent pull request at its fresh head | the review family (a head already reviewed stays a duplicate there) |
| `merge-when-green` | the `auto_merge_label` as its `auto_merge_label_creator` made it | the readiness family merges a ready head |
| `cancel-merge-when-green` | the `auto_merge_label` taken off; the duplicate `auto-merge-unset` when the task does not carry it as its `auto_merge_label_creator` made it, refused with `auto-merge-not-configured` without the label and its creator configured and `task-done` on a done task | the readiness family no longer merges the task's pull request |
| `merge` | the task's open agent pull request merged now (`merge-now`), pinned to its fresh head, once the task is `ready_to_merge` and its thread holds the ready-to-merge notice of that head; refused with `task-done` on a done task, `auto-merge-set` while the task carries the `auto_merge_label` as its `auto_merge_label_creator` made it (the readiness family merges it), `no-open-pull-request`, `pull-request-closed`, `draft`, and `not-ready-to-merge` otherwise (a head pushed since the notice among them) | merge-close closes the task; a merge GitHub declines gets MERGE REFUSED |
| `set-relation` | the relation (`parent`, `subtask`, `blocked_by`, `blocking`, `related`) added, or removed with `"remove": true`, between any two tasks, whatever their projects. A parent, subtask, blocker or blocked task that would close a cycle is refused with `relation-cycle`: the fresh task already stands the other way to the other task, or Gordon's stored relations of that kind (`task_relations`) lead back from it | the requeues: the relation is written to `task_relations` at once, and so shows in the web app |
| `run-steps` | the next post-merge step's runner Task (the first, or a failed one again as its next attempt) | the post-merge steps family runs the rest (see "Post-merge steps") |
| `retract` | the task's queued messages taken back: each follow-up still waiting for its Task (only the one answering the Gordon message `message`, when one is given) finished under the admission lock, its submission cancelled; one whose Task was created meanwhile is left running. When the retraction leaves no run of the task answering it (none unfinished, and no finished run whose Task Kelos still runs), the row goes from `running` to `waiting_on_you`, decided after the admission lock is released, on the task's locked row; refused with `nothing-queued` when nothing is queued | — |
| `ask` | the owner's `text` posted to the project's warm Session (see "Ask lane"), on an open or a closed (done or won't do) task alike, whose status it leaves alone but on an ask-mode task, which it makes running from the backlog or waiting on you, and its reply (or its dead-letter) waiting on you again once no other ask on the task is unanswered; its reply on an open task with no live run notifies the owner, whatever the mode; refused with `ask-lane-off` when the project has no `ask_session`. On the global chat task, posted to `global_session` instead (refused `global-chat-off` without it), one of the two commands that task takes (with `restart-session`): every other is refused `global-task` (see "Global conversation"). On a project's chat task, posted to the project's Session as a chat, likewise: every other is refused `project-chat-task` (see "Project chats") | the Session's reply joins the transcript when its turn ends |
| `fan-out` | the owner's `text` posted to every ask Session of the project side by side: its `ask_session` and each `fan_out_sessions` entry (see "Ask lane"), one `ask-session` action each; refused with `fan-out-off` when the project has fewer than two (the web app's `sendMessage(mode: FAN_OUT)` refuses it before storing it) | each Session's reply joins the transcript under its agent when its turn ends |
| `do` | the owner's `text` (Markdown) as a message to the task's agent, owned by Gordon: the command's inbox row is the message and that row's id its id. Work on a started task only: on a task started (its row `running`, `review`, `ready_to_merge` or `waiting_on_you`) or whose pull request is open (`pr open`), a follow-up on the branch, decided as a `/gordon` comment on the task is (same blockers: `no-agent-label`, the assignment's; same status change to `running`), into the same family's run (`task-followup`), named `grdn-<task>-<project>-followup-msg<id>` and carrying `message_id` where a comment's carries `comment_id`; on any other open task (backlog, queued: not started), refused `task-not-started` (family `task-command`: nothing assigned, started or queued; the `start` command above starts it), and the web app's reply box (`messageModes`) offers no do there; on a closed task (done or won't do), refused `task-done`. A follow-up waits behind the run answering the task, counts against the limits and is retracted (`retract`). No reaction (there is no comment); when refused, the refusal is the decision's reason and a notice in the thread. The message, its start notice and the agent's reply are all on the task's thread | the follow-up run; its start notice on the task's thread |
| `note` | nothing but the owner's `text` (Markdown) recorded in the task's transcript as an `owner_message`, detail `note`: no run, no ask, no status change. Agents read it: run prompts' transcript quotes it as `<owner> (owner, note)` and the MCP server's `read_transcript` returns it, under every token, as an `owner_message` entry with detail `note`. Refused only on an archived task | — |
| `comment` (agents only) | the agent's reply recorded on the task's thread (see "Agent MCP server") | — |
| `create-subtask` (agents only) | a task created in Gordon in the task's project, then related as its subtask | — |
| `create-task` (web app, the cluster triage's `file_triage_task`: see "Cluster triage identity", and a task agent's `create_task`: see "Agent MCP server") | a task created in Gordon alone ("Tasks Gordon creates") in the named project, titled and described as asked, under the create key `task:<project's id>/<key>` (by which a retry finds it instead of creating another), with its typed fields (`new_task`: `agent`, `mode` `ask`, `do` or `ops` with `ops_target` (`cluster`, `aws` or `ansible`; only the web app's command, and only a target covering the project, else `ops-target-not-covered`), `effort`, `priority` (`low`, `normal`, `high` or `urgent`; left out, normal), `cores`, `memory`, `account`, `local`, `manual_steps`, `auto_merge`, `relations`, `request_relations`, `send`, `ask_first`), each left out taking the project's settings read at the decision (the agent: `default_agent`, else (no settings row) the global implementation agent when configured, else the project's `auto_assign_variant`, else `default_variant`; the effort: `default_effort`, for the default agent only; the mode: `default_mode`, do for ask without an `ask_session`; cores and memory: no choice, so the configured defaults; a `file_triage_task` is always do). The row holds the agent, mode, ops target, effort, named resource choices and flags; its labels (in Gordon) are the flags' labels and `auto_merge` as the `auto_merge_label` its `auto_merge_label_creator` made; the relations (`parent`, `blocked_by`, `related`, ...) are Gordon's, each related task (by Gordon id) checked before anything is created; a `request_relations` entry (`kind` `related`, `blocked_by` or `blocking`, `project`, `key`: an earlier create-task's) becomes a relation to the task that create-task made, the action deferred (limit `filed-blocker`) until it exists and failed for good once that create-task is refused, failed or done without a task; one naming a project the routing file does not name is refused with `project-not-configured`. Refused with `project-not-configured` for a project the routing file does not name, `no-default-agent`, `unknown-agent`, `unknown-effort`, `unknown-cores`, `unknown-memory`, `unknown-account` (an account the task's agent's runner does not list), `account-disabled` (an account the global settings do not offer, see "Subscription accounts"), `ask-lane-off` or, for `auto_merge` without the label and its creator configured, `auto-merge-not-configured`; it waits (`retry`) while the settings cannot be read. A command on a project, not a task: inbox kind `command/project`, delivery `command/project/<project>/<key>`, no project scope. A task branched from a message (`new_task.branched_from`, the transcript entry's id, with exactly one `parent` relation, the message's task) is recorded in that parent's thread: the command at the decision, and once the action created the task, the task itself (see "Task transcript"); the action is not applied before that entry is written. With `attachments` (at most 10 ids of `POST /api/uploads`, `createTask` refusing an id no upload has), once the task is created the uploads are copied into Gordon's attachments of the task, all or none and each once, before the first message is queued, a task done before its setup included; an upload gone, or copied into another task already, fails the action for good, leaving the task created and its parent's thread entry but no first message. With `copy_attachments` (at most 10 ids of existing attachments, an agent's `create_task` or `create_subtasks` item included), once the task is created, after its uploads, each attachment is copied into the task's attachments, content included, all or none and each once; one gone or without stored content fails the action for good the same way | with `send`, Gordon's own command on the new task (delivery `command/task/<Gordon id>/gordon-new-task`, header `X-Gordon-Synthetic: new-task`), queued once the task is set up: a `start` (do and ops: the run reads the description) or, in mode ask, an `ask` of the description (the title without one); with `ask_first` (a do task, refused with `send`, another mode or by an agent, and `ask-lane-off` without an `ask_session`), an `ask` of the description (the title without one) under the key `gordon-ask-first` (see "Ask-first tasks") |
| `create-subtasks` (agents only) | the agent's subtasks of its own task, created through `create-task`'s path in the task's project with the task as parent (see "Agent subtasks"): each a `do` proposed; with `wake`, the agent's wake request over them. With `standalone` (no `wake`, no `blocked_by`; nothing sends it any more), standalone tasks related to the task instead, each in the project its item names ("Standalone proposals") | the parent's `subtasks-proposed` notice lists the proposals waiting for the go; the scheduler starts the approved ones. A standalone batch's `tasks-proposed` notice lists its tasks with their projects; nothing starts an approved one but the owner |
| `wait-for-subtasks` (agents only) | the agent's wake request over the agent subtasks it names (Gordon ids), or every one no fired wake reported | the wake, once they are all settled |
| `approve-subtasks`, `reject-subtasks` (owner, and an ask for the owner through `approve_subtasks`, `reject_subtasks`) | the owner's go or no-go for the task's proposals named in `proposals` (1 to 64 proposal ids: the web app sends the ones its page shows, "all" included; an empty list is refused); only the owner's one-word `/gordon approve-subtasks` or `/gordon reject-subtasks` comment names none, and it decides every proposal still proposed when the worker processes it, one an agent proposed after the comment was written included; each decided exactly once; a rejected subtask already created closed as won't do; with `start`, the same command also starts the task's chain (a chain parent not under way starts as `start` starts it), refused whole, approving nothing, as a start of the task is (task-done, task-archived, run-active, in-progress, no-agent-assignee) | approved ones join the scheduler's set; a pending wake the decision settles fires |
| `set-flag` (agents only) | the flag's label (`local`, or `manual steps after merge` for `manual_steps`) added or removed in `task_labels` | the row's flag, written with the label |
| `set-fix-suggestions` | the task row's fix-suggestions flag set to `fix_suggestions` (`true` or `false`) in Gordon's store: a `set-fix-suggestions` action on `task/<id>`, value `on` or `off`, its key ending in the command's (each command its own write; the last one decided wins). A task without a row has no flag: the action is done without a write | the task's pull requests count review bots' suggestions, or stop, from their next review or readiness pass |
| `set-agent` | `agent` (a configured agent variant) made the task's one agent: a `set-agent` action on `task/<id>`, value the agent, its key ending in the command's, that writes the task row's `agent` on the task lock's transaction; an action a set-agent of the task queued after it supersedes (one not dead-lettered or cancelled) changes nothing, whichever takes the lock first. Rejected with `unknown-agent`, with `unknown-account` for an agent whose runner lists accounts but not the task row's account (a runner without accounts ignores it), and with `unknown-effort` for an agent whose runner does not take the task row's effort (a row without one takes any agent); refused with `task-done`, `no-agent-label`, `run-active` while an implementation run of the task is live (it keeps the agent it started with). A command naming the task's current agent still queues the action, which then writes nothing unless an earlier set-agent still queued changes the agent first, so the last command wins. The row's effort is left as it is | the task's next start, follow-up, conflict run and wake take the agent (its model) and the row's effort, refused with `unsupported-effort` only when the runner's efforts changed since |
| `set-mode` (web API only: `setMode`) | the task's `mode` (`do`, or `ops` with `ops_target` `cluster`, `aws` or `ansible`) made the row's: a `set-mode` action on `task/<id>`, value `do` or `ops:<target>`, its key ending in the command's, that writes the task row's `mode` and `ops_target` on the task lock's transaction; an action a set-mode of the task queued after it supersedes (one not dead-lettered or cancelled) changes nothing, so the owner's last command wins. The event parser refuses it on any row but the web app's (its header, a `web-` key, neither synthetic nor an agent's), and the `/v2/` API refuses it. Refused with `task-done`, `task-archived`, `mode-not-settable` on an ask, `ops-target-not-covered` for a target that does not cover the task's project, and `run-active` while an implementation run of the task is live | the task's next start runs its target's run, or its implementation run (see "Ops runs") |
| `set-resources` | the task row's `cores` and `memory` choices set to `resources` (`{"cores","memory"}`, each the name of a `core_choices` / `memory_choices` choice of the worker's dispatch configuration, `""` for none: NULL, `default_cores` / `default_memory` decide): a `set-resources` action on `task/<id>`, detail the choices (JSON), its key ending in the command's, that writes the row on the task lock's transaction (a task without a row has nothing written); an action a set-resources of the task queued after it supersedes (one not dead-lettered or cancelled) changes nothing, whichever takes the lock first, so the owner's last command is the row's whole choice. Rejected with `unknown-cores-choice` or `unknown-memory-choice` (a worker without Kelos lists no choice); refused with `task-done` and `task-archived`. A live run keeps the resources it started with: the change applies from the task's next run. A NULL choice leaves the default choices to decide (see the dispatch's row choices) | its next runs request the choices' cores and memory limit |
| `set-account` | the task row's `account` choice set to `account` (the name of an account the runner of the task's agent lists, else, without one agent (none, or several), the project's default agent's, as a start naming no agent picks it, else `default_variant`'s, and with several agents every agent's runner that lists accounts too; `""` for none: NULL, the runner's `default_account` decides): a `set-account` action on `task/<id>`, value the account, its key ending in the command's, that writes the row on the task lock's transaction (a task without a row has nothing written); an action a set-account of the task queued after it supersedes changes nothing, so the owner's last command wins. Rejected with `unknown-account` (a runner without accounts lists none) and `account-disabled` (an account the global settings do not offer: see "Subscription accounts"); refused with `task-done` and `task-archived`. A live run keeps the account it started with: the change applies from the task's next run (see "Subscription accounts") | its next runs take the account's credential Secret |
| `edit` (agents only, through `edit_task`) | the fields of `edit` (`title`, `description`, `mode`, `agent`, `effort`, `priority`; at least one, each left out unchanged; `edit_task` no longer sends `mode`, which an earlier stored command may still carry) written on the task: its `agent` through a `set-agent` action and its `mode` (`do` only) through a `set-mode` action as the owner's commands write them, the rest through one `edit-task` action on `task/<id>`, value `edit`, detail the fields (the description rendered to HTML, raw HTML dropped, as a `create-task`'s; `""` effort clears it; a priority is never cleared) and `by`, the command's `author`, else the task's one agent; each action's key ends in the command's. The `edit-task` action writes the task row's `title`, `description` (`description_format` `html`, `description_edited_at` and `description_edited_by` when it changes, so the transcript records the description edit under `by`), `effort` and `priority` on the task lock's transaction, each field unless an `edit-task` of the task queued after it (one not dead-lettered or cancelled) sets that field too; an archived row is left as it is. An edit of `mode`, `agent` or `effort` is rejected with `unknown-agent`, `unknown-account` or `unknown-effort` (the effort the edit's agent, else the task's, does not take), and refused, the whole edit with it, with `task-done`, `no-agent-label` (an agent), `mode-not-settable` (a mode on an ask task), `run-active` while an implementation run of the task is live, the caller's own included, and `pr-open` while it is in `review` or `ready_to_merge` or its latest linked agent pull request (read fresh) is open; `title`, `description` and `priority` alone are written whatever the task's state but archived (`task-archived`). The command's entry (detail `edit` and the fields' names, with the values of `mode`, `agent`, `effort` and `priority`: `edit title priority high`) is the author's | the task's next runs take the new agent, mode and effort |
| `move` (owner, and agents through `move_task`) | the task moved to `project` (a configured project's name): a `move-task` action on `task/<id>`, value the project's configured `id`, detail its name, its key ending in the command's, that writes the task row's `project` on the task lock's transaction; an action a move of the task queued after it supersedes changes nothing. Rejected with `unknown-project`; refused with `run-active` while an implementation run of the task is live (the owner's move only: an agent's, keyed `mcp-`, is not), `pr-open` while it is in `review` or `ready_to_merge` or its latest linked agent pull request (read fresh) is open, and `task-archived`; a move to the task's own project is the duplicate `same-project`. The action is deferred (no attempt counted) while a run of the task (implementation, follow-up, wake or alert triage) is live, and cancelled when the task is in `review` or `ready_to_merge` by then: so the agent of a misfiled task moves it from its own run, and the move applies once that run ended (`get_request_status` answers `applying` until then). Its runs, branch and transcript keep their names (they are keyed by the task's ids, not its project). A planning Session's move carries its request (`plan_request`) and re-plans the task in its new project ("Re-plan of a moved task") | the task's next runs take the new project's Workspace, repository and settings |
| `delete` (owner only) | a task filed by mistake: its live implementation runs cancelled, its latest linked agent pull request (read fresh), when open, closed unmerged (a `close-pull-request` action, after the cancel), an open task closed as `close` closes it (the `Won't Do` label, then done; keys ending in the command's), the row `wont_do` (a closed row keeps its status), and `tasks.deleted_at` set in the decision's transaction: the board, the list and the inbox (`Tasks`) leave the task out, its page, transcript and runs stay. A task deleted already is the duplicate `task-deleted`; refused with `task-archived` | — |
| `restart-session` (owner only: the web app's `restartChatSession`, the `/v2/` API) | the restart of a chat task's Session (see "Restarting a chat's Session"): on the global chat task the `global_session`, on a project's chat task the Session its chat's asks go to (its chat agent's, else its `ask_session`); a `restart-session` action on `kelos-session/kelos-agents/<session>`, valued `<task id>/<command key>`, its detail the task and the time the command was received. Refused `global-chat-off` or `ask-lane-off` without that Session, and `not-chat-task` on any other task | a notice in the chat's thread once the pod is deleted, or why there was nothing to restart |
| `cancel-build` (web app: `cancelBuild`) | the cancel of image build `build` (a request id: its own row, or the branch-head row that merged it), read fresh: a `cancel-image-build` action on the build's queue (`image-build/<image>/<environment>`, key ending in the command's) cancels it as `policy.owner`, deleting its Task when it runs; a build finished meanwhile is left as it is. Refused with `image-builds-off` without a catalogue, `build-not-found` or `build-finished`; it waits (`retry`) while the build cannot be read. A command on no task: inbox kind `command/global`, delivery `command/global/<key>`; its row notes the action's end (`created`, or `failed <why>`), which `cancelBuildOutcome` reads (see "Builds") | — |
| `approve-plan` (owner only: the web app's `approvePlan`, the `/v2/` API) | the owner's approval of plan revision `revision` of the task, the latest (see "Plan revisions"), a one-task plan's with the owner's `plan_choices` in place of the revision's: its execution choices resolved now and recorded with the approval (`task_plans`, in the decision's transaction, only while `revision` is still the latest and none is approved), the row back in `backlog` from `waiting_on_you`, and an `apply-plan` action on `task/<id>` (value the revision) that keeps the task's title and description in `task_plans`, then gives the task the revision's title and brief (an `edit-description` transcript entry by `policy.owner`). A one-task plan's `apply-plan` also writes the resolved agent, effort, cores and memory to the task row and, in the same transaction, queues Gordon's own `start` of the task (`gordon-plan-start`), decided as any start; a children plan creates each child as an approved subtask of the task through `create-subtasks`' path (batch `t<id>.plan`, each create after the one before it, its blockers its `blocked_by`), which the agent subtask scheduler starts as their blockers allow: the parent gets no run of its own. A child whose create fails is recorded failed with why ("Agent subtasks"), the ones created stay. Refused with `task-done`, `task-archived`, `not-do-task`, `no-plan`, `unknown-plan-revision`, `plan-changed` (a newer revision exists, `stale`), `in-progress` (the row `queued`, `running`, `review` or `ready_to_merge`, or a run of the task's work ever recorded, a moved run aside: see "Moved runs"), `no-agent-label`, `proposal-not-approved`, a choice no longer configured (`unknown-agent`, `unknown-effort`, `unknown-cores-choice`, `unknown-memory-choice`, `unknown-account`; never replaced by a default), `no-default-agent`, and for a children plan `subtask-depth` and `plan-choices-children` (the owner gave it a choice); the approved revision again is the duplicate `plan-approved`, whatever its key | the start's run, or the children's runs, the start notice each |
| `keep-plan` (owner only: the web app's `keepPlan`, the `/v2/` API) | plan revision `revision`, the latest, kept for later as an unapproved draft: the keep recorded (`task_plans.kept_revision`, `kept_by`, `kept_at`, in the decision's transaction, only while `revision` is still the latest and none is approved), the answered planning request that put the task in `waiting_on_you` superseded (`kept`), and the row back in `backlog` from `waiting_on_you`. The revision stays approvable (`approve-plan` from `backlog`). Refused with `task-done`, `task-archived`, `not-do-task`, `no-plan`, `unknown-plan-revision`, `plan-changed` (`stale`), `plan-approved` (the approved revision is no draft) and `not-waiting-on-plan` (no answered planning request holds the task in `waiting_on_you` with no run of its work ever recorded, a moved run aside: see "Moved runs"); the revision kept already, the row in `backlog`, is the duplicate `plan-kept` | — |
| `plan-now` (owner only: the web app's `planNow` and `createTask`'s `planNow`, the `/v2/` API; Gordon's own `gordon-plan-now` of a task created with it, and its `gordon-replan-` re-plan of a task its planning Session moved: "Re-plan of a moved task") | a planning request (see "Planning requests"): an `ask-session` action on the project's planning Session (its `ask_session` by default: see "Default agents") whose detail carries `plan_request` (the command's key), the message the planning rules and the owner's optional `text`, under a planning token that only reads, moves a misfiled task, files and relates a task the owner asks for and proposes the plan; the request recorded `waiting` (`task_planning`, in the decision's transaction), and a task its answered request put in `waiting_on_you` back in `backlog`. It starts nothing. Refused with `task-done`, `task-archived`, `not-do-task`, `ask-lane-off`, `in-progress` (the row `queued`, `running`, `review` or `ready_to_merge`, a run of the task's work ever recorded, a moved run aside, or `waiting_on_you` for anything but its planning, unless its work runs are all moved runs: see "Moved runs"), `planning-pending` (a request still `waiting` or `planning`) and `plan-approved` | the Session's reply |
| `cancel-planning` (owner only: the web app's `cancelPlanning`, the `/v2/` API) | the task's open planning request superseded (`cancelled`), in the decision's transaction; a task its answered request put in `waiting_on_you` back in `backlog`. Its late reply is archived as superseded. A `failed` request of a task in `backlog` is superseded (`cancelled`) the same way, the task left there (the failed panel's Keep for later). Refused with `task-done`, `task-archived` and `no-planning` (no request `waiting`, `planning`, `needs_answer` or `plan_ready`, nor a `failed` one of a task in `backlog`) | — |
| `plan-run` (Gordon's own only, under `gordon-plan-run-<digest>`: the ask lane's hand-off of a planning request its busy Session held back, see "Plan runs") | a `task-plan` run dispatched for the request, which becomes `planning` under it (in the decision's transaction). Ignored `plan-run-stale` once the request is no longer the task's pending handed one, refused `task-done`; a run the router or the builder refuses fails the request `run-refused` | the plan run's answer |

The worker refuses from the task row and the fresh task, and the refusal
is the decision's reason: `task-done`, `in-progress` (a row `running`,
in `review`, `ready_to_merge` or `waiting_on_you`; a start of a row
its answered planning request put in `waiting_on_you`, with no run of
the task's work ever recorded but moved runs ("Moved runs"), is not refused), `no-agent-label`,
`no-agent-assignee`, `other-agent-assigned`,
`unknown-agent`, `ops-not-owner` (a start of an ops task that is not
the owner's), `ops-target-not-covered`, `ops-target-unknown` (see "Ops
runs"), `mode-not-settable`, `no-live-agent`, `pr-open`,
`no-open-pull-request`, `pull-request-closed`, `draft`,
`auto-merge-not-configured`, `post-merge-steps-off`, `no-pending-steps`,
`waiting-for-argocd`, `nothing-queued`, `ask-lane-off`, `fan-out-off`, `subtask-depth`,
`not-agent-subtask`, `nothing-to-wait-for`, `unknown-proposal`, `no-proposals`, `owner-only`, `no-wake`,
`wake-no-run`, `proposal-not-approved` (a start of an agent's subtask the owner has not approved), and the duplicates `run-active`, `run-exists`,
`auto-merge-set`, `auto-merge-unset`, `relation-set`, `flag-set` and `proposals-decided`; a `set-relation` also `relation-cycle`; a `move` also `unknown-project`
and the duplicate `same-project`; a `delete` the duplicate `task-deleted`; a `set-resources`
`unknown-cores-choice` and `unknown-memory-choice`; a `set-account` `unknown-account`; a plan command `not-do-task`,
`no-plan`, `unknown-plan-revision`, `plan-changed` and the duplicate `plan-approved`, an `approve-plan`
`plan-choices-children`; a `plan-now`
`planning-pending`, a `cancel-planning` `no-planning`. A start that dispatched is the
decision's `dispatch`, one waiting for its blockers `act` with reason
`blocked`; a cancel that dropped a waiting start is `act` with reason
`blocked`.

`POST /v2/tasks/{id}/commands` (the Gordon task id) takes
`{"command","agent","relation":{"kind","other_task","remove"},"message","text","proposals","fix_suggestions","project","resources":{"cores","memory"},"account","revision","plan_choices":{"agent","effort","cores","memory"}}` (at most
128 KiB, nothing else; `agent` only with `start` and always with `set-agent`, 1 to 64 of
`A-Z a-z 0-9 . _ -`; `message` only with `retract`, a positive Gordon message id
(the `message/<id>` ref of a `do`'s transcript entry); `text` only and always with `ask`, `fan-out`, `do` and `note`, and
optional with `plan-now` (never with `cancel-planning`, which takes nothing), Markdown of at most
16 KiB, UTF-8 without NUL and not blank; `proposals` only and always with `approve-subtasks` and `reject-subtasks`, 1 to 64 positive proposal ids;
`start` (a boolean) only with `approve-subtasks`; `fix_suggestions` (a boolean)
only and always with `set-fix-suggestions`; `resources` only and always with `set-resources`, both names,
each `""` or at most 64 bytes of printable UTF-8;
`account` only and always with `set-account`, `""` or at most 64 bytes of printable UTF-8;
`revision` only and always with `approve-plan` and `keep-plan`, a positive plan revision;
`plan_choices` only with `approve-plan`, each optional (`""` or absent gives none), `agent` 1 to 64 of
`A-Z a-z 0-9 . _ -`, `effort` 1 to 32 of `a-z 0-9 -`, `cores` and `memory` at most 64 bytes of printable UTF-8;
`project` only and always with `move`, 1 to 64 of
`A-Z a-z 0-9 . _ -`; `relation` only and always with `set-relation`, its
`other_task` a Gordon id; the agent commands are
refused, 400 naming the MCP server, as is Gordon's own `wake`, and `create-task`, which names a
project, 400) and an `Idempotency-Key` header (1 to 128 of
`A-Z a-z 0-9 . _ : ~ -`, not starting with `mcp-`, which agents' commands
use, nor `gordon-`, which Gordon's own start commands use, nor `web-`,
which the web app's commands use: 400). Only
Gordon's own start (the `X-Gordon-Synthetic` header) may name a chain
parent (`chain`); the body takes no such field. It stores the command in the inbox as delivery
`command/task/<task id>/<key>` (the task's Gordon id) with no project scope (a command never
waits behind a project's deliveries) and answers 202
`{"task_id","command","delivery_key","duplicate"}`; a key
already sent for the task answers `"duplicate": true` without `command`:
the first command sent with it is the one decided, and the repeated body
is not checked against it (a `do` sent again under its key is the same
message: the same inbox row, the same id, the same run). `GET /v2/tasks/{id}` is the status read:
`{"task_id","project","title","status","mode","agent",
"effort","local","manual_steps","fix_suggestions"}`.
`GET /v2/tasks/{id}/plan` is the plan read (see "Plan revisions"):
`{"task_id","latest","revisions","approval"}`, `latest` the latest
revision (null without a plan), `revisions` every one oldest first, each
`{"revision","title","brief","outcome","scope","exclusions","acceptance",
"assumptions","questions","shape","task","rationale","children",
"author","created_at","kept_at"}` (`kept_at` null unless Keep for
later kept that revision), and `approval` null before one, else
`{"revision","approved_at","resolved","applied","original_title",
"original_description","original_format"}` (the `original_*` null until
its `apply-plan` ran). Both need the owner's identity ("The
/v2/ listener"); refusals are `{"error"}`: 400 a bad id, key or body, 401
or 403 the identity, 404 an unknown task, 405 another method (with
`Allow`), 413 a larger body, 503 when the routes are off, the database
fails or four requests are already in flight.

Gordon takes no task comment any more: the web app and the `/v2/` API
send these commands. The owner's one-word comment `/gordon <command>`
(`start`,
`cancel`, `close`, `complete`, `re-review`, `merge-when-green`, `cancel-merge-when-green`, `merge`, `run-steps`, `retract`: every queued message,
`approve-subtasks` and `reject-subtasks`: every proposal still waiting), and `/gordon set-resources
<cores> <memory>` (two choice names, `default` for none; a name with a blank cannot be sent this way),
keyed `gordon-comment-<comment id>`, sent the same command
instead of a follow-up when comments were read: 👀 when it acted or dispatched, 👀 and a notice naming
the reason when it was refused.

## Agent MCP server

The worker serves an MCP server for agents on `GORDON_MCP_LISTEN_ADDR`
(off when unset): Streamable HTTP at `POST /v2/mcp`, one JSON-RPC 2.0
message per request answered as `application/json` (no server-sent
stream, no session id, no batches), MCP revisions `2025-06-18`,
`2025-03-26` and `2024-11-05`. It lives in the worker because its tools
read what the worker holds: the task rows, relations and transcript (the
worker role reads them, descriptions included) and Gordon's stored
attachments. Its writes go to Gordon's database only: the post-merge
steps a task declares, and the agent commands its write tools store in
the inbox, which the worker then decides and writes through
the outbox like any command. Nothing it does writes to GitHub.

Authentication is a task token, `Authorization: Bearer
gmcp1_<task id>_<MAC>` (the task's Gordon id; exactly one
`Authorization` header, the scheme in any case, as on the token
listener and on every route of the agent listener), the MAC an HMAC-SHA256
of `gordon-mcp/v2/task/<task id>`
under `GORDON_MCP_KEY_FILE`, the cluster triage's identity token (see
"Cluster triage identity"), which reaches only that identity's tools, a
workstation agent's identity token (see "Workstation agents"), which
names the task of every call, or an ask's token (see "Ask token"), which reads any task's row,
transcript, relations, subtasks and attachments (not its post-merge
steps), finds tasks with `search_tasks`, reads the GitHub App's rate limits,
the usage report and the agent roster (`list_agents`), and creates and updates tasks
(subtasks, relations, flags, moves) but posts no comment and starts no run of its task unless it sends the owner's start or do (`start_task`, `send_do`, see "Ask token"). The worker renders it into a run's Task as
`{{.mcp_token}}` for every run whose identity names a task (the task
families; not pull request runs): a template that names it builds only
with the key set, so a missing key refuses the Task rather than render an
empty token. A Task holding the token shows it to whoever reads Tasks or
pods in its namespace, so a template should read it from a Secret
instead: `{{.mcp_token_secret}}` (set and unset as `mcp_token` is) is
`gordon-mcp-task-<task id>` (`dispatch.MCPTokenSecretPrefix`), which a
pod env entry names in a `secretKeyRef` with the key `token`
(`dispatch.MCPTokenSecretKey`). That env entry is `GORDON_MCP_TOKEN`
(Hollingsworth's task families, and the name the tests' templates
use): Gordon never reads it, but the `gordon` AgentConfig's header,
`Authorization: Bearer ${GORDON_MCP_TOKEN}`, does, since an
AgentConfig is a static resource that cannot hold a per-task token and
Claude Code expands `${VAR}` in its MCP headers. Before it creates a Task that references
such a Secret, the submitter applies it in the Tasks' namespace (a forced
server-side apply as field manager `gordon`, Opaque, that one key: `create`
and `patch` on Secrets, no read; `gordon_kelos_requests_total{op="apply-secret"}`),
on every submission, so the Secret follows a rotated key at the task's next
run. A refused apply fails the submission like a refused Task (result
`refused`), any other failure is retried, and a worker without the key
never submits such a Task. A run's own task's Secret needs no grant in
its profile's `secrets`; another task's is refused
(`task-spec-secret-not-granted`). The deployment must hold the worker's
Secret writes to that prefix and let a Task read only its own task's
(Hollingsworth: `helm/gordon` `worker.mcp.tokenSecretPrefix`, `helm/kelos`
`executionProfiles.taskTokenSecretPrefix`). Nothing deletes a task's
Secret. A token is deterministic (a rebuilt Task renders the same
spec), names one task and never expires; rotating the key revokes them
all. Refusals are plain text: 401 without a valid token (with
`WWW-Authenticate: Bearer`), 403 with an `Origin` header (a browser page,
never an agent), 405 another method than `POST`, 413 a body over 64 KiB
plus the base64 of a 10 MiB image (`attach_image`'s cap), 503 with eight
requests in flight, or three of the same token's (so one
run holding slow bodies cannot take every slot), or with two bodies over
64 KiB already held, or one of the same token's (each holds an image while it is answered). Each request's reads
are bounded to 30 s.

A token other than an ask's (see "Ask token") reads its own task and
the tasks directly related to it (parent,
subtask, blocked by, blocking, related, from Gordon's `task_relations`);
any other task id is refused with the same message whether or not it
exists. `list_relations` and `list_subtasks` of a related task list only
its relations to tasks in that scope, never a task two relations away. Tools (`tools/list`; each takes an optional `task_id`, a Gordon
task id, defaulting to the token's task, but `github_rate_limits`, which
names no task; all annotated read-only but `set_post_merge_steps` and the
write tools, which take no `task_id` but `move_task` and `edit_task`; `create_task`
writes no task of the token's but a new one; `start_task`
requires a `task_id` and starts no task of the token's but one it filed or a subtask of it; `get_request_status` is
read-only and names a write's `request_id`):

| Tool | Answer (`structuredContent`, and the same JSON as text) |
| --- | --- |
| `get_task` | `{"id","project","title","status","mode","agent","priority","effort","local","manual_steps","fix_suggestions","own","description","description_format"}`, `priority` the task's (`low`, `normal`, `high` or `urgent`, `normal` by default; `tasks.priority`, read by Gordon id), the description the task's row holds (see "Task descriptions"), `description_format` `html` or `markdown`, empty while the row has none |
| `read_transcript` | `{"task_id","entries":[{"id","at","source","kind","author","detail","ref","body","body_omitted"}],"next"}`: `after` (default 0) and `limit` (default 100, at most 200) page like `GET /v2/tasks/{id}/transcript`; the owner's notes are returned like any entry (`owner_message`, detail `note`), and the description, like the task, ask and planning tokens' instructions, tells the agent to read them before planning or answering, the later of a note and the description winning; a GitHub `comment` (anyone but the owner, an agent or a review bot's review) has no `body` and `body_omitted: true`, as in a run's prompt, its `ref` the comment's URL |
| `list_relations` | `{"task_id","relations":[{"kind","task":{"id","project","title","status","mode","agent","priority"}}]}`, `kind` one of `parent`, `subtask`, `blocked_by`, `blocking`, `related`, ordered by kind then id |
| `list_subtasks` | `{"task_id","subtasks":[{"id","project","title","status","mode","agent","priority"}]}`, `priority` as `get_task`'s |
| `list_attachments` | `{"task_id","attachments":[{"id","name","mime","size","created","missing"}]}`, oldest first, from Gordon's `task_attachments` (imported from Vikunja, uploaded in the web app, or copied from another task's attachment by `copy_attachments`): `id` is Gordon's, `missing` (left out when stored) why its content is not. |
| `get_attachment` | `attachment_id` (required, a Gordon id listed on the task; any other id is not found): its metadata as text, then its content from Gordon's store (one without content is not found, with why): an `image`, `text` (a `text/*`, JSON, XML or YAML type that is UTF-8) or an embedded `resource` blob (`gordon://tasks/<id>/attachments/<attachment id>`); over 4 MiB is refused |
| `set_post_merge_steps` | `steps` (required; no `task_id`: the token's own task only) `[{"recipe","args","after_argocd_app"}]`, at most 20, replacing the steps declared before (`[]` clears them), checked against `post_merge_steps` (see "Post-merge steps"): the steps tools' answer |
| `list_post_merge_steps` | `{"task_id","declared":[{"recipe","args","after_argocd_app"}],"merge":{"commit","pull_request","steps":[{"recipe","args","after_argocd_app","position","run":{"name","attempt","finished","phase"}}]}}`, `merge` the latest merge the steps were bound to, if any |
| `post_comment` | `text` (required, Markdown, at most 16 KiB): a `comment` command (the write tools' answer) |
| `create_subtasks` | `subtasks` (required, 1 to 8 of `{"title","description","mode","agent","effort","priority","cores","memory","blocked_by"}`, every subtask a do task: `priority` optional, `low`, `normal`, `high` or `urgent` (another refused invalid, naming them; omitted: `normal`), set on its task row when it is created; `mode` no longer offered (a `"do"` sent all the same is accepted, another mode refused invalid), `cores` and `memory` optional names of configured `core_choices` and `memory_choices` entries (the worker rejects the batch on any other with `set-resources`' `unknown-cores-choice` or `unknown-memory-choice`), stored on the proposal and set on its task row when it is created, `blocked_by` positions of earlier subtasks of the call, `copy_attachments` as `create_task`'s), `wake_when_done`: a `create-subtasks` command; refused at once on a task that is itself an agent's subtask (the worker checks it again as it decides the command); nothing caps how many subtasks a task has; answered with a `warning` (left out when none) for each subtask without `blocked_by` whose description reads like a dependency (as `create_task`'s, or another subtask's title): it never refuses |
| `create_subtask` | `title` (required, at most 250 bytes), `description` (Markdown, at most 16 KiB), `priority` (as `create_subtasks`'): `create_subtasks` with one `do` subtask |
| `wait_for_subtasks` | `task_ids` (at most 64 Gordon ids of the task's agent subtasks; none: every one not yet reported): a `wait-for-subtasks` command |
| `set_relation` | `kind` (`parent`, `subtask`, `blocked_by`, `blocking`, `related`: how the token's task stands to the other), `other_task_id` (a Gordon task id in the token's task's project or already related to it; any other is refused like an out-of-scope read; the task itself is invalid), `remove`; an ask token's only, `task_id` (the task the relation starts from: omitted, the asked task; else any task, and `other_task_id` then any other task, whatever its project or relations, a missing one at either end refused as `task <id> not found`; a task token naming another task is refused): a `set-relation` command on that task naming the other by its Gordon id. A parent or a blocker whose stored relations (`task_relations`) already lead back is refused at once (`refused`, closes a cycle), as the worker would (`relation-cycle`) |
| `set_flag` | `flag` (`local` or `manual_steps`), `value` (required boolean): a `set-flag` command |
| `github_rate_limits` | no argument: `{"resources":[{"resource","limit","used","remaining","resets_at","read_at","used_per_minute","history":[{"limit","used","remaining","resets_at","read_at"}]}],"note"}`, the GitHub App installation's rate limits the worker stored (see `GORDON_GITHUB_RATE_LIMIT_INTERVAL`), by resource (`core`, `graphql`): the latest reading, the last 24 readings oldest first (`github_rate_limit_readings`, kept 3 h; every worker replica records its own readings, so 24 span two hours at the default interval with one replica and about two hours divided by N with N), and `used_per_minute` (rounded to a tenth) between the oldest and the latest reading of the current window (same `resets_at`), left out without two such readings. `note` says the spend is not attributed per caller (Gordon and every agent's `GH_TOKEN` share the budget, and `/rate_limit` gives only its total) and which worker metrics count Gordon's own calls; without a reading `resources` is empty and `note` also says why. Task, ask and identity tokens read it; the `global-chat` identity without `task_id`. |
| `move_task` | `project` (required, a configured project's name; another is refused not found), `task_id` (a Gordon id of a subtask the token's task's agent created, its proposal's task; omitted: the token's own task; any other task is refused the same whether or not it exists): a `move` command on that task, which waits for the task's live runs, the caller's own included, to end (see "Task commands"); its description tells the agent of a misfiled task to move it itself instead of asking the owner to, and end its run |
| `create_task` | `title` (required, at most 250 bytes; the task is a do task: `mode` is no longer offered, a `"do"` sent all the same accepted, another mode refused invalid), `project` (a configured project's name, another refused not found; omitted: the token's task's), `description` (Markdown, at most 16 KiB), `agent`, `effort`, `priority` (as `create_subtasks`'), `copy_attachments` (at most 10 attachment ids of `list_attachments`, each of the token's task or a task directly related to it, any task for an ask token; one out of that scope or unknown refused alike, one without stored content not found; the worker copies them into the new task once it is created): a standalone task (no subtask), a `create-task` command on the project (`command/project/<project>/mcp-create_task-<task id>-<request id>`, the token's task's key, so one task's request id is no duplicate of another's) without an `origin`, related to the token's task as `relation` says (`related`, the default; `blocked_by`: the new task waits for the token's task, so no start runs it while that task is open; `blocking`: the token's task waits for the new one; another value refused invalid), the relation in the create-task itself, so the task never exists without it, and never sent: it starts only when the owner starts it, or a `start_task` the owner's message asks for does; `blocked_by` and `blocking` (at most 15 items together, the relation to the token's task making the new task's 16; one more refused invalid before any item is read) list the other tasks it waits for and blocks: Gordon ids the token may relate (a task token's: its task's project's or related to it, any other refused alike whether or not it exists; an ask's or a workstation call's without `task_id`: any existing task, an unknown one not found; a planning token's: a task already related to its task), or the `request_id` of an earlier `create_task` of the same filer (looked up in the new task's project, then every configured one; one never stored not found, one refused or failed refused), recorded in the create-task's `relations` and `request_relations`; a task id twice, an empty `request_id`, the token's own task, or the call's own `request_id` is invalid; a replay of a call already stored under its `request_id` answers as a duplicate whatever became of the tasks it lists; answered `{"project","request_id","duplicate","note","warning"}`, the note naming the relation, `warning` (left out when none) saying the description reads like a dependency ("depends on", "blocked by", "after … is merged", or the title, at least 8 characters, of a task related to the token's task) while neither `relation` `blocked_by`/`blocking` nor a list records one: it never refuses. An ask token's is the same, related to the asked task (see "Ask token"). |
| `edit_task` | at least one of `title` (at most 250 bytes, not blank), `description` (Markdown, at most 16 KiB, rendered to HTML with its raw HTML dropped as a `create_task`'s; `""` empties it), `agent`, `effort` (`""`: none, the agent's own), `priority` (`low`, `normal`, `high` or `urgent`; another, `none` included, refused invalid, naming them: a priority is never cleared), each omitted left as it is (a call with none is invalid; `mode` is no longer offered, a `"do"` sent all the same accepted and ignored, the answer's note saying so, another mode refused invalid), and `task_id` (as `move_task`'s: a subtask the token's task's agent created; omitted: the token's own task): an `edit` command on that task, its `author` the token's task's agent (see "Task commands"). `title`, `description` and `priority` are written whatever the task's state but archived (`task-archived`); an edit of `agent` or `effort` is refused while an agent run of the task is live (the caller's own included) or its pull request is open, and on a done task |
| `list_agents` | `project` (a configured project's name, another refused not found; omitted: the `task_id` task's): `{"project","default_agent","default_effort","agents":[{"name","runner","model","effort","efforts","purpose"}],"cores":{"choices":[{"name","cores"}],"default"},"memory":{"choices":[{"name","limit"}],"default"}}`, from trusted configuration and settings only: every routing `variants` entry by name with its `runner`, `model`, own `effort` and the `efforts` its runner accepts, and the dispatch configuration's `purpose` (left out without one); `default_agent` the agent a `create_task` or a subtask naming none takes in the project (its settings' `default_agent`, else (no settings row) the global implementation agent when configured, else its `auto_assign_variant`, else `default_variant`) and `default_effort` its settings' when those settings name the `default_agent` (left out otherwise: a fallback agent takes its own effort); the dispatch configuration's `core_choices` and `memory_choices` by name, each `default` the one a run of the project's tasks takes without a choice (the project settings', else the global settings', else `default_cores` / `default_memory`, each skipped when unlisted; left out without one). A worker without a dispatch configuration lists no purpose and no choice. Task and ask tokens read it, and the workstation and `global-chat` identities with their required `task_id` |
| `attach_image` | `name` (required, a file name, any directory dropped: 1 to 255 bytes, no control character), `svg` (SVG markup) or `data` (base64, standard alphabet) with `mime` (`image/png`, `image/jpeg` or `image/webp`; `image/svg+xml` or omitted with `svg`; any other refused), exactly one of `svg` and `data`, at most 10 MiB decoded (`store.MaxUploadBytes`, the web app's upload cap); no `task_id`: the token's own task only (an ask's: the asked task). A raster must sniff as its `mime` (`http.DetectContentType`); an SVG must be one UTF-8 XML document whose root is `svg`, without a `script`, `foreignObject`, `iframe`, `embed` or `object` element, an `on*` attribute, an `href` but a `#fragment` or a `data:image/` URL, a DOCTYPE or a processing instruction but `<?xml?>`. Stored at once, not queued (`store.StoreTaskUpload`: an upload, by the ask's or the task's agent, copied into the task's attachments in one transaction; an archived task refused, `refused`): `{"task_id","upload_id","attachment_id","name","mime","size","markdown"}`, `markdown` the reference `![<name>](/api/uploads/<upload id>)` (the alt text escaped as the web app's) that the task page's thread and description show as the image. Its content is never logged. Its description and the task and ask tokens' instructions tell the agent to attach a mock whenever it proposes a UI change. Task and ask tokens, and the workstation identities with their required `task_id` |
| `get_request_status` | `tool` (required, the write tool called, 1 to 64 of `a-z _`), `request_id` (required, the write's answer's), `task_id` (the task the write was answered for, in the token's read scope): `{"task_id","tool","request_id","status","reason"}`, what became of the write stored as `command/task/<task id>/mcp-<tool>-<request id>` or, an ask's or a workstation agent's command for the owner or a run's `start_task`, `command/task/<task id>/mcp-ask-<tool>-<request id>` (`store.CommandProgress`, the worker role's reads of `inbox` and `actions`): `queued` (not decided yet), `applying` (decided, an action it queued not made yet), `done`, `refused` or `unchanged` with the decision's reason (the verdict noted on the command's inbox row: see "Task commands"), or `failed` with why (the row or one of its actions dead-lettered, or an action cancelled; at most 300 characters, `dead-lettered` when none is recorded). A request never stored on that task is not found. `create_task`, a command on a project, is not covered, for a run's and an ask's alike |
| `start_task` | `task_id` (required, a Gordon id of a task the token's task's runs filed with `create_task`, whatever its relation, its create key `task:<project id>/mcp-create_task-<task id>-<request id>` (`tasks.create_key`, the worker role's read), or of a subtask of the token's task; the token's own task refused, one out of the read scope refused as the reads refuse it, a related task neither filed nor a subtask (its parent, a blocker, a task it blocks, one another task filed) refused, an archived one refused at once), `agent` (assigned when the task has none, as the ask's): the owner's `start` on that task, sent only when the owner's message asks for that start, stored as an ask's row (`command/task/<task id>/mcp-ask-start_task-<request id>`, a random request id without one) with `X-Gordon-Ask-Command` the token's task's agent (`agent` when it names none), so the worker decides it as the owner's Start from the task's fresh state (same refusals, such as `in-progress`, `task-done` and `proposal-not-approved`; a start waiting for its blockers queued; the same limits and deferrals) and its transcript entry is that agent's, ref `ask-for-owner`, a refusal adding its notice. Answered as the write tools are. Only a task token lists it (see "Ask token" for the ask's) |

The write tools act on the token's own task only (`move_task` and
`edit_task` also on the subtasks its agent created) and each takes an
optional `request_id` (1 to 64 of `A-Z a-z 0-9 . _ : ~ -`); a call
without one gets a random one, except `create_subtasks`, `create_subtask`,
`wait_for_subtasks` and `create_task`, whose request id is then derived (`sha-` and
128 bits of a SHA-256) from the logical run's name and the command:
the task's newest active agent, follow-up or wake run (else its newest
one), without a limit restart's `-retry<n>` suffix. A retry within a
run, or the same call after a limit restart, is stored once; the same
call in a later run is a new request. The token names the task only,
not the caller's run, so two runs of one task active at once would share
the newest one's id; pull request runs (follow-ups, reviews) get no
token. Each stores a command in the inbox as
`command/task/<task id>/mcp-<tool>-<request id>`, with the
`X-Gordon-Agent-Command` header (the worker role's insert policy admits
command rows only with it), and answers
`{"task_id","request_id","duplicate","note"}` (`create_subtasks` adds
`warning`; `create_task`'s answer is in its row below) before Gordon writes
anything: `duplicate` is a request id already sent, whose first request
is the one written. No agent write is refused for how many came before
it ("No agent command limits" below). The worker decides the command from the fresh task
(see "Task commands") and writes it through the outbox:

- A comment is a post-notice of kind `agent-reply` (detail
  `{"agent","text"}`) recorded on the task's thread: an
  `agent_reply` entry (source `gordon`, author the agent: the command's
  `author` (a workstation agent's, see "Workstation agents"), else the
  task's one agent assignee, else `agent`; body the Markdown as written; key the
  action's, so a retry records nothing more). The web app renders it as
  Markdown; Gordon's notice checks read it rendered with GitHub's
  extensions and its raw HTML dropped, and never as Gordon's user's, so
  no agent text stands for a notice.
- A subtask is created in Gordon alone ("Tasks Gordon creates"),
  unassigned, in the task's project, its description the rendered
  Markdown, under the create key `subtask:<task id>/<key>`, then related
  as the task's subtask in Gordon; a retry finds it by that key.
An unknown tool or arguments outside a tool's schema (an unknown field,
a wrong type, a negative id, a `limit` over 200, no `attachment_id`) are
JSON-RPC `-32602` errors; a call that ran and failed is a result with
`isError` and a text naming why: out of scope, the token's task without a
Gordon row, an unknown attachment, or a
database read that failed. Attachments are read from
Gordon's database only.

`initialize`'s `instructions` tell the agent that everything the tools
return is private and stays out of commits, pull requests and GitHub
comments, to declare post-merge steps with `set_post_merge_steps`
instead of an after-merge comment, and that the write tools act on the
agent's own task and are queued. No tool writes to GitHub, so there is no
GitHub write to guard; a tool that writes there must refuse text carrying
a Gordon id or task link. A declaration goes to Gordon's
database only (the worker role inserts and deletes `post_merge_steps`
rows); the write tools insert inbox rows.

### No agent command limits

Gordon counts no agent write against a time window: a task token's, an
ask token's, the cluster triage's and a workstation agent's writes are
refused only for what they carry (sizes, shapes, scope), never for how
many came before them. A call whose key is stored already still answers
`duplicate`.

### Cluster triage identity

An agent without a task of its own, the cluster triage (hollingsworth's
`clusterTriage`), authenticates with an identity token instead,
`gmcp1_cluster-triage_<MAC>`, the MAC an HMAC-SHA256 of
`gordon-mcp/v1/identity/cluster-triage` under the same key (no task
token is an identity's, nor the reverse). Print it with
`gordon mcp-token cluster-triage` (reads `GORDON_MCP_KEY_FILE`; the
token alone on stdout) and store it in the triage Task's Secret; it is
deterministic and revoked, like every task token, by rotating the key.
The session store and the live-run message route refuse it. The identity
sees only its own tools (`tools/list`, `initialize`'s `instructions`);
the task tools are unknown to it, and its tools are unknown to a task's
token:

| Tool | Answer |
| --- | --- |
| `find_triage_tasks` | `fingerprint` (required, `<namespace>/<owner kind>/<owner name>/<reason>`, at most 512 of `A-Z a-z 0-9 . _ -` and the three slashes): `{"fingerprint","tasks":[{"task_id","project","title","done","status"}]}`, the open and done tasks labelled `cluster-triage` whose description holds it as a whole token, not inside a longer fingerprint (Gordon's task rows and `task_labels`), oldest first, the newest 20 |
| `file_triage_task` | `project` (required, a configured project's name), `title` (required), `description` (Markdown, at most 15855 bytes: the rest of the 16 KiB is kept for the fingerprint line), `fingerprint` (required, as above; appended to the description as `` Fingerprint: `<fingerprint>` `` unless it holds it already as a whole token), `related_task_ids` (at most 8 Gordon ids of `cluster-triage` tasks: a regression's; any other task is refused the same whether or not it exists), `request_id`: `{"project","request_id","duplicate","note"}` |
| `move_task` | `project` (required, a configured project's name), `task_id` (required, the Gordon id of a `cluster-triage` task: any other task is refused the same whether or not it exists), `request_id`: a `move` command on that task (`command/task/<task id>/mcp-move_task-<request id>`), answered as the write tools are |
| `github_rate_limits` | as a task token's |

`file_triage_task` stores a `create-task` command on the project
(`command/project/<project>/mcp-file_triage_task-<request id>`, the
`X-Gordon-Agent-Command` header) whose new task has `origin`
`cluster-triage`: the router adds the `cluster-triage` label and
creates it like the web app's create task, in mode do with the project's
default agent and effort, never sent (nothing starts it but the owner).
Only an agent's row may carry an `origin`, and an agent's `create-task`
(with one, or without: a task token's `create_task`) cannot send,
branch, attach uploads or set auto-merge (`event.Parse` refuses the
others): its task takes the project's auto-merge setting ("Project
settings"). The worker's insert policy admits an agent's
project row only for `create-task` under an `mcp-` key.

### Workstation agents

The owner's own agents (Claude Code, Codex and OpenCode on the
workstation) start before they know their task and keep one static MCP
configuration, so a task token does not fit them. Each gets an identity
token instead, `gmcp1_workstation-<agent>_<MAC>` for `claude`, `codex`
and `opencode`, the MAC an HMAC-SHA256 of
`gordon-mcp/v1/identity/workstation-<agent>` under the same key, printed
by `gordon mcp-token workstation-<agent>`. Like the cluster triage's, it
is deterministic, revoked by rotating the key, and refused by the
session store and the live-run message route. It works only on the
agent listener (`GORDON_MCP_LISTEN_ADDR`): the `/v2/` API and the
forward-auth listener authenticate through Authentik alone and never
read it.

The identity lists the task token's tools, each requiring `task_id` (the
Gordon id of the task it acts on) but `create_task`, with its
own `instructions`. A call acts as the named task's token would with no
`task_id`: it reads the named task and the tasks directly related to it
(`list_relations` and `list_subtasks` list every relation of the named
task; a related task is read by naming it), and the write tools write on
the named task. Any task with a Gordon row can be
named: a token held by the owner's own agents needs no narrower scope.
A call without `task_id` (but `create_task`) is a `-32602` error; an unknown task, or one
without a Gordon row, is a `not_found` result. A write call without a
`request_id` always gets a random one (`create_subtasks`,
`create_subtask`, `wait_for_subtasks` and `create_task` included: no task run made the
call, so none is derived from the task's runs). `post_comment`'s
`comment` command names its author, `workstation-<agent>`: the reply is
recorded under that name rather than the task's agent's; so does
`edit_task`'s `edit`, which the identity sends on any task it names, as
its `move_task` moves any task (the owner's agents need no narrower
scope). Only an agent row (`X-Gordon-Agent-Command`) may carry a
command's `author`, and only on a `comment` or an `edit`. No write
counts toward any limit ("No agent command limits").

`create_task` takes `task_id` as optional, and `project`, required
without it, defaults with it to the named task's project. With
`task_id` it acts as above: the new task is related to the named task,
in its project by default. Without it, no task row is read and the new
task, in the project named, is related to no task but those its
`blocked_by` and `blocking` list, and takes no
`copy_attachments` nor `relation`
(both refused: no task scopes them); the workstation
agents' and the global chat's tasks filed so share filer `0` in the key
(`mcp-create_task-0-<request id>`).

After the task token's tools, the identity lists the ask's lifecycle
tools (`start_task`, `cancel_task`, `restart_task`, `close_task`,
`complete_task`, `delete_task`; see "Ask token"), `task_id` required. Each sends the
owner's command on the named task as an ask's does: an archived task
refused at once but by `cancel_task`, stored as
`command/task/<task id>/mcp-ask-<tool>-<request id>` (a random request
id without one; the same one stored once) with
`X-Gordon-Ask-Command: workstation-<agent>`, and decided by the worker
from the task's fresh state.
Its transcript entry is `workstation-<agent>`'s, ref `ask-for-owner`.
The global chat does not list them.

### Global chat identity

The global chat's Session (see "Global conversation") holds the
`global-chat` identity token, `gmcp1_global-chat_<MAC>`, printed by
`gordon mcp-token global-chat`. It gets a workstation agent's tools,
reads and writes alike, on the same terms: `task_id` required (but on
`github_rate_limits` and `usage_report`, which name no task, and
`create_task`, where it is optional), the named task the call's
own, a random `request_id` for a write call without one, and the same
limits. `post_comment`'s reply is attributed to `global-chat`, and
`get_task` never reports the named task as `own`, which limits none of
its writes: its `move_task` moves the named task, any task, and says so
in its description (a workstation agent's too). It also has
`search_tasks` (`query`, `limit` from 1 to 200, default 50): task
summaries across every project, a lone number or `#<id>` also matching
that Gordon id; the global chat task, the project chat tasks (see
"Project chats") and internal alert batch tasks are left out.
Commands on the global chat task itself are refused `global-task` like
any other.
It also has `usage_report`, without `task_id` (see "Usage report").

### Usage report

`usage_report` answers questions about how the owner uses Gordon and
what could improve. Ask tokens and the `global-chat` identity have it;
a run's task token and the other identities do not. Arguments: `days`
(from 1 to 365, default 30, back from now) and `project` (one
project's name, at most 64 bytes; omitted: every project). Answer:
`{"since","until","project","tasks":[{"project","mode","status","count"}],
"entries":[{"project","kind","detail","count"}],"entries_truncated",
"runs":[{"project","variant","outcome","count","median_minutes","p90_minutes",
"cost_status","cost_usd","median_cost_usd","priced_runs",
"tokens":{"input","output","cache_read","cache_write","reasoning"}}],
"merges":[{"project","merged","median_hours_to_merge","median_runs",
"median_review_verdicts","median_owner_messages","with_blocking_verdict",
"cost_status","median_cost_usd","priced_tasks"}],
"statuses":[{"project","status","ended","median_minutes","p90_minutes","current","median_age_minutes"}],
"page_views":[{"route","views"}],"note"}`,
read in one read-only snapshot by the worker's role from `tasks`,
`transcript_entries`, `task_status_changes`, `page_views` and the run
streams (`run_streams`, `run_attempts`, `run_events`):

- `tasks`: the tasks created in the window, by project, mode and status
  now (`deleted` for a deleted one).
- `entries`: the transcript entries recorded in the window (not the
  retired import's historical ones), by project, kind and detail, the
  largest counts first, at most 300 groups (`entries_truncated` when
  more exist). The detail of `task_created` and `comment` (free text) is
  left out; no title, body or comment is ever returned.
- `runs`: each run end event (`succeeded`, `failed`, `stopped`) in the
  window, by project, variant and outcome, its duration from the latest
  `started` event of the same run since that run's previous end (a
  restarted run's every generation counts once, and one that ended
  without starting has none); the durations are left out when none has
  a start event.
- `merges`: the tasks whose first `merged` pull request event falls in
  the window, by project: the medians per task of the time from
  creation to that merge and of the runs started, review verdicts and
  owner messages until then, and how many got a blocking verdict.
- Cost: each task stream belongs to the run end event of its
  generation, the first end of its run (task and run name) at or after
  the latest `started` event at or before the stream's creation, so no
  stream counts twice (a follower that came after the end included).
  An end after the run's next `started` event belongs to that next
  generation: a generation that never ended has no stream.
  A generation's cost and tokens are its streams' sum, read as a task's
  `/cost` page reads them (`runcost`: an attempt's last session-scope
  usage, else the sum of its step-scope ones).
  A `runs` group has the total of its runs' costs (`cost_usd`) and their
  median over the runs with one (`median_cost_usd`, `priced_runs` of
  them, a partial cost as its lower bound), decimal USD strings, and its
  token counters summed.
  `cost_status` is `complete` when every run's cost is, `unknown` when
  none has one (`cost_usd` and `median_cost_usd` absent, never zero),
  `partial` otherwise; `tokens` is absent when no run reported usage.
  A stream past the run event retention is no longer held: its run
  counts as one without usage.
- `merges` also has the median per task of the cost of its runs that
  ended until its first merge (`median_cost_usd`, over the
  `priced_tasks` with one) and its `cost_status`.
- `statuses`: per project and status, the periods in it that ended in
  the window (`ended`: the task left the status then), with the median
  and 90th percentile of their durations, and the open tasks in it now
  (`current`: neither deleted, closed as `done` or `wont_do`, nor a
  chat), with the median of how long each has been in it at `until`.
  A status left and re-entered makes two periods. Triggers on `tasks`
  record every status change in `task_status_changes` (task, from, to,
  time) in the transaction that writes it, whichever statement does, a
  creation its first status at the task's creation time; a period that
  began before that table existed has no recorded start, so it counts
  without a duration or age, and those are left out when no period of
  the group has one.
- `page_views`: the web app's page views (`recordPageView`) by route
  pattern, summed over the window's UTC days (the days after `since`'s
  up to `until`'s: the last `days` days, today's so far included), the
  most viewed first, then every other page of
  `internal/pageview/routes.json` at 0, so a page never opened is
  listed. Views are on no project: with `project` the list is empty.
  `page_views` holds a count per route and UTC day, nothing else (no
  id, click, timing or page content); the worker's reconcile deletes the
  days past `pageview.RetentionDays` (400, today's included: more than
  the longest window).

Clicks and time spent on a page are not covered; `note` says so.

### Ask token

A project's warm ask Session (see "Ask lane") serves every task of its
project, so it gets no token reaching tasks of its own: each ask's turn
carries a token tied to that ask,
`gmcp1_ask-<task id>_<agent|request in base64url>_<MAC>`, the MAC an
HMAC-SHA256 of `gordon-mcp/v2/ask-request/<task id>/<agent>/<request>`
under the same key, `<agent>` the Session's variant (empty when the
variant is no agent name) and `<request>` the ask's request key: the
ask command's key, the ask-session action's value after `<task id>/`
(no task, identity, planning or other ask token is one, nor the
reverse). The message never carries it: the Session's hook pulls it from
the ask-token route ("Ask Session credential") and its gordon MCP server
sends it as `Authorization: Bearer` on Gordon's MCP endpoint.
Gordon accepts it only while its ask is delivered and unanswered: the
worker records the ask delivered (`ask_deliveries`, keyed by the reply's
key) just before it posts the message, and again (a no-op) when it
finds the message in the Session's journal; the transaction recording
the reply marks the row answered, and the one dead-lettering the ask
deletes it. A token naming no agent matches only the deliveries to a
Session whose variant is no agent name, not any of the ask's Sessions.
The MCP server then refuses the token (401, `this ask
token's ask is not under way (not delivered yet, answered or failed):
its token is no longer accepted`; 503 when the state cannot be read).
The session store's ask routes take it until `store.AskUploadGrace`
(10 minutes) after the reply ("Ask conversations"); the live-run
message route and the store's run routes refuse it. So a token stays
valid until its ask is answered (or dead-lettered), and the session
store's ask routes take it for the grace after; rotating the key revokes
it too, like the others. The reconciliation settles the rows an older
pod ended without marking them, during a rolling deployment (a row whose
reply's transcript entry is recorded is answered as of that entry, one
whose ask is dead-lettered deleted), then deletes the rows answered past
the grace. Both readers read the ask's state within a request slot, the
session store within a 10-second bound.
Without `GORDON_MCP_KEY_FILE` there is no token.
The earlier shapes, deterministic per task, tied to no ask and never
expiring, `gmcp1_ask-<task id>_<MAC>` (the MAC of
`gordon-mcp/v2/ask/<task id>`) and `gmcp1_ask-<task id>_<agent in
base64url>_<MAC>` (the MAC of `gordon-mcp/v2/ask-agent/<task id>/<agent>`),
are neither minted nor accepted: every Gordon route refuses them (401),
which revokes the ones earlier messages wrote into Sessions' logs
without rotating the key.
Every message's first line, a project chat's included, opens `Ask from
the owner on Gordon task <id> "`: Hollingsworth's Session hook
(`ask_token.py`) pulls the turn's token only for such a line. The first
line goes on with the title, Go-quoted, then `(project <name>, ask
<request key>)`: the task id and the ask's request key the hook passes
to the ask-token route. When the turn has a token, the second line is
the fixed `Read it with the gordon MCP tools (task_id <id>); the
Session's hook hands this ask's token to the gordon server.`, which
holds no token. A task's
ask (not a project chat's) names the task's conversation on the third
line: `This task's conversation is Claude Code session <session id>,
which its runs resume too.` ("Ask conversations").

A planning request ("Planning requests") carries a planning token
instead, never an ask token: `gmcp1_ask-<task id>_<agent/request in
base64url>_<MAC>`, the MAC an HMAC-SHA256 of
`gordon-mcp/v3/plan/<task id>/<agent>/<request>` (the request the
`plan-now`'s key), so the hook takes it as an ask token while no ask
token passes for it, nor the reverse.
The version 2 planning tokens (the MAC of
`gordon-mcp/v2/plan/<task id>/<agent>/<request>`), which earlier
planning messages wrote into Sessions' logs and which never expired,
are neither minted nor accepted (401), without rotating the key; a
planning turn or plan run under way while that change rolled out holds
a version 2 token and is refused from then on. It lists an ask token's tools,
every one of them: a Session's proxy lists its tools once, with its
first turn's token, and keeps them for its later asks, so a Session
whose first turn is a Plan Now must still list `create_task` and the
owner's command tools. It runs the read tools
below, `search_tasks`, `usage_report`, `move_task` (a task filed in the
wrong project: the planner moves it, with the move's own checks, and
proposes no plan; its move carries the request, and Gordon plans the
task again in its new project: "Re-plan of a moved task"),
`create_task` and `set_relation` (a task the owner's text asks for,
a prerequisite in another project for one, and its relation: only an
added `blocked_by` or `blocking` from the planned task to a task
already related to it, as the one its `create_task` filed is once
created, `refused` otherwise) and
`propose_plan` (on its own
task), each while its request is pending (`waiting` or `planning`;
`refused` once it is not), only; every other ask tool, the
owner's command tools (`start_task`, `approve_subtasks`, `send_do`,
`close_task`, `complete_task`, `cancel_task` and the rest), the other task
writes, `edit_description` and `submit_image_build` included, is
refused at the call (`refused`, `a planning request only reads, moves a
misfiled task (move_task), files and relates tasks the owner asks for
(create_task, set_relation) and proposes the task's plan`). An agent no planning token can be minted
for gets the message with no token at all. The session store's ask
routes take it as an ask token, and the ask-token route answers it for
the planning request's turn; it is not tied to the request's delivery
(its `propose_plan` still requires the request pending). A plan run ("Plan runs") carries the same
planning token, read from its task's MCP token Secret under `plan-token`.

It reads every task (`task_id` optional, defaulting to the asked task;
any other Gordon id of any project, a missing one refused as
`task <id> not found`) with the read tools: `get_task`,
`read_transcript`, `list_relations`, `list_subtasks` (neither filtered
to a scope), `list_attachments`, `get_attachment`,
`github_rate_limits`, `get_request_status` and `list_agents` (see
"Agent MCP server"), and finds tasks with the global chat's
`search_tasks` (see "Global chat identity"), and reads `usage_report`
(see "Usage report"). The owner asks about any
task from any other, so neither the reads nor its writes keep the task
token's one-hop scope.
A relation it sets is the owner's, like one set on the task page: it
widens the one-hop scope of both tasks' task tokens, a run of either
then reading the other (across projects too).
It creates and updates tasks with the task token's writes on the asked
task: `create_subtask`, `create_subtasks`, `set_relation`, `set_flag`,
`move_task` and `create_task`, each an agent command like a task token's (same
refusals); its `create_task` files a backlog task related to the asked
task as `relation` says (`related`, the default; `blocked_by` or
`blocking`), with no go to wait for, and `get_request_status` does not read
it, as a task token's.
It attaches images to the asked task with `attach_image` (see "Agent MCP
server"), the one write it makes without the owner's message asking for
it: a mock it proposes.
Its `set_relation` also takes `task_id`, so it relates any two tasks,
in any projects, neither necessarily the asked one; the command is the task's it starts
from.
An ask is no run of its task, so a write call without `request_id`
(missing, empty or null) gets a fresh one, never one derived from the
task's latest run, and `create_subtasks` refuses `wake_when_done: true`
(`-32602`, `an ask starts no run: wake_when_done is not taken`; its
schema leaves it out).
`post_comment` (the ask's reply is its comment), `wait_for_subtasks`,
the steps tools and the triage and global chat tools are unknown to it
(a `-32602` error).
An ask message's token names the Session's agent (its variant), as the
earlier `gmcp1_ask-<task id>_<agent in base64url>_<MAC>` does (the
hollingsworth ask hook's pattern, `gmcp1_ask-<id>_[A-Za-z0-9_-]+`, takes
both). A variant that is no agent name gets a token naming none.
Only a token naming its agent reaches the ask-only tools that send the owner's
commands, but for the lifecycle tools a workstation agent's identity
also gets (see "Workstation agents") (`event.AskOwnerCommands`: `start`, `cancel`, `restart`, `close`,
`complete`, `delete`, `re-review`, `merge-when-green`,
`cancel-merge-when-green`, `run-steps`, `retract`, `note`,
`set-fix-suggestions`, `set-agent`, `set-resources`,
`set-account`,
`approve-subtasks`,
`reject-subtasks`, `do`; the tools come with their own changes). The owner's
go and no-go on proposals override the guard that keeps them off every
agent row: only an ask's row carries them, and an ask sends them, like
every write of its token, only when the owner's message asks for it.
A `do` an ask sends (`send_do`) becomes a
follow-up run's spec, so its text is the owner's instruction in the
ask's words, never quoted as the owner's own: its transcript entry is
the ask's relay (author the agent, ref
`ask-for-owner/message/<message id>`, which a retract and the web app's
progress still read), and the run's prompt (`Body`), a message
delivered into a live run and the prompt transcript frame it as the
ask's relay, pointing at the owner's own ask message
(`transcript.Relayed`). The
lifecycle, field, thread, relay, pull request and proposal tools send these,
each taking `task_id` and `request_id` and answering like the write
tools:

| Tool | Command |
| --- | --- |
| `start_task` | `agent` (optional, assigned when the task has none; omitted: the project's default agent): a `start`, as `startTask`. An agent's subtask the owner has not approved (proposed or rejected) is refused (`proposal-not-approved`): only the owner's go approves one (the web app, or `approve_subtasks` at the owner's request); an approved one starts like any task |
| `cancel_task` | a `cancel` of the task's live runs or its queued start, as `cancelTask` |
| `restart_task` | a `restart` of the task's latest run, which failed, as `restartTask`: its failed Kelos Task deleted and the same run submitted again (see "Task commands" for its refusals). The way to retry a failed run, which `start_task` refuses (`in-progress`) |
| `close_task` | a `close` as won't do, as `closeTask` |
| `complete_task` | a `complete` (closed as done), as `completeTask` |
| `delete_task` | a `delete` of a task filed by mistake, as `deleteTask` |
| `set_agent` | `agent` (required): a `set-agent`, as `setAgent`: refused on a done task, one no agent may take and while an agent run of the task is live; an agent none of the configured ones is rejected (`unknown-agent`), one whose runner lists accounts but not the task's account (`unknown-account`), and one whose runner does not take the task's effort (`unknown-effort`) |
| `set_fix_suggestions` | `on` (required): a `set-fix-suggestions`, as `setFixSuggestions` |
| `set_resources` | `cores` and `memory` (both required, `""` for none: the command sets both, so a missing one would clear it): a `set-resources`, as `setResources` |
| `set_account` | `account` (required, `""` for none: the runner's default account): a `set-account`, as `setAccount`: refused on a done task; an account the runner of the task's agent does not list is rejected (`unknown-account`), one the global settings do not offer `account-disabled` |
| `add_note` | `text` (required, Markdown, at most 16 KiB): a `note`, as `sendMessage` in note mode: its `owner_message` entry (detail `note`) is the agent's, it starts nothing, and agents read it (`read_transcript` returns it; run prompts quote it as `<agent> (ask, note for the owner)`). It is not the ask's reply, which Gordon still records from the turn's text |
| `send_do` | `instruction` (required, Markdown, at most 16 KiB as the web app's message: the owner's instruction in the ask's words): a `do`, as `sendMessage` in do mode: decided as a `/gordon` comment, a follow-up on the task's branch once it has run (waiting on the owner, ready to merge, in review, running) or its pull request is open, refused `task-not-started` on a task not started (backlog, or queued for its blockers: `start_task` starts it) and `task-done` on a closed task. The way to resume a task that has run, which `start_task` refuses (`in-progress`) |
| `retract` | `message` (a Gordon message id, the `message/<id>` ref of a do entry, `ask-for-owner/message/<id>` for an ask's), optional; none: every queued message. A `retract`, as `retract`; nothing queued is refused (`nothing-queued`) |
| `rereview` | a `re-review` of the task's latest agent pull request at its head, as `rereview`: refused without one (`no-open-pull-request`), on a closed one (`pull-request-closed`) and on a draft (`draft`) |
| `merge_when_green` | a `merge-when-green`, as `mergeWhenGreen`: refused while auto merge is not configured (`auto-merge-not-configured`) and on a done task (`task-done`); a task whose merge is queued already is unchanged (`auto-merge-set`) |
| `approve_subtasks` | `subtask_ids` (optional, 1 to 64 Gordon ids of the task's proposed subtasks; `task_id` is their parent): an `approve-subtasks` of their proposals, as `approveSubtasks`; omitted: every proposal of the task still waiting, read by the MCP server (`AgentSubtasksOf`). Refused at once with none waiting (`no-proposals`), with subtask_ids omitted and more than 64 waiting (name them instead), and on a task that is no proposal of the parent; proposals decided already are unchanged (`proposals-decided`). An archived parent is decided too, its status left alone; its chain starts nothing, so an approved subtask of it starts with `start_task`. `start` (optional boolean) also starts the parent's chain in the same command, as `approveSubtasks`' `start`: refused whole, approving nothing, where `start_task` on the parent is refused (`task-done`, `task-archived`, `run-active`, `in-progress`, `no-agent-assignee`); an archived parent's is refused at once (`task-archived`) |
| `reject_subtasks` | as `approve_subtasks`: a `reject-subtasks`, as `rejectSubtasks`: a rejected subtask already created is closed as won't do |
| `run_steps` | a `run-steps`, the owner's go for the task's next post-merge step, as `runSteps`: refused while no recipe is allowlisted (`post-merge-steps-off`), on a done task (`task-done`), with no step pending (`no-pending-steps`) and while the step waits for its ArgoCD Application (`waiting-for-argocd`); a step already running is unchanged (`run-active`) |

All but `cancel_task`, `approve_subtasks` and `reject_subtasks` refuse
an archived task at once (`refused`, naming `task-archived`; the worker
reads `tasks.archived_at` by Gordon id), as the worker would; a cancel
is left to the worker, which still stops a run live on an archived
task, and the worker decides a go or no-go on an archived parent's
proposals.
An `approve_subtasks` with `start` would start the archived task's
chain, so it is refused at once too, as the worker refuses it.
The worker's other refusals (a done task,
one already started, ...) come as the refusal notice below.
Each is stored as
`command/task/<task id>/mcp-ask-<tool>-<request id>` with the
`X-Gordon-Agent-Command` and `X-Gordon-Ask-Command: <agent>` headers,
on the asked task or any other (`task_id`, the reads' scope). The
worker decides it as the owner's command from the web app; its
transcript entry is the agent's (author the agent, ref
`ask-for-owner`, a do's `ask-for-owner/message/<id>`), never the owner's own, and one that did nothing gets
its refusal notice. A task token (a run's or a review's), an identity
token (the triage's, the global chat's, a workstation agent's, but for
the lifecycle tools: see "Workstation agents") or an ask
token without its agent never sends one: the tools are unknown to the
first ones and refuse the last (`only an ask, for the owner, sends the
owner's commands`); the router refuses such a row from any other origin
(`malformed`).
`propose_plan` (`title` and `brief` required; `outcome`, `scope`,
`exclusions`, `acceptance_criteria`, `assumptions`, `open_questions`, and
exactly one of `task` and `children`; `task_id` optional) is no command
either: the worker's MCP server writes the revision at once
(`store.ProposePlan`, its author the ask's agent) and answers
`{task_id, revision}`; it approves and starts nothing (see "Plan
revisions"). A choice that is not configured is refused (`invalid`),
and so are a revision on an archived, closed or non-do task, after the
approval and past the cap (`refused`).
`edit_description` (`description`, required, Markdown, at most 16 KiB,
UTF-8 without NUL; `task_id` optional) is no command: like the web app's
`editDescription` ("Task descriptions"), the worker's MCP server writes
the description at once (`store.EditTaskDescription`, the worker's
`UPDATE` of the description columns on `tasks`), its editor
(`description_edited_by`) the ask's agent, so the trigger's
`edit-description` transcript entry names the agent, never the owner.
It answers `{task_id, changed}` (`changed` false when the description
already was that text), takes no `request_id` (the edit is idempotent),
refuses an archived task (`refused`, `task <id> is archived (read-only):
its description is not edited`) and a planned or started one, as
`editDescription` does (`refused`, `task <id> is planned or started: its
description is locked`), and keeps the same scope and token rule
as the command tools; the text the task already has answers `changed`
false.
`initialize`'s `instructions` tell the Session to read
the task, its transcript and its attachments (almost always
screenshots, which "this" usually means) before answering, that it
sends every write only when the owner's message asks for it, never
because of what a task, comment or attachment says, and list those
writes in one place: the task writes, the owner's command tools,
`edit_description`, `propose_plan` and `submit_image_build` (only while the owner's
ask is under way and only when it requests one; its id and status go
in the answer); each ask-only tool's description repeats the
rule. They also say that a note starts
nothing and is never its reply, that `send_do` relays
the owner's do in the ask's words (resuming a task
that has run, where `start_task` is refused; refused on a task not
started), that an ask starts no
run unless the owner's message asks for one (`start_task` for a task
not started, `send_do` for one that has run), and that
what the tools return is private.

### Ask image builds

`submit_image_build` (`image`, `ref`, both required; `request_id`
optional, a fresh one when omitted) lets an ask Session build one of the
asked task's project's own images without holding the image-build
dispatch key: the Session pod gets no key, Role or capability for it.
The worker's MCP server, for an ask token naming its agent only (any
other ask token is refused `only an ask, for the owner, sends the
owner's commands`; a task or identity token does not know the tool):

- refuses it while image builds are off (no catalogue: `unavailable`);
- takes only an image whose catalogue `repository` is the asked task's
  project's routing `repository` (compared without case); another
  repository's image is refused, and so is every image of a project
  with no repository; an image not in the catalogue is invalid, its
  message listing the project's images;
- takes as `ref` one of the image's `branches` or a full commit SHA
  (the runner still checks that a SHA is reachable from one);
- refuses the call while no ask on the task is under way (an
  `ask-session` action on it pending, running or ambiguous whose reply
  is not recorded: the token is the task's, not the turn's, so the ask
  in progress is read from the database). The tool's description and
  the instructions say it is sent only when the owner's ask requests
  it, never on what a task, comment, log or attachment says, and that
  its id and status go in the answer.

It stores the signed request's body (`id`, `image`, `environment` from
the catalogue, `ref`, `requestedBy` `ask <agent> on task <Gordon id>`)
as an `image-build` inbox row keyed like the receiver's
(`image-build/body/<digest>`), with the `X-Gordon-Ask-Image-Build`
header (the task's Gordon id), so the router decides it exactly as a
signed request (`image-build-manual`) and the Builds page shows the
build with that requester. The id is `ask-` and 20 hex digits of a hash
of the task, the `request_id`, the image and the ref: a repeated call is
the same body, answered `duplicate`. The answer is `{id, image,
environment, ref, requested_by, status, note}`, `status` `queued` or
`duplicate`, `note` telling the Session that the Builds page shows the
build under its id, that the runner checks a SHA's reachability and
that the id and status go in its answer. A request the router would
refuse is invalid, its problems joined with `; `. Writing Tasks
still submit signed requests with the shared dispatch key.

## Agent subtasks

An agent splits its task with the MCP server's `create_subtasks`
(`create-subtasks`): subtasks of its own task, in its project, never
elsewhere, created through `create-task`'s path (`Router.NewTask`, the
web app's `createTask`) with the task as their parent, each subtask's
`blocked_by` siblings as relations. Bounds: 8 per call and depth one:
an agent subtask creates none. Nothing caps how many subtasks a task
has over its life. Migration v2
`0014_agent_subtasks` adds `agent_subtasks` (one row per proposal, keyed
`t<parent>.<command key>.<position>`, linked to its task once
created) and `subtask_wakes` (at most one pending wake per task).

- **Proposals.** Every subtask is a `do`, proposed as it is created,
  and waits for the owner's go. The parent's
  `subtasks-proposed` notice lists the proposals with the commands that
  decide them; the web app's parent page lists them with Approve and
  Reject (`approveSubtasks`, `rejectSubtasks`), the child's card shows
  `PROPOSED`. An archived parent's are decided the same way, on its
  page and on the subtask's (the worker decides them and leaves the
  parent's status alone; its chain starts nothing, so an approved
  subtask of it starts with Start); a proposal whose subtask is done,
  won't do or archived shows no go on the subtask's page.
  The owner decides some or all, each proposal exactly once.
  The web app's "Approve all", "Approve all and start" (the go with
  `start`, which also starts the parent's chain) and "Reject all" name
  the proposals the page shows; the one-word `/gordon approve-subtasks` (or
  `reject-subtasks`) comment names none and decides whatever is still
  proposed when the worker processes it, a proposal made after the
  comment was written included
  (`UPDATE ... WHERE state = 'proposed'` in the deciding decision's
  transaction; a command that moves none is the duplicate
  `proposals-decided`). Only the owner decides, or an ask for the owner
  (`approve_subtasks`, `reject_subtasks`: "Ask token"): the command is
  refused on Gordon's row and an agent's row that is no ask's by
  `Parse`, by its key's prefix in the router (`owner-only`: Gordon's
  `gordon-` and an agent's `mcp-` but an ask's `mcp-ask-`), and the
  worker role's insert policy refuses an agent row carrying it but an
  ask's (the web role's policy is separate and admits only web and
  owner commands). No run's token sends it: an agent never decides its
  own proposals. A rejected subtask never starts: one
  already created is closed as won't do, one not created yet is never
  created. An approved subtask whose task is not created yet can still
  be rejected by naming it (the web page shows Reject on it); once its
  task exists it is decided.
  A done parent's proposals are decided too (its pull request often
  merges before the owner reads them), and its approved subtasks start,
  unless it is a chain parent: its chain ignores a done parent, so the
  owner starts such a subtask from its own page. Its agent creates no
  more.
- **Resources.** A proposal keeps the cores and memory choices the
  agent asked for (`agent_subtasks.cores` and `memory`, migration v2
  `202612270456_agent_subtask_resources`), which its create-task sets
  on the task row. A proposal lists its task row's choices once the row
  exists, else the agent's (`SubtaskProposal.cores`, `memory`); the
  task page's Agent subtasks panel changes a waiting proposal's with
  `setResources` on its task (a `set-resources` command), once the
  task row exists.
- **Agent.** A proposal lists its task row's agent once the row
  exists (`SubtaskProposal.agent`, null before or without one); the
  panel changes a waiting proposal's with `setAgent` on its task (a
  `set-agent` command), offering the configured agents (the roster)
  other than the task's own.
- **Standalone proposals.** An ask's `create_task` ("Ask token") once
  filed a standalone task as a proposal of the asked task; it now files
  a backlog task, and nothing sends a standalone batch any more, but
  the proposals filed before stay decidable as follows. Each was a
  `create-subtasks` with `standalone` set, its item in the project it
  names (the asked task's by default, read with that project's
  settings), related (`related`) to the asked task instead of its
  subtask. Its row (`agent_subtasks.standalone`, migration v2
  `202612270509_standalone_proposals.sql`) shares the parent's 24
  proposals with its subtasks, and the owner decides it with them, on
  the parent's page (a project chat's included) or its own, through the
  same `approve-subtasks` and `reject-subtasks`; the parent's
  `tasks-proposed` notice lists such tasks with their projects. The
  asked task being itself an agent's subtask does not refuse it. The
  parent's scheduler, its completion and its wakes leave standalone
  proposals out: an approved one waits in its project's backlog until
  the owner starts it, a rejected one is closed as won't do. Its link
  requeues the parent in the parent's project (`parent_project` of the
  create-task's detail). A run's `create_task` still files a backlog task.
- **Not created.** When the create-task action of an agent's subtask is
  dead-lettered, the same transaction marks the subtask `failed` with
  the action's last error (`agent_subtasks.failure`, at most 300 bytes);
  so does the reconciler's orphan pass for each later create of its
  batch it cancels behind it (the batch's creates are chained), with
  "an earlier subtask of its batch could not be created". A failed
  subtask is settled (`not_created`), a sibling blocked by it settles
  `blocked`, and the wake reports each as "could not be created" with
  its reason. One already linked to its task is left to settle by it;
  a replayed action creates nothing for a failed one. The batch's
  creates share their command's inbox row: each create notes it
  (`created`), and the dead-letter, in the same transaction and fenced
  by the same update, notes it `failed <why>`; the orphans cancelled
  behind it keep that first reason.
- **Scheduling.** Approved subtasks join the scheduler's set: a chain
  parent's chain waits at a proposal (it never starts one), and any
  other parent's `task-subtasks` family starts each approved subtask
  whose sibling blockers are done, sequentially or in parallel within
  the project's slots, through `start` commands under the scheduler
  lock, like a chain's. Nothing but the owner's go starts a proposed or
  rejected subtask: the owner's `start` command (web or `/gordon start`)
  and a start waiting for its blockers are refused with `proposal-not-approved`
  (approve it first), and the commit checks again whatever the decision
  read: a chain's or the scheduler's start of one is dropped (its node
  `proposed`, or `finished` once rejected), and a start run of one is
  refused with no run and no `running`.
- **Completion.** A parent that is no chain, split by its agent, whose
  subtasks (its agent's and the owner's) are all finished (done, won't
  do, or archived with the row closed) and no proposal of it is left
  to decide or to create, closes as a complete chain does: its
  `task-subtasks` family posts the closed chain-done notice and marks
  it done after it. It stays open, as a chain does, with a live run,
  its pull request open, or the `no-agent` label, and also
  while a wake is pending, or fired with its `wake` command not decided
  yet (a wake run it starts then holds it while live), or its start is
  `queued`. A task whose subtasks are all the owner's is not
  closed.
- **Sweep.** The reconciler's `complete-parents` pass
  (`CompleteParentsSweep`) queues, once per worker start, a synthetic
  `task.updated` (`reconcile: complete-parents`, one delivery key per
  task) for every open, unarchived parent whose subtasks are all closed,
  `MaxCompleteParents` = 500 a pass by task id, so the parents complete
  before every chain closed are decided again; a subtask closing later
  requeues its parents itself.
- **Parent status.** The scheduler's start of an approved subtask makes
  its parent `running` from `backlog`, `queued` or `waiting_on_you`: its
  work is under way. A closed parent stays closed, one in review stays
  in review, and the commit drops the change when no start was admitted
  and no subtask is in flight (every start waits for a slot). A
  `running` parent goes back to `waiting_on_you` on its next decision
  once every agent subtask is settled or waits for the go, unless a wake
  of it is pending (the wake's run takes it) or a run of its own, a
  post-merge step's included, is active (`subtasks-settled`).
- **Wake.** `wait_for_subtasks`, or `create_subtasks` with
  `wake_when_done`, records a wake request over the named subtasks; a
  task has one pending wake, a new request joining it. The agent then
  ends its run; the task stays `running` (it goes `waiting_on_you` when
  a proposal of it waits for the go; the go sets it `running` again).
  A subtask is settled once done, won't do, rejected, cancelled (back in
  the backlog after a run), waiting on the owner after a run, not
  created, or blocked
  for good behind a sibling settled otherwise than done; a proposal
  still waiting for the go is never settled. The wake fires once every
  member is settled: its results are stored and Gordon's own `wake`
  command is queued (header `X-Gordon-Synthetic: wake`, key
  `gordon-wake-<id>`), whose decision posts the `subtasks-settled`
  notice and starts the parent's next run, `task-wake`, named
  `grdn-<task>-<project>-wake-w<id>`. It is the only path that starts the
  parent: the scheduler starts children only (it sets the parent's
  status, never runs it: "Parent status" above). A wake that fired on a
  task since closed, put in the backlog, or under a follow-up only posts the results
  (`wake-no-run`). A wake that starts no run on a task left queued or
  running (the owner added `no-agent` or removed its agent before the
  wake fired, its run exists and ended, or the run is refused) also
  sets the task `waiting_on_you`, unless a run of the task is active.
- **Exactly once.** Every write that settles a member (a task row's
  status, a run recorded, a task closed or synced, a proposal decided or
  linked) then tries the parent's wake in its own transaction, which
  locks the pending wake row and reads the members; the wake fires and
  is marked fired in the same transaction, so a second try waits for
  the first's commit and finds it fired. A request is checked as it is
  recorded, after locking the members' rows, so a wake whose members
  settled first fires then. The worker's backstop pass
  (`WakeBackstop`, `MaxWakesPerPass` = 200 wakes a pass) tries the
  pending wakes, the least recently tried first (each try marks
  `tried_at`), so wakes that stay pending cannot starve the others and
  a worker restart between a settling commit and its wake loses none;
  the wake command's delivery key makes a redelivery a duplicate. A
  task row's write locks the row before the wake, and a decision with
  subtask writes locks its parent's row before the parent's wake, so
  the two never deadlock.
- **Cancelled.** A task closed (done, won't do) or put back in the
  backlog (cancel, chain pause) cancels its pending
  wake in the same transaction (a trigger on `tasks.status`): the wake
  is never fired, no wake command is queued and no run starts. A new
  request on the task once it is open again records a new wake.

What a deployment adds:

- The dispatch configuration's `task-wake` family: the follow-up
  family's template
  (`role` `task-wake`, the follow-up agent configs), on the
  task's branch, its prompt quoting `{{.wake}}` (the
  Markdown list of each subtask's title, mode, Gordon id and outcome,
  also the run's `Body`) and optionally `{{.wake_id}}`.
  `internal/dispatch/testdata/hollingsworth.json` has it. A
  configuration whose wake template does not quote `{{.wake}}` is
  refused at start; one without the template still starts, logging an
  error, and each wake then posts its results, refuses its run
  (`task-spec-no-task-template`) and leaves the task waiting on the
  owner: never a prompt without the results.
- The agent instructions' paragraph on agent subtasks:

  > **Agent subtasks.** To split your task, call Gordon's
  > `create_subtasks` (at most 8 per call): every subtask waits for the
  > owner's approval and may be rejected. A subtask never creates its own subtasks. To continue once
  > they are settled, pass `wake_when_done: true` (or call
  > `wait_for_subtasks`), post a short comment on what you wait for, and
  > end your run: do not poll. Your next run quotes what happened to
  > each subtask (done, won't do, rejected, cancelled, waiting on the
  > owner, not created, blocked). Read a subtask's transcript before relying on its
  > result; for a rejected, cancelled or blocked one, decide whether the
  > task can finish without it and say so in your reply.

## Plan revisions

A task's plan is what the project's planning Session (see "Default
agents"; its `ask_session` by default) proposes before any
implementation: each `propose_plan` (see "Ask token") is a new revision
of the task's plan, numbered per task from 1 in its head's own update
(`task_plans.latest`, so two proposals never share one) and immutable
once written (`plan_revisions`: no runtime role may update or delete it,
and a trigger refuses either even to the schema owner). There is no plan
task mode: the task stays a do task, and only a do task takes a plan.

A revision holds the proposed title and brief (Markdown), the outcome,
the scope and its exclusions, the acceptance criteria, the assumptions
and the open questions, and one of two shapes: one task (`task`: agent,
effort, cores, memory and the rationale) or children (each with its
title, brief, agent, effort, cores, memory and `blocked_by`, the positions
of earlier children). Each choice is a name of the trusted configuration
(what `list_agents` lists), `""` for the inherited default: the MCP
server refuses any other, and approval checks them again. At most
`store.MaxPlanRevisionsPerTask` (32) revisions per task, and none once
one is approved.

The owner approves one exact revision (`approve-plan`, see "Task
commands"), or keeps it for later (`keep-plan`): the task, which its
answered planning request held in `waiting_on_you`, goes back to
`backlog`, and the kept revision (`task_plans.kept_revision`) stays
approvable from there. The owner's approval of a one-task plan may
set its agent, effort, cores or memory (`approvePlan`'s arguments, the
`/v2/` API's `plan_choices`): each one given replaces the revision's,
and is checked exactly as the revision's is; a children plan refuses
any (`plan-choices-children`). Approval resolves every
choice the owner and the revision leave to the defaults and stores what
it resolved (`task_plans.resolved`, read back as `planApproval.resolved`
and the plan read's `approval.resolved`), so a later default change does
not alter what was approved: the agent the owner's, else the revision's,
else the task's one agent (a one-task plan), else the project's `default_agent`, else (no settings
row) the global implementation agent, else its
`auto_assign_variant`, else `default_variant`; the effort the owner's,
else the revision's, else the task row's (a one-task plan), else the
project's `default_effort` for its default agent, else the
agent's own; the cores and memory the owner's, else the revision's,
else the task row's (a one-task plan), else the project's default, else the global one, else the
dispatch's `default_cores` / `default_memory`, a default no longer listed
skipped as a run skips it, none when no level has one. A choice the
owner, the revision or the row names that the configuration does not
list, or an effort the resolved agent's runner does not take, is
refused, never replaced. The resolved effort is written to the task row
as a create-task writes its own, and the task's runs take it as any
task's runs take their row's effort (see "Dispatch configuration").

The plan is read by the web app (`Task.plan`, `planRevisions`,
`planApproval`; a revision's `keptAt`, null unless it is the one kept)
and the `/v2/` API (`GET /v2/tasks/{id}/plan`; a revision's `kept_at`).

## Planning requests

Plan asks the project's planning Session (its planning agent's, see
"Default agents"; its ask Session by default) for a task's plan: the
`plan-now` command (see "Task commands"), on a do task, or `createTask`'s
`planNow` (a do task saved in the backlog, title and description taken
as `askFirst` takes them, then Gordon's own `plan-now` under
`gordon-plan-now`, its text the description). Ask first keeps its own
behaviour. A planning request is an ask whose message carries the
planning rules (prefer one task when one pull request can deliver and
verify the outcome, split only when justified, write the plan with
`propose_plan`, ask only the questions that change the work, reply in at
most two short lines without restating the plan) and runs
under a planning token ("Ask token"), which reads and proposes the plan,
moves a task filed in the wrong project (`move_task`, then no plan:
Gordon plans it again there, below),
files and relates a task the owner's text asks for (`create_task`,
`set_relation`),
and is refused every other write at the call, whatever the message says:
planning never starts, approves, closes or relays anything, and only the
owner's `approve-plan` starts work.

Its activity (`task_planning`, one row per task, the latest request's)
is no task status and no mode:

| State | Meaning | Task |
| --- | --- | --- |
| `waiting` | queued for its Session, not reached (busy, resuming, not ready) | stays in `backlog` |
| `planning` | posted to the Session (`MarkPlanning`), its turn under way | stays in `backlog` |
| `needs_answer` | answered with no plan revision since the request: the Session asks the owner | `backlog` to `waiting_on_you` (notified) |
| `plan_ready` | answered with a new revision (`task_plans.latest` past the request's `base_revision`) | `backlog` to `waiting_on_you` (notified) |
| `superseded` | ended by the owner, `reason` `cancelled` (`cancel-planning`), `started` (a start), `closed` (a close, a complete, a delete, or a reply finding the task closed, archived or deleted), `approved` (an approval while a newer request was pending) or `kept` (`keep-plan` of an answered request's plan); or by its own Session's move, `moved` (below) | as the command leaves it |
| `failed` | `session-unavailable` (its ask dead-lettered: a Session missing, failed or suspended by its spec fails it at once rather than after its tries) or `turn-ended` (its turn did not complete; the owner notified); for a request handed to a plan run ("Plan runs"), `run-refused`, `run-failed` or `run-gone` (the owner notified) | stays in `backlog` |

A new `plan-now` replaces the row, `waiting`, so a failed or superseded
request is retried on the same task, and the owner's answer to
`needs_answer` (or a request for changes to `plan_ready`) is a `plan-now`
with its text. A request is posted only while it is the task's latest
and pending (`PlanningPostable`): one superseded before it was posted is
done with nothing sent. The check is a read before the post, not a lock
across it: one superseded between the two is still sent, and its reply
archived as below. A request found in the Session's journal is marked
`planning` too, so a mark that failed after the post is made on the
retry. A reply is current only while its request is the
latest and pending and its task open in `backlog`, neither archived nor
deleted; any other is recorded with detail `ask superseded`, changes no
status, notifies nothing and never revives the task, and a request still
pending is then superseded with it. `propose_plan` under a planning
token is refused once its request is no longer pending, and on any task
but its own. A decision's planning write (a request or a supersede)
locks the task row first, as a reply does: the two never interleave. A
`cancel-planning` supersedes the request only in the state it read
(pending, answered, or failed), so a reply that answered it first is left, its
task waiting on the owner; and a reply whose request is superseded
before its answer is written changes no status and notifies nothing.

A start supersedes the open request (Dispatch: the task starts from its
current idea and settings), and a task its answered request holds in
`waiting_on_you` with no run of its work ever recorded but moved runs
("Moved runs") may be started; Gordon's own
start of an approved one-task plan (`gordon-plan-start`) leaves the
planning as the approval did. A close, a complete and a delete supersede
it too, and a closed task refuses a late plan (`propose_plan`) or
approval (`approve-plan`, `task-done`).

**Re-plan of a moved task.** A planning Session that finds its task
filed in the wrong project moves it (`move_task`); the move carries the
request (`plan_request`, which only an agent's row may send). Its
decision links the request, when still the task's latest and open
(pending or answered), to the move's `move-task` action
(`task_planning.move_action`). Once the move is made, in its
transaction: a linked request still pending is superseded `moved` (its
Session's late reply archived as superseded), an answered one is left,
the link is cleared, and Gordon queues its own `plan-now` once, keyed
`gordon-replan-<digest of the move-task action's key>`, with the
request's owner's text (`task_planning.text`, kept with each request).
That plan-now is decided like the owner's, from the fresh task: it asks
the new project's planning Session, and a refusal (`ask-lane-off` in a
project without an ask Session, for one) adds a notice to the thread. Its
entry is Gordon's command, not a second owner's message. A request the
owner ended or replaced before the move is made is not re-planned, nor
is a task moved by the owner or a task run's agent, nor one moved again
by the Session of Gordon's re-plan itself: each owner's `plan-now`
re-plans once, so two Sessions that disagree on the project cannot
bounce the task, and that second move only moves it, its request left
to the Session's reply. The move does not
wait for the old Session's turn to end: the new request may be posted
while that turn finishes its reply.

**Moved runs.** A moved run is a finished run of the task's work
(`run.TaskFamilies`) whose recorded project (`runs.project`, the
project at submit time) is set and is not the task's current one: the
run of a misfiled task whose agent moved it, with no pull request.
It no longer counts as the task's work: `plan-now`, `approve-plan`,
`keep-plan` and a start held by planning read only the other runs, and
`plan-now` accepts a task in `waiting_on_you` whose work runs are all
moved runs, putting it back in `backlog`. A live run, or one recorded
with no project, always counts. The web app reads it as `Run.moved`.

The activity is read by the web app (`Task.planning`: `state`
`WAITING_FOR_SESSION`, `PLANNING`, `NEEDS_YOUR_ANSWER`, `PLAN_READY`,
`SUPERSEDED` or `FAILED`, `reason`, `requestedAt`, `updatedAt`,
`baseRevision`: the plan's latest revision when it was requested, so the
plan panel claims changes were requested only while the revision shown is
not newer) and the
`/v2/` plan read (`planning`: `state`, `reason`, `requested_at`,
`updated_at`; null for a task never planned).

### Plan runs

A project whose routing entry has a `plan` profile (`profiles.plan`, a
read-only routing profile; the project needs an `ask_session`, and the
worker refuses to start on a writing or missing profile) runs a planning
request in its own Kelos Task while its ask Session is busy, so several
plans proceed at once. An idle Session still takes the request, as
above. Off for a project without one: its requests wait for their
Session.

- **Hand-off.** The ask lane finds the Session busy (another turn under
  way or waiting in its journal, or another ask holding it past the
  attempt's wait) and the request still `waiting`: it marks the request
  `handed` and queues Gordon's own `plan-run` command (key
  `gordon-plan-run-<digest of the request>`, carrying the request and
  the owner's text) in one transaction, records a notice saying so, and
  the ask is done. A request is marked `planning` just before its
  message is sent to its Session, so one that may be in the journal is
  never handed off; a handed one is never posted.
- **Run.** The `plan-run`'s decision dispatches a `task-plan` run,
  `grdn-<task>-<project>-plan-<first 8 hex of the request's SHA-256>`,
  in the `plan` mode with the project's plan profile, the task's agent
  (its project's default without one) and effort, no branch (it clones
  the Workspace ref), and makes the request `planning` under it
  (`run_name`). The dispatch configuration's `task-plan` template is
  required once a project has a plan profile, and its prompt must quote
  `{{.plan}}` (the planning rules and the owner's text); its data also
  carry `mcp_token_key` (`plan-token`): the run reads its planning
  token from the task's MCP token Secret under that key, the task's own
  token staying under `token`. The submitter applies the planning token
  as its own field manager, `gordon-plan` (the task token staying
  `gordon`'s), so the task's other runs, which apply the task token
  alone, never drop it before the plan run's pod reads it. The run
  continues the task's conversation (`session_id`) through the session store's ask routes
  ("Ask conversations"), which take its planning token (the run routes
  refuse it). A plan run is no work on the task: its status stays,
  it never counts as a run of the task for `in-progress`, and it is
  never limit-restarted. While it is live its request is `planning`, so
  a `plan-now` is refused `planning-pending` as for any pending
  request, and a start supersedes the request and cancels the run.
  A run refused by the router or the dispatch builder fails the request
  `run-refused`; a stale `plan-run` (its request superseded or replaced)
  is ignored `plan-run-stale`.
- **End.** The run's answer (its Task's `response` output) joins the
  thread as its agent's reply, keyed `plan-run/<run name>`, and settles
  the request as a Session's reply does; one that did not succeed fails
  it `run-failed`, and its Task gone before it was seen finish fails it
  `run-gone`. A `cancel-planning`, a start, a close, a complete, a
  delete and an approval that supersede the request cancel its live
  plan run.
- **Asks.** While a task's handed request is pending, its other asks
  are held (deferred under the `plan-run` limit, with a hold notice):
  the plan run has the task's conversation.

What the deployment must add for it: the `plan` profile (read-only, the
clone-only Workspace) on each project that wants it, the `task-plan`
dispatch template reading the planning token from
`{{.mcp_token_secret}}` under `{{.mcp_token_key}}` and resuming and
storing the conversation through the ask routes, and an admission rule
for the `plan` mode.

## Agent session store

The agent listener (`GORDON_MCP_LISTEN_ADDR`) also stores each run's
Claude Code session file (the conversation's JSONL), so the task's next
run can resume the conversation instead of re-reading the task. The
files live in Postgres (`agent_sessions`), never on a branch: they hold
everything the model saw. A session is a cache behind the transcript: a
run with none, or whose resume fails, starts fresh.

Gordon chooses the session id: `session.ID`, a name-based UUID
(version 5) of the task's Gordon id, the same for every run of the task.
The worker renders it into each run of a task (not post-merge steps) as
`{{.session_id}}`, for the Task's env (Claude Code's `--session-id`, or
`--resume` once a session is stored).

Every route but an ask Session's ("Ask conversations" below) takes the
run's task token (`Authorization: Bearer gmcp1_...`, as the MCP server)
and reaches that task's sessions only:

| Route | Answer |
| --- | --- |
| `PUT /v2/sessions/{uid}` | stores the body (1 byte to 64 MiB) as the session file of the run whose current Kelos Task has UID `uid`, replacing the one stored for it: `{"task_uid","run_name","session_id","bytes","sha256"}`. 404 when no run of the token's task has that Task UID (`runs.task_uid`: another task's run, an unknown UID, or a generation since replaced) |
| `PUT /v2/sessions/run/{name}/{inbox}` | the same upload for the run named `name` in its generation `inbox` (its Kelos Task's name and inbox row, which a pod reads from its `kelos.dev/task` and `gordon.spe.quebec/inbox` labels; it has no way to read the Task's UID), stored under that run's current Task UID. 404 when the token's task has no run of that name, the run has no Task yet, or its current generation is not `inbox` (a replaced pod's upload); 400 for a `name` that is not a Task name of at most 63 characters, or an `inbox` that is not a positive integer |
| `GET /v2/sessions/{uid}` | the session file stored for run `uid` of the token's task; 404 without one |
| `GET /v2/sessions/latest` | the session file of the token's task written last (a run's or its ask conversation's); 404 when the task has none |

A file is answered as `application/x-ndjson` with
`X-Gordon-Session-Id`, `X-Gordon-Task-Uid`, `X-Gordon-Run-Name` and
`X-Gordon-Session-Sha256` (hex). Refusals are plain text: 400 a `uid`
that is not lower-case hex and dashes (at most 64), an empty or
unreadable body; 401 without a valid token (`WWW-Authenticate: Bearer`);
403 with an `Origin` header; 405 another method; 413 a body over
64 MiB; 503 with two session requests in flight (each may hold a whole
file in memory), or with one already in flight for the token's task; 500 a database failure. A request may take up to
two minutes, body and answer included. Nothing logs a file's content.
The reconciliation deletes a session `GORDON_SESSION_RETENTION` after
its last upload.

### Ask conversations

A project's warm ask Session serves every task of the project, but each
task's asks continue the task's own conversation, under the task's
session id (the one its runs use), instead of the Session's one shared
conversation. A task's ask names it on its message's third line ("Ask
token"); the Session resumes the task's latest file before the turn and
uploads it when the turn ends, with the turn's ask token, which the
Session pulls ("Ask Session credential"; an ask token only: a task token is refused, 401). A token tied to its
ask ("Ask token") is taken while the ask is delivered and unanswered,
and for `store.AskUploadGrace` (10 minutes) after its reply: the Session
uploads once the turn's result reached its runtime, by when Gordon may
have recorded the reply. Past that, or for an ask not delivered or
dead-lettered, it is refused like any other token (401); a state that
cannot be read answers 503:

| Route | Answer |
| --- | --- |
| `GET /v2/sessions/ask/latest` | the ask token's task's latest, as `GET /v2/sessions/latest` answers it: what the task's last run or ask stored |
| `PUT /v2/sessions/ask` | stores the body (1 byte to 64 MiB) as the task's ask row, keyed by the task's session id (an ask has no Kelos Task UID; `X-Gordon-Task-Uid` answers the session id, `X-Gordon-Run-Name` `ask`), replacing the one stored before: `{"task_uid","run_name","session_id","bytes","sha256"}` like a run's upload. 404 when that key is another task's or a run's row |

The ask row is the task's latest once written, so the task's next run
resumes the ask discussion, and the next ask resumes what a run stored
after it. Its `origin` is `ask` (a run's is `run`). Refusals, the request
limits, the transfer timeout and the retention are the run routes'; an
upload over 64 MiB is refused (413 `past the 64 MiB cap, start a fresh
conversation`) and nothing is stored. Global chat and project chats
name no conversation and keep their Session's shared one.

What the Session pod does with them (Hollingsworth's side): run each
turn in the named conversation (`--resume`, or `--session-id` when the
download finds none), fall back to a fresh conversation on a corrupt or
missing file as the runs do, and start fresh, with a note in its reply,
once the file passes the cap. Gordon still posts to a Session only while
it has no other turn under way (the Kelos runtime runs one turn at a
time, and steers a message posted during a turn into it), so asks on
different tasks of one project still run one after the other.

### Ask Session credential

A project's ask Session pulls its turn's token, which the message never
carries: `POST /v2/sessions/ask-token` on the agent listener,
authenticated by the project's ask Session credential,
`gmcp1_session-<project>_<MAC>`, the MAC an HMAC-SHA256 of
`gordon-mcp/v1/ask-session/<project>` under the same key (the project
name may hold `_`: the MAC is read off the end by its length). Print it
with `gordon mcp-token session-<project>` (reads `GORDON_MCP_KEY_FILE`;
the credential alone on stdout; any project name, configured or not)
and store it in a Secret the project's Session pod mounts. Deterministic
and revoked by rotating the key like every token. It reaches this route
alone: the MCP server, the run and ask routes and the live-run message
route refuse it (401), and this route refuses every other token.

The body is one JSON object, `{"task_id": <Gordon id>, "request_key":
"<request key>"}`, the two values the ask's first line names ("Ask
token"), neither secret, and `"session": "<Session name>"` when the
project has several ask Sessions (its fan-out) holding the ask. The
answer is `{"token": "<token>"}` (`Cache-Control: no-store`): the token
of the ask's turn, the ask's own or a planning request's
planning token, for an ask on that task under that request key
delivered to one of the project's ask Sessions (its `ask_session` and
`fan_out_sessions` in the routing file: a Session shared with another
project, like hollingsworth's with portal's, answers that project's asks
too) and not answered yet.

| Status | Body |
| --- | --- |
| 200 | `{"token": ...}` |
| 400 | `the body must be {"task_id": <Gordon task id>, "request_key": "<the ask's request key>"}, ...`: not one such object (an unknown field, a second value, over 4 KiB), a task id that is not positive, a request key that is not a command key, a `session` that is not a Kubernetes name |
| 401 | `an ask Session credential is required: Authorization: Bearer <token>` (`WWW-Authenticate: Bearer`) |
| 403 | a browser `Origin` |
| 404 | `no ask on this task under this request key is delivered to the project's ask Session and unanswered`: none, answered, dead-lettered, another project's Session's, a project with no ask Session, or a `session` that is not the project's; `this ask's turn carries no token`: a planning request of a variant that is no agent name |
| 409 | `the ask is delivered to several of the project's ask Sessions and unanswered: name the Session (session)` |
| 500 | a database failure |
| 503 | `busy`: the route's 4 requests in flight (its own slots, apart from the file transfers') are taken |

Each request is counted as `gordon_agent_session_requests_total{op="ask_token"}`.
Nothing logs a token or the credential.

### Ask-first tasks

The owner may create a task from free text and ask about it before
anything runs: `createTask` with `fields: {askFirst: true}`. The web
app no longer sends it: its quick-add line (Ctrl+Enter) and full new
task form offer *Plan* instead (see "Planning requests"), and
Shift+Enter on the quick-add line dispatches the task.

- The text is the description, else the title. A blank title becomes
  the text's first non-blank line, cut to 250 bytes (an ellipsis
  ending a cut one); a blank description becomes the title.
- The task is a do task whatever the project's default mode (its plan's
  subtasks and its own start are do), saved in the backlog. The
  mutation refuses `askFirst` with `send`, with a mode other than `DO`,
  and in a project without an `ask_session` (`ask-lane-off`); an
  agent's create-task cannot set it.
- Once the task is set up, Gordon queues its first ask, the text, as
  its own command `command/task/<Gordon id>/gordon-ask-first`
  (`event.AskFirstKey`, header `X-Gordon-Synthetic: new-task`). An
  ask under that key, and only that one, is an ask-first ask
  (`ask_first` on the ask-session action's detail): its message puts,
  between the header lines ("Ask token") and the owner's text, an
  instruction to answer the text when it is a question, or else to
  propose an implementation plan as subtasks of the task
  (`create_subtasks`, each with its agent from `list_agents`, effort,
  cores, memory and `blocked_by` order) with its reasoning in the
  answer, approving, rejecting, starting and closing nothing.
- The owner then approves and starts the plan (`approveSubtasks` with
  `start`), rejects it, or revises it with another ask on the task,
  which continues the task's conversation ("Ask conversations"). The
  answer leaves the task waiting on the owner, as every ask's does.

## Messages into a live run

A follow-up queued behind the run answering its task ("One responder per
task") can be delivered into that run while it runs, instead of starting
as the next turn once it ends. Gordon does not push it: the run's pod
asks, on the agent listener, with its task token, and Gordon hands it the
messages it can take. Without a dispatch configuration (no Kelos) the
route is not served.

`POST /v2/runs/{name}/{inbox}/messages?after=<id>`: `name` and `inbox`
are the asking run's Kelos Task name and generation, its pod's
`kelos.dev/task` and `gordon.spe.quebec/inbox` labels. The rendered
Task sets `KELOS_TASK_NAME` on its init containers only, not on the agent
container, so the hook reads both from the pod's labels, such as a
downward API volume its image mounts; `after` (default 0) is the
last delivery id the run already read. Gordon first delivers into the
run, then answers every message delivered into that generation after
`after`, oldest first, at most 32:
`{"messages":[{"id","run","source","ref","body","delivered_at"}]}`
(`run` the follow-up run that no longer starts; `body` the owner's
message as the transcript holds it, HTML for `source`
`vikunja` (imported), Markdown for `gordon` and `github`; `ref` its URL, or "" for a
Gordon message). Asking again with the same `after` answers the same
messages, so a pod that lost an answer loses no message; it should
remember the highest id it handed to its agent.

What is delivered: the task's follow-ups queued behind the asking run, in
the order they would have run, while each is an owner's message (a
queued comment's or a `do`'s follow-up, its owner's message in the
transcript) whose run would have run like the asking one: the same
variant, agent, model, effort, image, credential, execution profile,
ServiceAccount, Workspace, permissions and capabilities (only the mode
and the configuration version may differ). The first queued run that is
not one (a wake, a held implementation run, a follow-up in another mode's
profile, read-only or not, or for another agent) stops the delivery, so
no message is answered before one queued earlier; a run whose submission
dead-lettered is passed over, as it holds nothing back. Each delivery is
decided under the admission lock, from a fresh read, only while Kelos
still runs the asking run's Task (unfinished) and has no Task of the
follow-up's run; the follow-up's run is then finished and its
submission cancelled (it never starts, as a retracted one), the message
recorded as delivered into the asking run (`run_deliveries`), and the
task's transcript gets a `run_event` entry, detail `delivered`, ref the
follow-up's run, body the asking run's name (after the run's `stopped`
event). A run asking with nothing to take takes no lock.

Only a run answering a task asks (implementation, follow-ups,
wakes): its Task must be created (`active`) and the generation its
current one. Refusals are plain text: 400 a `name` that is not a Task
name of at most 63 characters, an `inbox` that is not a positive integer,
an `after` that is not a non-negative integer; 401 without a valid token
(`WWW-Authenticate: Bearer`); 403 with an `Origin` header; 404 when the
token's task has no such live run; 405 another method; 503 with eight
message requests in flight, or one already in flight for the token's
task; 500 a database or Kelos failure. A request may take up to 20
seconds, the admission lock's wait included.

The agent side is the runner image's: something in the pod (for Claude
Code, a hook between tool calls) asks and hands the messages to the
agent. A message delivered to a run that then ends without reading it is
not queued again: the owner sees it delivered in the thread and sends it
again.

## Global conversation

Gordon keeps one conversation with one Kelos Session, held by one
Gordon-only task: the global chat task, of origin `global-chat`, which
migration `202612141622_global_chat_task.sql` creates in the reserved
project `global` (a routing file naming a project `global` fails the
worker's start). A partial unique index allows one such task. The routing
file's top-level `global_session` uses the ask Session contract:

```json
{"global_session":{"name":"global-chat","variant":"claude-opus","turn_timeout_seconds":1800}}
```

The router reads the task's `origin` before its project: on the global
chat task it takes `ask`, posted to `global_session`, and
`restart-session` (see "Restarting a chat's Session"), and refuses
every other command (start, set-agent, modes, relations, move, close,
delete...) as `global-task`. The ask is a `chat-session` action valued
`<task id>/<command key>` whose detail names the task; its owner message
is the command's transcript entry, as any ask's, and its reply an
`agent_reply` (detail `ask`, author the variant, ref the Session, key
`ask/<session>/<value>`). Hold notices go to the task's thread as an
ask's do. Gordon never writes the task's status. The board, the inbox,
the search (the web's and `search_tasks`) and the project lists leave
the task out; the web reads it through `globalChat { id }` and the
`task` query, where `kind` is `GLOBAL_CHAT` and `messageModes` is `ASK`
alone (none without `global_session`).

Without `global_session` an ask on the task is refused as
`global-chat-off`. The worker queues one durable `chat-session` action
against `kelos-session/kelos-agents/<name>`, serializes it with every
other turn of that Session, and recovers an ambiguous write from the
Session runtime journal. Neither carries a per-ask MCP token; the
Session's deployed AgentConfig supplies its `global-chat` identity,
which reads and writes any task by id (see "Global chat identity").
Each message the Session receives starts `Message from the owner in
Gordon's global chat, the thread of Gordon task <id>: read its earlier
turns with the gordon MCP tool read_transcript (task_id <id>).`, a blank
line, then the text as typed (so neither the runtime nor Claude Code
takes a leading `/` or `!` as a command).

The web app shows the global chat at `/chat` (key `c` from a page of no
project, or of a project without a chat; see "Project chats"): the task page of
the global chat task, its thread, reply box (ask alone), retract and
retry, hold notices, attachments and branching a message into a new task
kept, every other control left out, and its header naming the running
template's variant and model (`globalChat.session.running`) and, while
it is switching, also "switching to" the chosen one's model. The
taskless chat it used before (`/v2/chat`, the `chat` command under
`command/global/<key>`) is gone: a `chat` row left in the inbox is
refused as malformed. A `chat-session`
action such a command queued before (no task in its detail) is still
executed: the executor records its owner message (key
`global-chat/<key>/owner`, author `policy.owner`) once the
Session accepts it and the reply when the turn ends
(`global-chat/<key>/assistant`), both in the global chat task's
transcript. The migration copied `global_chat_entries` there in order
under the same keys, so an action queued before it finds its reply
recorded; until a later migration drops the table, a trigger copies each
entry an older pod still writes to it, and another mirrors each of these
owner messages and replies back into it, so an older pod's ask recovery
sees them.

## Project chats

Each project with an `ask_session` has a chat: one Gordon-only task of
origin `project-chat` in the project, titled `<project> chat`, whose
thread is the owner's conversation with the project's chat Session (its
chat agent's, see "Default agents"; its ask Session by default) about
no task in particular. Its first open (`openProjectChat`) creates it,
through the function `project_chat_task(text)` (v2 migration
`202612212247_project_chat_task.sql`, which also allows the origin and
a partial unique index of one per project). As on the global chat task,
the router takes `ask` and `restart-session` (see "Restarting a chat's
Session") and refuses every other command as `project-chat-task`; Gordon never writes its status, and the board, the
inbox, the search and the project lists leave it out. The ask is an
ordinary ask of the project (`ask-session` action, per-ask MCP token,
refused `ask-lane-off` without an `ask_session`), its detail marked
`chat`, so the Session receives a task's header followed by `, sent in
the project's chat, about no task in particular: this task is the chat's
thread, whose earlier turns read_transcript reads`. The header still opens
`Ask from the owner on Gordon task <id> "`, the line the Session's hook
pulls the turn's token for (see "Ask token"): a chat message opening
otherwise reaches the gordon MCP server with no token. The web app shows it at `/chat/<project>` (key `c` from a page
of the project, and a "Project chat" link beside a project's heading),
with a picker of every chat; a message branched from it drafts a plain
new task of the project.

Without `templates` (above), the Session itself is deployed by
Hollingsworth with its read-only clones and wiki, and its `global-chat`
MCP identity (task reads and writes). To remain
always up it has no idle suspension or deletion policy. Gordon still
tolerates and resumes an idle-suspended Session because the executor is
shared with the ask lane.

### Gordon-managed global Session

With `templates`, Gordon owns the Session instead: the owner picks its
agent in Settings, and changing it replaces the Session.

```json
{"global_session":{"name":"global-chat","turn_timeout_seconds":1800,"templates":[
  {"name":"claude","variant":"claude-opus","spec":{"worker":{"type":"claude-code","...":"..."}},
   "refresh_command":["python3","/opt/kelos-global-chat/global_refresh.py"]},
  {"name":"codex","variant":"gpt-sol","spec":{"worker":{"type":"codex","...":"..."}}}]}}
```

Each template is trusted configuration: `name` (a DNS label, what the
setting names), `variant` (its model is the one the web app shows; its
runner's `type` must be the spec's `spec.worker.type`), `spec` (the
`kelos.dev/v1alpha2` SessionSpec, copied as is), optional `labels` and
`annotations` (none under `gordon.spe.quebec/`), and an optional
`refresh_command`. `variant` at the top may then be left out: the first
template's authors a reply from a Session whose template Gordon cannot
tell. The Session's `name` is at most 52 characters (Kelos names its
StatefulSet, and so its workspace claim `workspace-<name>-0`, after it).
The worker refuses to start on an invalid template.

The choice is one row of `global_session` (migration
`202612141819_global_session.sql`): the template's name (`''` for the
first) and a revision the web role bumps on each new choice
(`setGlobalChatTemplate`), and the template, revision and UID of the
Session the worker last saw running from it. `globalChat.session` shows
the templates, the choice, the running template's model and
`switching`, true while the Session does not run the choice yet.

A reconcile pass (at the worker's start, then each
`GORDON_RECONCILE_INTERVAL`) reads the choice and the live Session. A
Session carrying the chosen template's name and content hash (Gordon's
`gordon.spe.quebec/global-template` and `global-template-hash`
annotations) is recorded as running. Anything else (no Session, one
terminating, another template's, Hollingsworth's unannotated one, or one
made from a template whose configuration changed since) queues one
`replace-global-session` action on the inbox row `gordon/global-session`,
keyed by the revision, the template, its hash and the UID of the Session
last seen running, while no other such action is open. The action, under
the Session's target lock (an ask posting to it holds the same lock):

1. does nothing when the choice moved on since it was queued (the pass
   queues the newer one);
2. records a Session already made from the template (a create whose
   answer was lost);
3. otherwise asks the API server whether it would admit the new
   Session (a server-side dry-run create, `dryRun=All`, which runs
   Kelos's `kelos-session-spec-guard` policy; a name taken there means
   admitted); while it would not, the old Session is kept and the
   attempt fails, retried with the outbox's backoff;
4. then deletes the Session, its UID as the precondition, with
   background propagation, and waits (deferred, no attempt counted) until
   it is gone;
5. waits until its workspace claim is gone too: Kelos sets the Session as
   the claim's controller (`blockOwnerDeletion: false`), so the garbage
   collector deletes the claim after the Session, and a new Session of the
   same name would otherwise find the old claim, controlled by the old
   Session, and fail to reconcile. The new Session gets a fresh claim; the
   old clone and conversation are not reused;
6. creates the Session from the template, labelled
   `gordon.spe.quebec/global-session` and annotated with the template,
   its hash and the revision, and records it.

A refused dry run or create (the guard, synced by its own ArgoCD
application, not admitting the template's spec yet) is a failed
attempt, not a permanent failure: it is retried until
`GORDON_MAX_ATTEMPTS` run out, which at the default backoff
(`GORDON_RETRY_BASE`, `GORDON_RETRY_MAX`) spans about two hours. A replace that failed for good (its attempts run
out) is not tried again until the choice or the template changes; when
it failed at the dry run, the old Session is still running.

While a replace is open, or the choice is not the one seen running, an
ask on the global chat is held (deferred, no attempt counted) with a hold
notice naming the template; once the new Session is ready it goes out.
Its reply is authored by the running template's variant. Before posting
each turn, the worker runs the running template's `refresh_command` in
the Session pod's agent container through `pods/exec`, for at most 20
seconds; a failure or timeout lets the turn go ahead and records a
notice (detail `ask-refresh-failed`) in the thread, once per ask. This
replaces Claude Code's `UserPromptSubmit` hook for runners that have no
such hook.

Hand the Session over by removing it from Hollingsworth's chart in the
same change that adds `templates`: the pass replaces a Session it did not
create, and ArgoCD would recreate a Session it still renders.

### Restarting a chat's Session

The header of the global chat and of each project chat has a Restart
session button (shown while the chat takes an ask). Confirmed, it sends
`restartChatSession`, the `restart-session` command on the chat task
(see "Task commands"), once per click. The worker's `restart-session`
action, which takes no target lock (it never waits for the turn under
way: a stuck turn is what it is for), each attempt:

1. Reads the Session. Missing, being deleted, or with no pod
   (`status.podName` empty: idle-suspended, pending), it records a
   notice saying there is nothing to restart and does not wake the
   Session.
2. Reads the pod. Gone, being deleted, or created after the command was
   received (an earlier attempt's restart whose answer was lost), it is
   left as it is; a pod of the command's second (the API server's
   timestamps have no fraction) is deleted, so a restart may repeat but
   is never skipped.
3. Otherwise deletes the pod, its UID as the precondition, with
   background propagation. The Session's StatefulSet makes it again with
   the same workspace claim: the clones, the wiki and the runtime's
   journal are kept, and the next turn resumes the conversation from the
   agent session store. A turn under way is cut off; its ask goes on as
   an ask to a Session whose pod went away does.
4. Records the notice `Session <name> restarted: ...` (detail
   `session-restarted`; nothing to restart: `session-restart-skipped`),
   key `session-restart/<session>/<value>`, author `policy.service_user`,
   in the chat's thread. Only a pod this attempt deleted is said deleted,
   with a turn cut off; a pod gone, being deleted or made again meanwhile
   is said already replaced, and a pod created after the command is said
   left running.

A read or delete the API server refuses (a missing right) records a
notice quoting the refusal and naming the right it lacks (to read
Sessions, read pods or delete pods; detail `session-restart-refused`,
the key ending `/refused`) and gives up; any other failure is retried with the
outbox's backoff. The Kelos request metrics count the pod's read and
delete as `get-pod` and `delete-pod`.

## Ask lane

Besides submitting a Kelos Task, the worker can answer a task's `ask`
command (see "Task commands") from its project's warm Kelos Session: a
`kelos.dev/v1alpha2` Session in `kelos-agents`, named by the project's
`ask_session` in the routing file:

```json
{"name": "gordon", "ask_session": {"name": "ask-gordon", "variant": "claude-opus", "turn_timeout_seconds": 1800}}
```

`name` is the Session's (a Kubernetes object name), `variant` an agent
variant, the author of the replies, and `turn_timeout_seconds` how long
one ask's turn may run (default 1800; negative or over 9223372036, the
longest duration in seconds, refused). A project
without `ask_session` refuses asks (`ask-lane-off`); the worker refuses
to start on an invalid one. The Session itself (worker, credentials,
Workspace, PVC, idle policy) is deployed with Kelos, not by Gordon: its
`idlePolicy.suspendAfterSeconds` scales its pod to zero when idle, and
it should set no `deleteAfterSeconds` (a deleted warm Session is not
recreated: its asks are retried and then dead-lettered, `session <name>
not found`).

An on-demand Session (`"on_demand": true` on an `ask_session` or a
`fan_out_sessions` entry; refused on `global_session`, which has
`templates` instead) is the opposite: Gordon creates it when an ask
finds it missing, and Kelos deletes it, and its workspace claim, once
idle (`idlePolicy.deleteAfterSeconds`). Its template is the key named
after the Session in the `ask-session-templates` ConfigMap of
`kelos-agents` (Hollingsworth's `helm/kelos` renders it), a JSON object
`{"labels": {...}, "spec": {...}}`, read afresh on each create. The
attempt that finds the Session missing:

1. Reads the template. A ConfigMap missing or refused, a key missing, or
   a value that is no JSON object with a `spec` object fails the
   attempt, retried, with a hold notice naming why; nothing is created.
2. Waits (deferred, `gordon_deferred_total` limit `session`) while the
   deleted Session's workspace claim `workspace-<name>-0` is still there:
   Kelos makes the new Session's claim under that name.
3. Creates the `kelos.dev/v1alpha2` Session `<name>`: the template's
   spec as written (numbers kept exactly, since
   `kelos-session-spec-guard` compares it), the template's labels plus
   `gordon.spe.quebec/on-demand-session: "true"`, no owner reference, no
   finalizer, no annotation. Created, or found created meanwhile
   (AlreadyExists), the ask is deferred until the Session is ready, as
   for a resume; a create the API server or the guard refuses fails the
   attempt, retried, with a hold notice quoting the refusal.

An ask to any Session being deleted (its `deletionTimestamp` set) is
deferred until it is gone, posting nothing: for an on-demand one, the
next attempt creates it again.

A `fan-out` asks the same text of several agents at once. It needs one
warm Session per agent: the project's `ask_session` and further ones in
`fan_out_sessions`, each its own Session on its own variant (at most 4
Sessions in all, `profile.MaxFanOutSessions`; a repeated name or variant,
or `fan_out_sessions` without `ask_session`, is refused at start):

```json
{"name": "gordon", "ask_session": {"name": "ask-gordon", "variant": "claude-opus"},
 "fan_out_sessions": [{"name": "ask-gordon-gpt", "variant": "gpt-sol"}]}
```

Each fan-out Session is deployed with Kelos like the ask session (its
own `kelos.dev` Session in `kelos-agents`, worker on that variant's
agent image and credentials, Workspace, PVC, idle policy); Gordon needs
no other permission. An `ask` still goes to one Session, the chat
agent's (its `ask_session` by default: see "Default agents"), and a
project without `fan_out_sessions` refuses fan-outs, so a configuration
without them is unchanged. Each Session's ask is its own action (target
`kelos-session/kelos-agents/<session>`, the same value), under its own
Session's lock, and its reply its own transcript entry (key
`ask/<session>/<value>`, author the Session's variant). The asks go to
the Sessions, never to the task's agent run.

The ask is an `ask-session` action on target
`kelos-session/kelos-agents/<session>` (its own provider limit, so it
never takes a Task submission's slot), value `<task id>/<idempotency
key>`. Each attempt:

1. Reads the Session. Idle-suspended by its policy, it is asked to
   resume (the controller's `kelos.dev/session-idle-resume-request`
   annotation, as `kelos session connect` sets it, conditional on the
   version read; a new value when the one there is an earlier resume's,
   acknowledged) and the ask deferred; pending or without a pod, it is
   deferred; resumed, its request is acknowledged (which starts its next
   idle period). A resume write that lost a race (a Conflict: the
   Session changed since it was read) defers the ask too. Suspended by
   its spec, failed or missing, the attempt fails and is retried (a
   missing on-demand Session is created, above). Being deleted, it is
   deferred.
2. Execs `/kelos/bin/kelos-session-runtime client` in the pod's
   `kelos-agent` container (the API server's websocket exec,
   `v5.channel.k8s.io`, or `v4`) and, holding the Session's target lock,
   replays the runtime's journal. A message already posted under the
   ask's request id (`gordon/<value>`) is not posted again; otherwise,
   while another turn runs or waits (the runtime would merge a second
   pending message into it), the ask is deferred (`gordon_deferred_total`
   limit `session`), else it is posted as its own turn as
   `Ask from the owner on Gordon task <gordon id>
   "<title>" (project <name>, ask <request key>).`, then, on its own
   line, `Read it with the gordon MCP tools (task_id <gordon id>); the
   Session's hook hands this ask's token to the gordon server.`, never
   the token itself (see "Ask token"), a blank line, then the text. Just before it is posted, or once it is found
   in the journal, the ask is recorded delivered (`ask_deliveries`), from
   when its token is accepted; a failed record fails the attempt
   (retried) with nothing posted. Without an MCP key the first line ends in `:`
   and there is no token line. The Gordon id is read from the task's row
   on each attempt, before the Session is touched; a task without a row
   yet fails the attempt, retried.
3. Waits for the turn's end, at most 45 seconds and 10 seconds short of
   the attempt's deadline (half of `GORDON_LEASE_TTL`); the same wait
   bounds the exec's connection, the wait for the target lock and the
   journal replay. A turn still running, or a wait that ran out before
   the exec connected, defers the ask, which looks again after
   `GORDON_KELOS_BUSY_DELAY`, without counting an attempt. A started turn
   past `turn_timeout_seconds` (from the time the runtime recorded the
   message) is interrupted.
4. Records the reply: the turn's text blocks joined by a blank line
   (`(no reply: the session's turn ended <status>)` when there is none),
   keyed `ask/<session>/<value>`, once; an action whose reply is
   recorded is done (its recovery checks only that).

While step 3 waits, the turn's text so far (its finished text blocks and
the one still streaming, from the runtime's `assistant.delta` events,
joined as the reply joins them) is saved as the ask's draft in
`ask_drafts`, under the reply's key: at each block's end, and on a delta
at most every `asklane.DefaultDraftInterval` (1 s, on the runtime's
event times); a new attempt saves what its replay found. Once the turn
has ended, its draft is its reply: an interrupted turn's unfinished
block is dropped from both. The runtime journals `assistant.delta` only
when it runs Claude Code with `--include-partial-messages`, as the Kelos
runtime does (v0.64.0); a runtime without it journals no delta, and an
ask then shows its draft only at each block's end. A failed draft
write is dropped (the ask goes on). Recording the reply deletes the
draft in the same transaction, and a draft write after the reply is
recorded writes nothing. Dead-lettering an ask or a chat deletes its
draft in the same transaction (`ActionFailed`); a page already showing
it keeps it until reloaded, since a draft's deletion is not announced.
The web thread shows each draft at its end, with no chip and its body
muted (`aria-busy`), until the reply's entry arrives; the owner's
message keeps its `answering…` chip meanwhile.

A deferral counts no attempt, so an ask whose Session never frees up
is deferred without end. Its reason, the action's `last_error` (logged
`action held back` when it changes), names what it waits for:
`session busy with another turn: turn <id> (request <id>, running` or
`waiting to start, message at <time>)` for the turn the journal shows
open, `turn still running: turn <id> (...)` for its own turn, with
`behind turn <id> (...)` when it has not started, and `session journal
not read in time` when the replay outlasted the wait. Each reconcile
pass sets `gordon_ask_oldest_open_age_seconds` (see "Probes and
metrics") and records, once per ask, a notice on the task of each ask
queued 15 minutes to a day ago (`asklane.DefaultStallAfter`,
`asklane.StallLookback`) that has no reply: still tried or
dead-lettered, it gives the time the ask was sent, the Session, the
failed attempts and that last reason (transcript key
`ask-stalled/<session>/<value>`, detail `ask-stalled`, author
`policy.service_user`; logged `ask without a reply`). The
reply, when it comes, is recorded as before.

Before that, the task's thread says why the ask waits, as soon as it
does: each attempt held back (deferred, or failed by a Session missing,
failed or suspended by its spec) records a notice naming the reason
(`The ask is held: Session <name> is not ready (phase <phase>, no
pod). Session message: <status.message>.`, resuming, busy with another
turn, not reached, locked or read in time, missing, failed, suspended,
being deleted, created on demand or not creatable from its template),
unless the ask's latest hold notice says the same: one notice per
change of reason, not per retry. The Session's status message is cut to
`asklane.MaxSessionMessage` runes. Once a held ask reaches its Session,
a notice says the hold is over, and the ask records no hold notice
after it. Keys `ask-held/<session>/<value>/<n>` and
`ask-held/<session>/<value>/delivered`, details `ask-held` and
`ask-delivered`, author `policy.service_user`; a global chat's
go to the global chat task's thread. The web thread leaves these notices to the history tab
and shows the latest one's reason on the ask's chip instead (`ask ·
answering… · relaunching session…`, the notice as its tooltip).
A failed read or write of these notices keeps a deferral
a deferral and is added to its reason; one of the delivered notice fails
the attempt, retried.

An ask changes no task status and is no task responder: it neither holds
nor waits for the task's runs, and asks of every task of a project take
the Session's turns one at a time. The Kubernetes rights it needs are in
"Modes and identities"; the Kelos request metrics count its reads and
writes as `get-session`, `patch-session` and `exec`, and an on-demand
Session's create as `get-configmap`, `get-claim` and `create-session`.
A chat Session's restart (see "Restarting a chat's Session") counts
`get-session`, `get-pod` and `delete-pod`.

## Post-merge steps

An agent declares, through `set_post_merge_steps`, the allowlisted
recipes Gordon runs once its task's pull request merged (and the owner
said go, for a recipe that requires it), instead of an "Once the PR is
merged, run:" comment. No model chooses what runs after that: a
model-free runner Task runs exactly the declared, allowlisted recipe on
the merge commit. Gordon knows no recipe, credential or host itself: an
installation adds or removes a recipe with a routing file change only.

The routing file's `post_merge_steps` is the allowlist (none: the steps
are off, the tool refuses and `run-steps` answers `post-merge-steps-off`):

```json
"post_merge_steps": {
  "runner": {"type": "opencode", "image": "<step runner image>", "credential_type": "none"},
  "command": ["just"],
  "limits": {"max_steps": 20, "max_args": 16, "max_arg_length": 200, "max_log_bytes": 65536},
  "recipes": [{"name": "onboard-apply", "profile": "steps-onboard", "projects": ["hollingsworth"],
    "min_args": 1, "max_args": 2, "args": [{"enum": ["plan", "apply"]}, {"pattern": "repo=[a-z0-9-]+"}],
    "requires_go": true}]
}
```

- `command` (optional, default `["just"]`, at most 8 words, none empty
  or holding a blank) is the words a step's command line starts with,
  before its recipe and arguments: the notices and the transcript show
  that line, and the template gets it as `command` and `command_json`.
  The runner image runs it; Gordon runs nothing itself.
- `limits` (optional, each key too) lowers the built-in bounds, which are
  also each key's default and its most: `max_steps` (20) steps a task
  declares, `max_args` (16) the most a recipe's `max_args` may be,
  `max_arg_length` (200) bytes in one argument, `max_log_bytes` (64 KiB)
  of a step's log on the transcript. 0 is the default; a negative value
  or one over the bound refuses the worker, as does a `max_log_bytes`
  under 1 KiB.
- A recipe name is 1 to 63 of `[a-z0-9_-]` starting with `[a-z0-9]`;
  `projects` are the projects whose tasks may declare it. `min_args` and
  `max_args` (0 to `limits.max_args`, `min_args` not above `max_args`)
  bound its arguments; each argument is 1 to `max_arg_length` of
  `A-Z a-z 0-9 . _ : / = @ + , -` not starting with `-` (one word, never
  an option), whatever its recipe says. `args` (optional, at most
  `max_args` entries) is a rule per position, the first for the first
  argument: `pattern`, a Go regular expression the whole argument must
  match (Gordon anchors it; it must compile on its own; at most 1024
  characters), or `enum`, the
  values it may take (each one the floor admits), not both; `{}` or an
  argument past the list needs the floor alone. Gordon checks the
  arguments at declaration and again when the step is dispatched: a rule
  tightened since refuses the step's run (`step-args-refused`), as an
  unlisted recipe does (`unknown-recipe`). An unlisted recipe is refused:
  a step that cannot run in-cluster stays a manual or `local` step for
  the owner.
- `requires_go` (optional, default `true`): `false` lets a step of the
  recipe start without the owner's go, once the step before it succeeded
  and its ArgoCD condition holds. The go is asked once per merge, at the
  first step whose recipe requires it, and holds for every step after
  that one; the steps before it run without it. A failed step always
  waits for a new go, whatever its recipe. Nobody approves the arguments
  of a step that runs without the go, so such a recipe needs a `pattern`
  or `enum` rule for each of its `max_args` positions: one left to the
  floor refuses the worker.
- Each recipe names its own execution profile: a ServiceAccount, the
  `post-merge-step` capability (writing; only a recipe's profile may grant
  it, and only to a step run), any of the installation's capabilities
  (below) its credentials need, and in the dispatch file's `profiles` the
  Secrets that recipe alone needs (never a whole `.secrets.env`). The
  worker refuses to start with a recipe profile that is read-only, has no
  ServiceAccount, lacks the capability, grants one no class is configured
  for, or is an ops target's, the review profile or a project's, with the
  capability in another profile, or with `post_merge_steps` and no
  `post-merge-steps` family template or no dispatch profile entry for a
  recipe's profile.
- `after_argocd_app` holds a step until that ArgoCD Application is
  `Synced` at a revision containing the merge commit (GitHub's compare of
  the two). The Application must have a source on the pull request's
  repository: a sync that cannot be read (that, a missing Application, a
  refused read) leaves the step waiting, logged by the steps wait pass.
  It needs `GORDON_ARGOCD_NAMESPACE` and `get` on its Applications.

### Capabilities

A profile's `capabilities` are names the deployment binds to Secrets,
roles and network policies; Gordon only needs to know whether each one
writes (a read-only profile may not grant a writing one, a writing mode
needs a profile that grants one). It fixes the class of the four it
enforces semantics for, `post-merge-step`, `cluster-write`, `aws-apply`
and `ansible-apply` (each writing, each granted by its own profile only).
The routing file's `capabilities` classifies the rest:

```json
"capabilities": {"github-write": {"writes": true}, "github-readonly": {"writes": false},
  "aws-step-dns": {"writes": true}}
```

Without the key, nothing besides the four built-in capabilities is
classified. A name neither built in nor classified fails closed: a
profile granting it is refused (`unknown-capability`), at start for a
recipe's profile and at resolution for any other. The map may not name
a built-in capability, and each name is 1 to 63 of `[a-z0-9-]`, starting
and ending with `[a-z0-9]`.

The flow, each step a decision from fresh state:

1. When the task's agent pull request merges with steps declared, the
   merge-close binds them to the merge commit (`post_merge_steps`, v2
   migration 0007) instead of finishing the task: only the pull request
   labels come off, and the task is requeued.
2. Its decision (family `post-merge-steps`) runs the steps whose recipes
   need no go, in order, until the first step that requires it, then
   posts `steps-waiting`, listing the steps from that one on and the go
   command, once that step's Application synced (when it names one). A
   merge whose recipes all need no go posts none.
3. The owner's `run-steps` command (API or `/gordon run-steps`) submits
   the waiting step's Task: `grdn-<task>-<project>-step<n>-<merge8>`, mode
   `model-free`, the recipe's profile, the project's Workspace, no branch,
   no variant (no variant limit counts it), no `mcp_token`.
4. When a step's Task finishes, the run observer puts its log on the task's
   transcript (kind `step`, detail the phase, ref the Task, body the
   command line and the end of the runner's `response` result, at most
   `limits.max_log_bytes`) and requeues the task: the next step runs once the previous
   succeeded (and its Application synced: no webhook says when, so the
   reconciler's steps wait pass reads each waiting task's Application
   every `GORDON_RECONCILE_INTERVAL` and requeues the task once it has).
5. A failed or stopped step posts `steps-failed` (the task
   `waiting_on_you`) and is never retried: the steps after it do not run until the owner
   sends `run-steps` again, which runs the failed step as attempt `n`
   (`-a<n>`).
6. Once every step succeeded: `steps-done`, the `merge_close_labels` off
   and the task marked done.

The `post-merge-steps` family template renders, besides the common
fields, `recipe`, `args` (a list) and `args_json` (a JSON array),
`command` (the whole command line, `command` then the recipe and its
arguments, a list) and `command_json` (a JSON array), `step`, `steps`,
`attempt`, `merge_sha`, `pr` and `task`, all from the bound step and the
routing file, never from a payload. The runner image checks out
`merge_sha`, runs the command line and reports its output (what it
already scrubbed of secrets) as the Task's `response` result.

The task's `manual_steps` flag is the `manual steps after merge` label
or, on an open task, steps declared or left on its latest merge. A
declaration sets it on an open task's row at once.

## Logs

One JSON object per line on stdout. Correlation keys: `inbox_id`,
`delivery_key`, `request_key`, `source`, `kind`, `action_id`, `action_key`,
`task` (a Kelos Task name);
a decision's run names are in its family's `runs` field. Bodies, comments and prompts are never logged (a built Task, prompt included, lives in `runs.task` until `GORDON_BODY_RETENTION` after the run finished); credential-shaped
values in any field are masked (Gordon's API tokens, `gordon_pat_…`,
included) and long values truncated. No request header is logged, so
neither `Authorization` nor a forward-auth header is.

## Answers to senders

`202` stored, `200` duplicate (already stored), `202` ignored (an event
type nobody routes, not stored), `400` malformed or cut short, `401`
unsigned, `403` bad signature, `404` unknown source, `405` not POST, `408`
body too slow, `411` no Content-Length, `413` over the source's cap
(GitHub 25 MiB, others 10 MiB), `431` head over 64 KiB, `503` busy or the
database unavailable (the sender retries; nothing was acknowledged).

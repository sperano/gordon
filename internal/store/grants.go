package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// Roles are the least-privilege database roles the receiver, the worker
// and the web mode log in as; the migrator (the schema owner) grants
// them. An empty name grants nothing.
type Roles struct {
	Receiver string
	Worker   string
	Web      string
}

// workerTables are the tables the worker reads and inserts into; it
// deletes only from workerDeletes, and it never changes the schema. The
// inbox is the receiver's for webhooks: the worker inserts only its own synthetic
// deliveries (workerInboxInsert: requeues, reconciliation, its own
// start commands and alert batches, never a body digest; a row policy
// refuses any row that is not a task, GitHub, command or Alertmanager
// delivery with the synthetic header) and its MCP server's agent
// commands (a command row with the agent command header) and asks'
// image-build requests (an image-build row with the ask image build
// header), and it updates only the queue
// bookkeeping and the body (pruning).
var workerTables = []string{
	"actions",
	"alert_batches",
	"alert_causes",
	"alert_firings",
	"agent_sessions",
	"agent_subtasks",
	"ask_deliveries",
	"ask_drafts",
	"builder_probes",
	"decisions",
	"doing_entries",
	"github_rate_limit_readings",
	"github_rate_limits",
	"global_chat_entries",
	"global_session",
	"image_builds",
	"notice_posts",
	"ntfy_sends",
	"plan_revisions",
	"post_merge_steps",
	"project_settings",
	"pull_request_drafts",
	"pull_request_files",
	"pull_request_merges",
	"requests",
	"run_attempts",
	"run_completions",
	"run_deliveries",
	"run_events",
	"run_streams",
	"runs",
	"sibling_branch_updates",
	"sibling_resolutions",
	"sibling_trial_merges",
	"subtask_wakes",
	"task_labels",
	"task_planning",
	"task_plans",
	"task_pull_requests",
	"task_relations",
	"tasks",
	"transcript_entries",
	"unfinished_check_runs",
	"web_push_sends",
	"worker_leases",
}

// workerUpdates are the columns the worker may update in each of
// workerTables; a table it never updates (decisions) has no entry. A
// run's name and creation time, and an action's identity (key, kind,
// target, value, its delivery), are fixed once inserted.
var workerUpdates = map[string]string{
	"requests": "outcome, executed",
	"runs": "family, project, request_key, inbox_id, identity, profile, config_version, state, " +
		"task_exists, generation, updated_at, task, task_uid, phase, observed_at, limit_restart",
	"actions": "state, attempts, next_attempt_at, lease_token, lease_owner, lease_until, last_error, finished_at, held_since",
	// A task's Doing state, which releases before the Doing routing went
	// wrote with every decision of it: kept while their pods may run.
	"doing_entries": "entry, in_doing, updated_at",
	// An ask's delivery is marked answered with its reply; the rest of
	// the row is fixed.
	"ask_deliveries": "answered_at",
	// An ask's draft is replaced by the text its turn streamed since;
	// its key, task and author are fixed.
	"ask_drafts": "body, updated_at",
	// The task sync rewrites a task row's fields, never its ids; the
	// owner's set-fix-suggestions command sets its fix-suggestions flag.
	// A runtime role clears the archive mark of a task, never sets it (only the retired import did, as the schema owner),
	// and fills its cores and memory choices while they are unset. The
	// owner's set-account command sets its account choice.
	// The sync and a create-task's stamp fill a description still unset;
	// the web role (webDescriptionColumns) and an ask's edit_description
	// through the worker's MCP server (EditTaskDescription) edit one. The owner's
	// delete command marks a row deleted. It sets a task's origin
	// from its label, never clears it. The owner's set-mode command sets
	// its mode and ops target, and the worker's start moves the tasks of
	// the retired label modes to them (MoveLabelledOpsTasks). An agent's
	// edit command (EditTask) writes its title, description, effort and
	// priority.
	"tasks": "project, title, status, mode, ops_target, agent, effort, flag_local, flag_manual_steps, flag_fix_suggestions, " +
		"flag_auto_merge, origin, cores, memory, account, archived_at, deleted_at, description, description_format, " +
		"description_edited_at, description_edited_by, priority, updated_at",
	// A merge binds a task's declared steps; their recipe, arguments and
	// position are fixed once declared.
	"post_merge_steps": "merge_sha, repository, pr_number, bound_at",
	// A notice's record follows its posts; its key is fixed.
	"notice_posts": "comment_id, attempted_at, updated_at",
	// A followed run's stream: its position, state, counts and lease,
	// and its run (each snapshot or run update replaces it); its run
	// name and task are fixed once claimed.
	"run_streams": "epoch, last_seq, run, source_dropped, ended, events, bytes, dropped, " +
		"lease_token, lease_owner, lease_until, updated_at",
	// An attempt's state is replaced by its latest; an event is fixed.
	"run_attempts": "body",
	// A pull request's files and state follow each fresh read; its
	// repository and number are fixed.
	"pull_request_files": "task_key, head_sha, files, state, updated_at",
	// A run's session file is replaced by its next upload; its run and
	// task are fixed once stored.
	"agent_sessions": "session_id, body, bytes, sha256, updated_at",
	// A draft record's time is renewed by each conversion attempt; its
	// pull request is fixed.
	"pull_request_drafts": "drafted_at",
	// A proposal is decided and linked once, or failed with why; its
	// parent, key, batch, title, blockers and standalone are fixed. Its mode is
	// rewritten once, with its state and decision, when the worker's
	// start retires the removed discuss mode (RetireDiscussRows).
	"agent_subtasks": "mode, state, subtask, decided_by, decided_at, failure",
	// A wake gains members and requests while pending (the backstop
	// marks its tries), then fires or is cancelled; its parent is fixed.
	"subtask_wakes": "state, members, requests, results, updated_at, fired_at, tried_at",
	// A plan's head takes each revision's number, each keep for later,
	// then its approval once, and once applied the task's original idea;
	// its task is fixed. A plan revision has none: it is fixed once proposed.
	"task_plans": "latest, approved_revision, approved_by, approved_at, resolved, original_title, " +
		"original_description, original_format, applied_at, kept_revision, kept_by, kept_at, updated_at",
	// A task's planning takes each new request (plan-now) with its text,
	// where it stands, its hand-off to a plan run and the move its Session
	// sent; its task is fixed.
	"task_planning": "request, state, base_revision, reason, requested_at, updated_at, handed, run_name, text, " +
		"move_action",
	// A speculative resolution is settled once; its heads are fixed.
	"sibling_resolutions": "outcome, settled_at",
	// An ntfy send's reservation gets its outcome; its head and attempt
	// are fixed.
	"ntfy_sends": "outcome, updated_at",
	// A web push send's reservation gets its outcome; its notification,
	// subscription and attempt are fixed.
	"web_push_sends": "outcome, updated_at",
	// A rate limit's row is replaced by each newer reading of its
	// resource; the resource is fixed.
	"github_rate_limits": `"limit", remaining, used, resets_at, read_at`,
	// An image build's queue state, Task and outcome follow the
	// scheduler; its key, artifact, kind, requester, source and creation
	// time are fixed.
	"image_builds": "ref, branch, sha, state, not_before, started_at, finished_at, task_name, task_uid, " +
		"attempt, result, reason, first_seen_at, merged_ids, cancelled_by",
	// An alert cause's counts, pending events, queue and cooldown follow
	// the intake and the alert pass; its key and first sighting are
	// fixed. A firing's resolution is set once; a batch's task once,
	// in the transaction that inserts it, and its settlement once, by
	// the alert pass.
	"alert_causes": "alertname, severity, fire_count, fired_pending, last_fired_at, resolved_pending, " +
		"last_resolved_at, queued_at, dispatched_at, batch_id, updated_at",
	"alert_firings": "resolved_at",
	"alert_batches": "task_id, settled_at",
	// A builder's probe is replaced by its next; its platform is fixed.
	"builder_probes": "address, state, workers, error, checked_at, since",
	// The global Session's row: the worker records the Session it saw
	// running; the owner's choice is the web role's.
	"global_session": "running_template, running_revision, running_uid, running_at",
	// A lease changes hands or is renewed; its name is fixed.
	"worker_leases": "owner, token, lease_until",
	// A Gordon-only task's label changes only its creator, when a trusted
	// add takes over an untrusted label of its title.
	"task_labels": "created_by",
	// The worker seeds and reads project_settings; the receiver's /v2/
	// API edits them. The worker rewrites a default mode once, when its
	// start retires the removed discuss mode (RetireDiscussRows).
	"project_settings": "default_mode, updated_at",
	// task_pull_requests and
	// transcript_entries have none either: a link and an entry are fixed
	// once inserted (the worker's own transcript triggers insert too);
	// neither has run_events. run_deliveries has none: a delivery is
	// fixed once recorded, nor pull_request_merges: a merge commit is,
	// nor github_rate_limit_readings: a reading is.
}

// workerDeletes are the tables of workerTables the worker may delete
// from: a task relation removed upstream goes, so does a label taken off
// a Gordon-only task, and so do the declared
// post-merge steps a new declaration replaces, the run events past a
// stream's caps, the streams and the agent sessions past their
// retention, and a draft record once the pull request is merged or
// closed, or ready with the record older than the read's safety margin
// (or cleared by its mark-ready), and the rate limit readings past their
// retention, and the unfinished check runs a readiness read replaces or
// that went unread too long, and the resolved alert firings past their
// retention, and the probes of builders no longer configured, and an
// ask's draft once its reply is recorded or its ask or chat is
// dead-lettered; the rest is history.
var workerDeletes = []string{
	"agent_sessions",
	"alert_firings",
	"ask_deliveries",
	"ask_drafts",
	"builder_probes",
	"github_rate_limit_readings",
	"post_merge_steps",
	"pull_request_drafts",
	"run_attempts",
	"run_events",
	"run_streams",
	"task_labels",
	"task_relations",
	"unfinished_check_runs",
}

// attachmentTables are a task's attachments, as the schema owner;
// of the runtime roles, the web role reads them (webTables), the worker
// inserts the uploads it copies into a task's attachments
// (workerAttachmentTables), and the web role inserts uploads too, on an
// upload copy's columns only (webAttachmentInsert).
var attachmentTables = []string{
	"task_attachment_chunks",
	"task_attachments",
}

// uploadTables hold the files the owner attaches to a new task in the
// web app: the web role stores and reads them; the worker reads them and
// stores an agent's image (StoreTaskUpload, the MCP server's
// attach_image). No role updates or deletes them.
var uploadTables = []string{
	"upload_chunks",
	"uploads",
}

// workerAttachmentTables are the attachments the worker reads and
// inserts into: an upload copied into a task's attachments
// (store.CopyUploads), and another task's attachment copied into a new
// task's (store.CopyAttachments).
var workerAttachmentTables = []string{
	"task_attachment_chunks",
	"task_attachments",
}

// workerReadTables are the tables the worker only reads: the global
// settings (a create-task's auto-merge default, a run's cores and memory
// defaults, the accounts the owner turned off) and the status history
// the tasks' triggers write (the usage report).
var workerReadTables = []string{
	"global_settings",
	"task_status_changes",
}

// gordonTables are every table the schema has: a role's grants on them
// are revoked before its mode's are applied.
var gordonTables = append(append(append(append(append(append(append(append(append(slices.Clone(versionTables), "inbox"), workerTables...),
	webOwnTables...), tagTables...), attachmentTables...), uploadTables...), notificationTables...),
	workerReadTables...), pageViewTables...)

// versionTables are the migration tracks' version tables: every role
// reads them (readiness, the /v2/ health endpoint).
var versionTables = []string{trackV1.table, trackV2.table}

// workerInboxInsert are the inbox columns a synthetic delivery sets.
const workerInboxInsert = "source, delivery_key, request_key, kind, scope, headers, body"

// Row policies on the inbox: every role may use any row (the column
// grants decide what), except that the web role may insert only the web
// app's commands (webInsertCondition) and the worker only synthetic
// task, GitHub, command and Alertmanager deliveries (the requeues, the
// reconciliations, Gordon's own start commands and alert batches) and the agent
// commands and asks' image-build requests its MCP server accepts, which
// a column grant cannot express.
const (
	inboxAnyRowPolicy  = "gordon_any_row"
	workerInsertPolicy = "gordon_worker_synthetic_only"
)

// workerInsertCondition is the worker's insert check: a synthetic row
// that is no agent's (an alert pass's batch among them), an agent's
// command row that is not synthetic, nor an ask's, and carries one of
// event.AgentCommands or event.AgentSharedCommands on a task or, under
// an agent's key, one of event.AgentProjectCommands on a project; an
// ask's row (askInsertCondition); or an ask's image-build request
// (askImageBuildInsertCondition).
var (
	workerInsertCondition = "(source IN ('" + string(event.SourceTask) + "', '" + string(event.SourceGitHub) +
		"', '" + string(event.SourceCommand) + "', '" + string(event.SourceAlertmanager) + "') AND headers ? '" + SyntheticHeader + "' AND NOT headers ? '" +
		event.AgentCommandHeader + "') OR (source = '" + string(event.SourceCommand) + "' AND headers ? '" +
		event.AgentCommandHeader + "' AND NOT headers ? '" + SyntheticHeader + "' AND NOT headers ? '" +
		event.AskCommandHeader + "' AND ((kind = '" +
		string(event.CommandTask) + "' AND " + webBody + " ->> 'command' IN (" + sqlList(agentCommandNames()) +
		")) OR (kind = '" + string(event.CommandProject) + "' AND delivery_key LIKE 'command/project/%/" +
		event.AgentKeyPrefix + "%' AND " + webBody + " ->> 'command' IN (" +
		sqlList(commandNames(event.AgentProjectCommands)) + ")))) OR (" + askInsertCondition + ") OR (" +
		askImageBuildInsertCondition + ")"

	// askImageBuildInsertCondition admits the image-build request an ask
	// Session sends for the asked project's own image
	// (store.AskImageBuild): an image-build row keyed by its body's
	// digest, marked with the ask image build header, neither synthetic
	// nor an agent command's. The receiver stores the signed requests,
	// never this header.
	askImageBuildInsertCondition = "source = '" + string(event.SourceImageBuild) + "' AND headers ? '" +
		event.AskImageBuildHeader + "' AND NOT headers ? '" + SyntheticHeader + "' AND NOT headers ? '" +
		event.AgentCommandHeader + "' AND delivery_key LIKE '" + string(event.SourceImageBuild) + "/body/%'"

	// askInsertCondition admits the owner's command an ask Session sends
	// (store.AskOwnerCommand): a command row with the agent and the ask
	// command headers, not synthetic, on a task, under a key starting
	// event.AskKeyPrefix, without a chain, carrying one of
	// event.AskOwnerCommands. No reviewer's or triage's row is an ask's,
	// nor a run's but its start_task: none carries its header or key. A
	// workstation agent's lifecycle command and a run's start_task are
	// stored as an ask's row, its agent the identity or the run's task's.
	askInsertCondition = "source = '" + string(event.SourceCommand) + "' AND headers ? '" + event.AgentCommandHeader +
		"' AND headers ? '" + event.AskCommandHeader + "' AND NOT headers ? '" + SyntheticHeader +
		"' AND NOT " + webBody + " ? 'chain' AND kind = '" + string(event.CommandTask) +
		"' AND delivery_key LIKE 'command/task/%/" + escapeLike(event.AskKeyPrefix) + "%' AND " + webBody +
		" ->> 'command' IN (" + sqlList(commandNames(event.AskOwnerCommands)) + ")"
)

// agentCommandNames are event.AgentCommands and event.AgentSharedCommands
// as text: the only commands an agent's row on a task may carry, so no
// agent row is ever the owner's go on its own proposals
// (event.OwnerSubtaskCommands), but an ask's for the owner
// (askInsertCondition).
func agentCommandNames() []string { return commandNames(agentTaskCommands()) }

// agentTaskCommands are the commands an agent's row on a task may carry.
func agentTaskCommands() []event.CommandName { return event.AgentTaskCommands() }

// commandNames are names as text.
func commandNames(names []event.CommandName) []string {
	out := make([]string, len(names))
	for i, c := range names {
		out[i] = string(c)
	}
	return out
}

// inboxPolicies (re)creates the inbox's row policies: the permissive one
// for every role (a table owner, the migrator, bypasses them anyway) and
// the restrictive insert checks, each for the roles it covers (none when
// empty): workers for workerInsertCondition, web roles for
// webInsertCondition; and the web roles' read filter, webReadCondition.
func inboxPolicies(workers, webs []string) []string {
	stmts := []string{
		"ALTER TABLE inbox ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS " + inboxAnyRowPolicy + " ON inbox",
		"CREATE POLICY " + inboxAnyRowPolicy + " ON inbox USING (true) WITH CHECK (true)",
	}
	stmts = append(stmts, insertPolicy(workerInsertPolicy, workerInsertCondition, workers)...)
	stmts = append(stmts, insertPolicy(webInsertPolicy, webInsertCondition, webs)...)
	return append(stmts, readPolicy(webReadPolicy, webReadCondition, webs)...)
}

// insertPolicy (re)creates the restrictive insert policy name checking
// condition for roles; without roles it only drops it.
func insertPolicy(name, condition string, roles []string) []string {
	return restrictivePolicy(name, "INSERT", "WITH CHECK", condition, roles)
}

// readPolicy (re)creates the restrictive select policy name showing
// roles only the rows condition holds for; without roles it only drops
// it.
func readPolicy(name, condition string, roles []string) []string {
	return restrictivePolicy(name, "SELECT", "USING", condition, roles)
}

// restrictivePolicy (re)creates the restrictive policy name on the
// inbox, for command (INSERT, SELECT), whose clause (WITH CHECK, USING)
// is condition, for roles; without roles it only drops it.
func restrictivePolicy(name, command, clause, condition string, roles []string) []string {
	stmts := []string{"DROP POLICY IF EXISTS " + name + " ON inbox"}
	if len(roles) == 0 {
		return stmts
	}
	quoted := make([]string, len(roles))
	for i, r := range roles {
		quoted[i] = pgx.Identifier{r}.Sanitize()
	}
	return append(stmts, "CREATE POLICY "+name+" ON inbox AS RESTRICTIVE FOR "+command+" TO "+
		strings.Join(quoted, ", ")+" "+clause+" ("+condition+")")
}

// coveredRoles are the roles an insert policy covers after a Grant:
// every role it covered (a former worker or web role keeps its INSERT
// grant until it is granted another mode), plus own (the Grant's role of
// the policy's mode, none when ""), minus the Grant's roles of the other
// modes (a role reused as the receiver must insert webhooks, and a role
// under both policies could insert nothing). A Grant without the
// policy's role thus never lifts the check from a former one.
func coveredRoles(current []string, own string, others ...string) []string {
	out := slices.DeleteFunc(slices.Clone(current), func(role string) bool {
		return role == own || slices.Contains(others, role)
	})
	if own != "" {
		out = append(out, own)
	}
	slices.Sort(out)
	return out
}

// policyRoles reads the roles the insert policy name covers now (none
// before it exists).
func policyRoles(ctx context.Context, tx pgx.Tx, name string) ([]string, error) {
	var roles []string
	err := tx.QueryRow(ctx, `SELECT roles::text[] FROM pg_policies
		WHERE schemaname = current_schema() AND tablename = 'inbox' AND policyname = $1`,
		name).Scan(&roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return roles, err
}

// workerInboxColumns are the inbox columns the worker may update.
const workerInboxColumns = "state, attempts, next_attempt_at, lease_token, lease_owner, lease_until, " +
	"last_error, finished_at, body"

// ErrSameRole refuses one login for two modes: it would hold the union
// of their rights, so the receiver could read bodies and the outbox, or
// the web mode write.
var ErrSameRole = errors.New("receiver, worker and web roles must differ")

// receiverSettingsColumns are the project_settings columns the receiver's
// /v2/ API may update: a project's defaults and who edited them, never
// its name.
const receiverSettingsColumns = "color, default_agent, default_mode, default_effort, reviewers, concurrency_slots, " +
	"fix_suggestions, auto_merge, chat_agent, plan_agent, updated_at, updated_by"

// globalSettingsUpdate are the global_settings columns the receiver's
// /v2/ API and the web role's settings page may update: the settings and
// who edited them, never the row's id.
const globalSettingsUpdate = "auto_merge, accounts, default_agent, chat_agent, plan_agent, updated_at, updated_by"

// webResourceDefaultColumns are the project_settings and global_settings
// columns only the web role's settings page updates: the cores and
// memory defaults, choices the web app's dispatch configuration lists
// and the receiver does not read.
const webResourceDefaultColumns = "default_cores, default_memory"

// receiverTaskColumns are the tasks columns the receiver's /v2/ API reads:
// the ids a transcript or a command resolves, and the fields a status
// read answers.
const receiverTaskColumns = "id, project, title, status, mode, agent, effort, flag_local, origin, " +
	"flag_manual_steps, flag_fix_suggestions"

// receiverColumns are the inbox columns the receiver writes: the verified
// delivery, never its queue bookkeeping (state, attempts, lease).
const receiverColumns = "source, delivery_key, request_key, kind, scope, headers, body, body_digest"

// Grant gives each role exactly what its mode needs. The receiver may
// insert a delivery's own columns, read the new row's id (RETURNING) and
// the delivery keys, read both tracks' schema versions (readiness,
// /v2/health), read and edit project settings (/v2/), and read a task's
// ids, its transcript and its plan (/v2/), nothing else:
// it cannot read a stored body, a decision or the outbox. The web role
// reads the tasks, their relations, pull requests, transcripts, runs and
// run streams (webTables, webRunColumns), the accounts' limit stops and
// how a task's run ended (webCompletionColumns), edits a project's settings as
// the receiver does (receiverSettingsColumns), edits a task's
// description (webDescriptionColumns), title (webTitleColumns) and
// priority (webPriorityColumns),
// sets the owner's project
// marks (project_marks) and stores only the web app's commands
// (webGrants). GRANT is
// idempotent, so every migrate run re-applies it; a new table or a new
// receiver column is granted only once it is added to workerTables or
// receiverColumns. Each role first loses every right on the schema's
// tables (column rights included), so a role reused for another mode
// keeps nothing from the one it had.
func (s *Store) Grant(ctx context.Context, r Roles) error {
	if shared(r.Receiver, r.Worker) || shared(r.Receiver, r.Web) || shared(r.Worker, r.Web) {
		return ErrSameRole
	}
	if r.Receiver == "" && r.Worker == "" && r.Web == "" {
		return nil
	}
	var schema string
	if err := s.pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		return err
	}
	usage := "GRANT USAGE ON SCHEMA " + pgx.Identifier{schema}.Sanitize() + " TO "
	revoke := "REVOKE ALL ON " + strings.Join(gordonTables, ", ") + " FROM "
	stmts := append(functionRevokes(r), receiverGrants(r.Receiver, revoke, usage)...)
	stmts = append(stmts, workerGrants(r.Worker, revoke, usage)...)
	stmts = append(stmts, webGrants(r.Web, revoke, usage)...)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Serialize with other Grants (and migrators): the policies are
		// rebuilt from the roles read here, so a concurrent Grant reading
		// the same old set would drop the other's worker from it.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLockKey); err != nil {
			return fmt.Errorf("grant lock: %w", err)
		}
		workers, err := policyRoles(ctx, tx, workerInsertPolicy)
		if err != nil {
			return err
		}
		webs, err := policyRoles(ctx, tx, webInsertPolicy)
		if err != nil {
			return err
		}
		workers = coveredRoles(workers, r.Worker, r.Receiver, r.Web)
		webs = coveredRoles(webs, r.Web, r.Receiver, r.Worker)
		for _, q := range append(stmts, inboxPolicies(workers, webs)...) {
			if _, err := tx.Exec(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	})
}

// functionRevokes take from every role of r the function rights a role
// may hold (the web role's projectChatFunction, the worker's
// askAnswerFunction), before the grants give them back: a role reused
// for another mode keeps none.
func functionRevokes(r Roles) []string {
	var out []string
	for _, name := range []string{r.Receiver, r.Worker, r.Web} {
		if name == "" {
			continue
		}
		for _, fn := range []string{askAnswerFunction, projectChatFunction} {
			out = append(out, "REVOKE EXECUTE ON FUNCTION "+fn+" FROM "+pgx.Identifier{name}.Sanitize())
		}
	}
	return out
}

// receiverGrants are the statements granting name (none when "") the
// receiver's rights, after revoking every other.
func receiverGrants(name, revoke, usage string) []string {
	if name == "" {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	return []string{
		revoke + role,
		usage + role,
		"GRANT SELECT ON " + strings.Join(versionTables, ", ") + " TO " + role,
		"GRANT INSERT (" + receiverColumns + ") ON inbox TO " + role,
		"GRANT SELECT (id, delivery_key) ON inbox TO " + role,
		"GRANT SELECT, UPDATE (" + receiverSettingsColumns + ") ON project_settings TO " + role,
		"GRANT SELECT, UPDATE (" + globalSettingsUpdate + ") ON global_settings TO " + role,
		"GRANT SELECT (" + receiverTaskColumns + ") ON tasks TO " + role,
		"GRANT SELECT ON transcript_entries TO " + role,
		"GRANT SELECT ON global_chat_entries TO " + role,
		"GRANT SELECT ON " + strings.Join(planTables, ", ") + " TO " + role,
	}
}

// planTables are a task's plan (its revisions and its head) and its
// planning activity: the worker writes them (workerTables), the
// receiver's /v2/ API and the web role read them.
var planTables = []string{
	"plan_revisions",
	"task_planning",
	"task_plans",
}

// shared reports whether two role names are one login.
func shared(a, b string) bool { return a != "" && a == b }

// workerGrants are the statements granting name (none when "") the
// worker's rights, after revoking every other.
func workerGrants(name, revoke, usage string) []string {
	if name == "" {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	stmts := []string{revoke + role, usage + role,
		"GRANT SELECT ON " + strings.Join(versionTables, ", ") + " TO " + role,
		"GRANT SELECT, UPDATE (" + workerInboxColumns + ") ON inbox TO " + role,
		"GRANT INSERT (" + workerInboxInsert + ") ON inbox TO " + role,
		"GRANT SELECT, INSERT ON " + strings.Join(uploadTables, ", ") + " TO " + role,
		"GRANT SELECT ON " + strings.Join(workerReadTables, ", ") + " TO " + role,
		"GRANT SELECT (" + tagColumns + ") ON tags TO " + role,
		"GRANT SELECT (" + taskTagColumns + ") ON task_tags TO " + role,
		"GRANT SELECT, INSERT ON " + strings.Join(workerAttachmentTables, ", ") + " TO " + role,
		// An answer's notification (RecordAskReply).
		"GRANT EXECUTE ON FUNCTION " + askAnswerFunction + " TO " + role}
	stmts = append(stmts, workerPushGrants(role)...)
	stmts = append(stmts, workerPageViewGrants(role)...)
	for _, t := range workerTables {
		stmts = append(stmts, fmt.Sprintf("GRANT SELECT, INSERT ON %s TO %s", t, role))
		if cols, ok := workerUpdates[t]; ok {
			stmts = append(stmts, fmt.Sprintf("GRANT UPDATE (%s) ON %s TO %s", cols, t, role))
		}
		if slices.Contains(workerDeletes, t) {
			stmts = append(stmts, fmt.Sprintf("GRANT DELETE ON %s TO %s", t, role))
		}
	}
	return stmts
}

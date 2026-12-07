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

// webTables are the tables the web role reads whole (the web app's API,
// internal/store's web reads); it reads only webRunColumns of runs and
// writes nothing.
var webTables = []string{"tasks", "task_relations", "task_pull_requests", "transcript_entries",
	"run_streams", "run_attempts", "run_events"}

// webRunColumns are the runs columns the web role reads: a task's runs
// (identity holds the task id and the variant), never the built Task or
// the profile.
const webRunColumns = "name, family, identity, state, phase, generation, created_at, updated_at"

// workerTables are the tables the worker reads and inserts into; it
// deletes only from workerDeletes, and it never changes the schema. The
// inbox is the receiver's for webhooks: the worker inserts only its own synthetic
// deliveries (workerInboxInsert: requeues, reconciliation and its own
// start commands, never a body digest; a row policy refuses any row that
// is not a Vikunja, GitHub or command delivery with the synthetic
// header) and its MCP server's agent
// commands (a command row with the agent command header), and it updates only the queue
// bookkeeping and the body (pruning).
var workerTables = []string{"decisions", "requests", "runs", "actions", "run_completions", "doing_entries",
	"tasks", "task_relations", "project_settings", "task_pull_requests", "transcript_entries", "post_merge_steps",
	"notice_posts", "run_streams", "run_attempts", "run_events", "agent_sessions"}

// workerUpdates are the columns the worker may update in each of
// workerTables; a table it never updates (decisions) has no entry. A
// run's name and creation time, and an action's identity (key, kind,
// target, value, its delivery), are fixed once inserted.
var workerUpdates = map[string]string{
	"requests": "outcome, executed",
	"runs": "family, project, request_key, inbox_id, identity, profile, config_version, state, " +
		"task_exists, generation, updated_at, task, task_uid, phase, observed_at, limit_restart",
	"actions": "state, attempts, next_attempt_at, lease_token, lease_owner, lease_until, last_error, finished_at",
	// A task's Doing state changes with every decision of it.
	"doing_entries": "entry, in_doing, updated_at",
	// The task sync rewrites a task row's fields, never its ids.
	"tasks": "project, title, status, mode, agent, effort, flag_local, flag_manual_steps, updated_at",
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
	// A run's session file is replaced by its next upload; its run and
	// task are fixed once stored.
	"agent_sessions": "session_id, body, bytes, sha256, updated_at",
	// project_settings has no entry: the worker seeds and reads them, the
	// receiver's /v2/ API edits them. task_pull_requests and
	// transcript_entries have none either: a link and an entry are fixed
	// once inserted (the worker's own transcript triggers insert too);
	// neither has run_events.
}

// workerDeletes are the tables of workerTables the worker may delete
// from: a task relation removed upstream goes, and so do the declared
// post-merge steps a new declaration replaces, the run events past a
// stream's caps, the streams and the agent sessions past their
// retention; the rest is history.
var workerDeletes = []string{"task_relations", "post_merge_steps", "run_streams", "run_attempts", "run_events",
	"agent_sessions"}

// gordonTables are every table the schema has: a role's grants on them
// are revoked before its mode's are applied.
var gordonTables = append(append(slices.Clone(versionTables), "inbox"), workerTables...)

// versionTables are the migration tracks' version tables: every role
// reads them (readiness, the /v2/ health endpoint).
var versionTables = []string{trackV1.table, trackV2.table}

// workerInboxInsert are the inbox columns a synthetic delivery sets.
const workerInboxInsert = "source, delivery_key, request_key, kind, scope, headers, body"

// Row policies on the inbox: every role may use any row (the column
// grants decide what), except that the worker may insert only synthetic
// Vikunja, GitHub and command deliveries (the requeues, the
// reconciliations and Gordon's own start commands) and the agent
// commands its MCP server accepts, which a column grant cannot express.
const (
	inboxAnyRowPolicy     = "gordon_any_row"
	workerInsertPolicy    = "gordon_worker_synthetic_only"
	workerInsertCondition = "(source IN ('" + string(event.SourceVikunja) + "', '" + string(event.SourceGitHub) +
		"', '" + string(event.SourceCommand) + "') AND headers ? '" + SyntheticHeader + "') OR (source = '" +
		string(event.SourceCommand) + "' AND headers ? '" + event.AgentCommandHeader + "')"
)

// inboxPolicies (re)creates the inbox's row policies: the permissive one
// for every role (a table owner, the migrator, bypasses them anyway) and,
// for the restricted roles (none when empty), the restrictive insert check.
func inboxPolicies(restricted []string) []string {
	stmts := []string{
		"ALTER TABLE inbox ENABLE ROW LEVEL SECURITY",
		"DROP POLICY IF EXISTS " + inboxAnyRowPolicy + " ON inbox",
		"CREATE POLICY " + inboxAnyRowPolicy + " ON inbox USING (true) WITH CHECK (true)",
		"DROP POLICY IF EXISTS " + workerInsertPolicy + " ON inbox",
	}
	if len(restricted) == 0 {
		return stmts
	}
	roles := make([]string, len(restricted))
	for i, r := range restricted {
		roles[i] = pgx.Identifier{r}.Sanitize()
	}
	return append(stmts, "CREATE POLICY "+workerInsertPolicy+" ON inbox AS RESTRICTIVE FOR INSERT TO "+
		strings.Join(roles, ", ")+" WITH CHECK ("+workerInsertCondition+")")
}

// restrictedRoles are the roles the worker insert policy covers after r
// is granted: every role it covered (a former worker keeps its INSERT
// grant until it is granted another mode), plus r's worker, minus r's
// receiver (a role reused as the receiver must insert webhooks). A Grant
// without a worker role thus never lifts the check from a worker.
func restrictedRoles(current []string, r Roles) []string {
	out := slices.DeleteFunc(slices.Clone(current), func(role string) bool {
		return role == r.Receiver || role == r.Worker
	})
	if r.Worker != "" {
		out = append(out, r.Worker)
	}
	slices.Sort(out)
	return out
}

// policyRoles reads the roles the worker insert policy covers now (none
// before it exists).
func policyRoles(ctx context.Context, tx pgx.Tx) ([]string, error) {
	var roles []string
	err := tx.QueryRow(ctx, `SELECT roles::text[] FROM pg_policies
		WHERE schemaname = current_schema() AND tablename = 'inbox' AND policyname = $1`,
		workerInsertPolicy).Scan(&roles)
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
const receiverSettingsColumns = "default_agent, default_mode, default_effort, reviewers, concurrency_slots, " +
	"updated_at, updated_by"

// receiverTaskColumns are the tasks columns the receiver's /v2/ API reads:
// the ids a transcript or a command resolves, and the fields a status
// read answers.
const receiverTaskColumns = "id, vikunja_id, project, title, status, mode, agent, effort, flag_local, flag_manual_steps"

// receiverColumns are the inbox columns the receiver writes: the verified
// delivery, never its queue bookkeeping (state, attempts, lease).
const receiverColumns = "source, delivery_key, request_key, kind, scope, headers, body, body_digest"

// Grant gives each role exactly what its mode needs. The receiver may
// insert a delivery's own columns, read the new row's id (RETURNING) and
// the delivery keys, read both tracks' schema versions (readiness,
// /v2/health), read and edit project settings (/v2/), and read a task's
// ids and its transcript (/v2/), nothing else:
// it cannot read a stored body, a decision or the outbox. The web role
// only reads the tasks, their relations, pull requests, transcripts,
// runs and run streams (webTables, webRunColumns). GRANT is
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
	stmts := append(receiverGrants(r.Receiver, revoke, usage), workerGrants(r.Worker, revoke, usage)...)
	stmts = append(stmts, webGrants(r.Web, revoke, usage)...)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Serialize with other Grants (and migrators): the policy is
		// rebuilt from the roles read here, so a concurrent Grant reading
		// the same old set would drop the other's worker from it.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLockKey); err != nil {
			return fmt.Errorf("grant lock: %w", err)
		}
		current, err := policyRoles(ctx, tx)
		if err != nil {
			return err
		}
		for _, q := range append(stmts, inboxPolicies(restrictedRoles(current, r))...) {
			if _, err := tx.Exec(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	})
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
		"GRANT SELECT (" + receiverTaskColumns + ") ON tasks TO " + role,
		"GRANT SELECT ON transcript_entries TO " + role,
	}
}

// shared reports whether two role names are one login.
func shared(a, b string) bool { return a != "" && a == b }

// webGrants are the statements granting name (none when "") the web
// role's rights, after revoking every other: reads only.
func webGrants(name, revoke, usage string) []string {
	if name == "" {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	return []string{revoke + role, usage + role,
		"GRANT SELECT ON " + strings.Join(versionTables, ", ") + " TO " + role,
		"GRANT SELECT ON " + strings.Join(webTables, ", ") + " TO " + role,
		"GRANT SELECT (" + webRunColumns + ") ON runs TO " + role,
	}
}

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
		"GRANT INSERT (" + workerInboxInsert + ") ON inbox TO " + role}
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

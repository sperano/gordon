package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// The migrations that rename the vikunja/* targets to the task
// provider's: v1 (actions, notice_posts) and v2 (transcript_entries).
const (
	taskProviderMigration           = "202612170230_task_provider.sql"
	taskProviderTranscriptMigration = "202612170230_task_provider_transcript.sql"
)

// oldWorkerRefusal is the trigger's refusal of a dead-letter by a
// worker that parses only the vikunja/* targets.
const oldWorkerRefusal = "left to a worker that parses the task provider's targets"

// providerAction is what the migration may rewrite of an action.
type providerAction struct{ key, target, after string }

// TestTaskProviderMigration: every action target of the vikunja/* form
// takes the task provider's, its key and the after_key naming it with
// it, finished rows included; other providers' actions are untouched.
// notice_posts follows. A row of the old form inserted afterwards (by a
// worker of the previous release) is stored renamed.
func TestTaskProviderMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateBefore(ctx, taskProviderMigration); err != nil {
		t.Fatal(err)
	}
	inbox := seedOldInbox(t, dbURL, "vikunja/task.updated/7/done", "vikunja/task.updated", "done")
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, after_key, family, state) VALUES
		($1, 'post-notice:vikunja/task/7:ready', 'post-notice', 'vikunja/task/7', '', 'task-chain', 'done'),
		($1, 'mark-done:vikunja/task/7', 'mark-done', 'vikunja/task/7', 'post-notice:vikunja/task/7:ready',
			'task-chain', 'pending'),
		($1, 'create-push-task:vikunja/project/3:rule:abc', 'create-push-task', 'vikunja/project/3', '',
			'push-task', 'pending'),
		($1, 'react:vikunja/comment/9:eyes', 'react', 'vikunja/comment/9', '', 'task-implement', 'failed'),
		($1, 'submit-task:kelos/ns/vikunja-x-7', 'submit-task', 'kelos/ns/vikunja-x-7', '', 'task-implement',
			'pending'),
		($1, 'add-label:github/sperano/gordon/pull/4:x', 'add-label', 'github/sperano/gordon/pull/4',
			'submit-task:kelos/ns/vikunja-x-7', 'pr-followup', 'pending')`, inbox)
	storetest.Exec(t, dbURL, `INSERT INTO notice_posts (key, target, comment_id) VALUES
		('post-notice:vikunja/task/7:ready', 'vikunja/task/7', 11),
		('post-notice:github/sperano/gordon/pull/4:x', 'github/sperano/gordon/pull/4', 12)`)

	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	want := []providerAction{
		{"post-notice:task/7:ready", "task/7", ""},
		{"mark-done:task/7", "task/7", "post-notice:task/7:ready"},
		{"create-push-task:task/project/3:rule:abc", "task/project/3", ""},
		{"react:task/comment/9:eyes", "task/comment/9", ""},
		{"submit-task:kelos/ns/vikunja-x-7", "kelos/ns/vikunja-x-7", ""},
		{"add-label:github/sperano/gordon/pull/4:x", "github/sperano/gordon/pull/4", "submit-task:kelos/ns/vikunja-x-7"},
	}
	assertProviderActions(t, dbURL, inbox, want)
	assertNoticePosts(t, dbURL, []string{"post-notice:github/sperano/gordon/pull/4:x|github/sperano/gordon/pull/4|12",
		"post-notice:task/7:ready|task/7|11"})

	// A worker of the previous release writes the old form.
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, after_key, family) VALUES
		($1, 'add-label:vikunja/task/8:x', 'add-label', 'vikunja/task/8', 'mark-done:vikunja/task/7', 'task-chain'),
		($1, 'add-label:github/sperano/gordon/pull/5:x', 'add-label', 'github/sperano/gordon/pull/5',
			'post-notice:vikunja/project/3:y', 'pr-followup')`, inbox)
	storetest.Exec(t, dbURL, `INSERT INTO notice_posts (key, target) VALUES
		('post-notice:vikunja/task/8:x', 'vikunja/task/8')`)
	want = append(want, providerAction{"add-label:task/8:x", "task/8", "mark-done:task/7"},
		providerAction{"add-label:github/sperano/gordon/pull/5:x", "github/sperano/gordon/pull/5",
			"post-notice:task/project/3:y"})
	assertProviderActions(t, dbURL, inbox, want)
	assertNoticePosts(t, dbURL, []string{"post-notice:github/sperano/gordon/pull/4:x|github/sperano/gordon/pull/4|12",
		"post-notice:task/7:ready|task/7|11", "post-notice:task/8:x|task/8|0"})
}

func assertProviderActions(t *testing.T, dbURL string, inbox int64, want []providerAction) {
	t.Helper()
	conn := connect(t, dbURL)
	rows, err := conn.Query(ctx, `SELECT key, target, after_key FROM actions WHERE inbox_id = $1 ORDER BY id`, inbox)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (providerAction, error) {
		var a providerAction
		return a, r.Scan(&a.key, &a.target, &a.after)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("actions %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("action %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func assertNoticePosts(t *testing.T, dbURL string, want []string) {
	t.Helper()
	conn := connect(t, dbURL)
	rows, err := conn.Query(ctx, `SELECT key || '|' || target || '|' || coalesce(comment_id, 0)
		FROM notice_posts ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notice posts %q, want %q", got, want)
	}
}

// TestTaskProviderTranscriptMigration: a notice entry keyed by its
// action of the vikunja/* form takes the task provider's key; a
// comment's or another entry's key is kept. One of the old form
// inserted afterwards is stored renamed.
func TestTaskProviderTranscriptMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, taskProviderTranscriptMigration); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, vikunja_id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES (7, 7, 'gordon', 'T', 'backlog', 'do')`)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, key) VALUES
		(7, 'gordon', 'notice', 'post-notice:vikunja/task/7:ready'),
		(7, 'gordon', 'notice', 'post-notice:vikunja/project/3:x'),
		(7, 'vikunja', 'owner_message', 'vikunja/comment/1'),
		(7, 'gordon', 'notice', 'post-notice:github/sperano/gordon/pull/4:x')`)

	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, key) VALUES
		(7, 'gordon', 'notice', 'post-notice:vikunja/task/7:later')`)

	conn := connect(t, dbURL)
	rows, err := conn.Query(ctx, `SELECT key FROM transcript_entries WHERE vikunja_id = 7 ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"post-notice:task/7:ready", "post-notice:task/project/3:x", "vikunja/comment/1",
		"post-notice:github/sperano/gordon/pull/4:x", "post-notice:task/7:later"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("transcript keys %q, want %q", got, want)
	}
}

// TestOldWorkerDeadLetterRefused: a worker of the previous release
// dead-letters a cancel-run, retract-run, set-fix-suggestions or
// set-resources action on task/<id> because it parses only the old form:
// that update is refused, so the action stays running for its lease to
// expire. Any other failure of the action, the current release's own
// refusal, the same message on a target that is no task's and on another
// kind are recorded.
func TestOldWorkerDeadLetterRefused(t *testing.T) {
	_, dbURL := storetest.Open(t)
	inbox := seedOldInbox(t, dbURL, "vikunja/task.updated/7/done", "vikunja/task.updated", "done")
	refused := map[string]string{
		"cancel-run":          "permanent: not a run cancellation: cancel-run task/7",
		"retract-run":         "permanent: not a retraction: retract-run task/7",
		"set-fix-suggestions": `permanent: not a fix-suggestions set: set-fix-suggestions task/7 "on"`,
		"set-resources":       `permanent: not a resources set: set-resources task/7 "{}"`,
	}
	for kind, msg := range refused {
		id := runningAction(t, dbURL, inbox, kind, "task/7")
		err := failAction(t, dbURL, id, msg)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != pgRaiseException || !strings.Contains(pgErr.Message, oldWorkerRefusal) {
			t.Errorf("%s: dead-letter %v; want the trigger's refusal", kind, err)
		}
		if state, _, _ := actionState(t, dbURL, id); state != "running" {
			t.Errorf("%s: state %q, want running", kind, state)
		}
	}
	recorded := map[string][3]string{
		"other failure":    {"cancel-run", "task/7", "permanent: cancel-run: boom"},
		"project target":   {"cancel-run", "task/project/7", "permanent: not a run cancellation: cancel-run task/project/7"},
		"another provider": {"cancel-run", "kelos/ns/n", "permanent: not a run cancellation: cancel-run kelos/ns/n"},
		"another kind":     {"mark-done", "task/7", "permanent: not a run cancellation: mark-done task/7"},
		"current release": {"set-fix-suggestions", "task/7",
			`permanent: malformed fix-suggestions set: set-fix-suggestions task/7 "maybe"`},
	}
	for name, c := range recorded {
		id := runningAction(t, dbURL, inbox, c[0], c[1])
		if err := failAction(t, dbURL, id, c[2]); err != nil {
			t.Errorf("%s: dead-letter %v", name, err)
		}
		if state, _, _ := actionState(t, dbURL, id); state != "failed" {
			t.Errorf("%s: state %q, want failed", name, state)
		}
	}
}

// runningAction stores an action of kind on target claimed by a worker.
func runningAction(t *testing.T, dbURL string, inbox int64, kind, target string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state, lease_token,
		lease_owner, lease_until) VALUES ($1, $2 || ':' || $3 || ':' || gen_random_uuid(), $2, $3, 'task-implement',
		'running', gen_random_uuid(), 'old', now() + interval '1 minute') RETURNING id`,
		[]any{inbox, kind, target}, &id)
	return id
}

// failAction dead-letters the action as store.Store.ActionFailed does.
func failAction(t *testing.T, dbURL string, id int64, msg string) error {
	t.Helper()
	_, err := connect(t, dbURL).Exec(ctx, `UPDATE actions SET state = 'failed', finished_at = now(), last_error = $2,
		lease_token = NULL, lease_owner = NULL, lease_until = NULL WHERE id = $1 AND state = 'running'`, id, msg)
	return err
}

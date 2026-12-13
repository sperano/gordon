package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The Vikunja import's writes and reads (gordon import-vikunja, as the
// schema owner): one transaction per task, under the task sync's lock, so
// a task is imported whole or not at all and the sync never interleaves.

// importSetting marks the import's transactions: the subtask link and
// status triggers record no event for the relations it writes and the
// subtasks it closes (migration v2 0013).
const importSetting = "gordon.import"

// ImportedTask is what the import writes of one Vikunja task.
type ImportedTask struct {
	// Row is the task's typed row, derived as the task sync derives it;
	// its Status is a new row's (an existing row keeps its own).
	Row TaskRow
	// Relations are the task's, by Vikunja ids, as SyncTasks takes them:
	// the whole set touching the task (one naming a task without a row
	// is skipped).
	Relations []TaskRelation
	// Close, done or won't do, closes the row when it is open (as the
	// task sync closes a task done in Vikunja); "" for an open task.
	Close TaskStatus
	// Archived makes the task read-only (keeping when it was first
	// archived); false unarchives it. A task not archived yet is not
	// archived while something holds it (ArchiveHold, a hold Vikunja
	// shows such as an open pull request's label, or a run, or its row
	// at work: ImportResult.ArchiveHeld), nor once the owner unarchived
	// it.
	Archived    bool
	ArchiveHold string
	Description string
	// CreatedAt is when Vikunja created it; zero keeps the row's.
	CreatedAt time.Time
	// ProjectID is its Vikunja project; Snapshot the task object as
	// Vikunja answered it.
	ProjectID int64
	Snapshot  json.RawMessage
	// Entries are its task_created entry and comments, oldest first.
	Entries []ImportedEntry
}

// ImportedEntry is a transcript entry the import records at At.
// KeepBody leaves a recorded entry's body as it is (a task's creation
// keeps the description it was created with; the row holds the current
// one).
type ImportedEntry struct {
	TranscriptEntry
	At       time.Time
	KeepBody bool
	// Updated is when Vikunja last saw the comment changed (zero: not
	// known), kept as source_updated_at.
	Updated time.Time
}

// ImportResult is what ImportTask changed.
type ImportResult struct {
	ID             int64
	NewTask        bool
	EntriesAdded   int
	EntriesUpdated int
	// ArchiveHeld is what kept a task to archive live, "" for none.
	ArchiveHeld string
}

// ImportTask writes t in one transaction holding the task sync's lock:
// the row (inserted, or updated as the sync would), its relations, its
// closing, archive mark, description and creation time, the import's
// record of it, and its transcript entries. An entry whose key is
// recorded keeps its place and gets t's body when it differs (a comment
// edited in Vikunja since); a new one is historical when it is older
// than every entry recorded as it happened.
func (s *Store) ImportTask(ctx context.Context, t ImportedTask) (ImportResult, error) {
	var res ImportResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = importTask(ctx, tx, t)
		return err
	})
	return res, err
}

func importTask(ctx context.Context, tx pgx.Tx, t ImportedTask) (ImportResult, error) {
	var res ImportResult
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", taskSyncLock); err != nil {
		return res, fmt.Errorf("task sync lock: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config($1, 'on', true)", importSetting); err != nil {
		return res, err
	}
	var archivedAt *time.Time
	err := tx.QueryRow(ctx, `SELECT archived_at FROM tasks WHERE vikunja_id = $1 FOR UPDATE`, t.Row.VikunjaID).
		Scan(&archivedAt)
	res.NewTask = errors.Is(err, pgx.ErrNoRows)
	if err != nil && !res.NewTask {
		return res, err
	}
	// Before the row is closed: its status says whether it is at work.
	if t.Archived, res.ArchiveHeld, err = archiveVerdict(ctx, tx, t, archivedAt); err != nil {
		return res, fmt.Errorf("archive hold: %w", err)
	}
	if _, err := upsertTasks(ctx, tx, []TaskRow{t.Row}); err != nil {
		return res, fmt.Errorf("upserting task: %w", err)
	}
	if err := replaceRelations(ctx, tx, []TaskRow{t.Row}, t.Relations); err != nil {
		return res, fmt.Errorf("replacing relations: %w", err)
	}
	if res.ID, err = importFields(ctx, tx, t, archivedAt); err != nil {
		return res, fmt.Errorf("task fields: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (vikunja_id) DO UPDATE SET task_id = $2, vikunja_project_id = $3, snapshot = $4,
			imported_at = now()`, t.Row.VikunjaID, res.ID, t.ProjectID, t.Snapshot); err != nil {
		return res, fmt.Errorf("import record: %w", err)
	}
	if err := importLabels(ctx, tx, res.ID, t.Snapshot); err != nil {
		return res, fmt.Errorf("labels: %w", err)
	}
	res.EntriesAdded, res.EntriesUpdated, err = importEntries(ctx, tx, t.Row.VikunjaID, t.Entries)
	return res, err
}

// importLabels copies the snapshot's labels into task_labels for the task
// of Gordon id id while it has none, as the migration
// 202612130424_imported_task_labels.sql did for the tasks imported
// before it: Gordon reads a task's labels there alone, and owns them once
// it has any (a later import changes none). A title Vikunja carried twice
// keeps the label created first.
func importLabels(ctx context.Context, tx pgx.Tx, id int64, snapshot json.RawMessage) error {
	_, err := tx.Exec(ctx, `INSERT INTO task_labels (task_id, title, created_by)
		SELECT DISTINCT ON (l.value->>'title')
			$1, l.value->>'title', coalesce(l.value->'created_by'->>'username', '')
		FROM jsonb_array_elements(CASE WHEN jsonb_typeof($2::jsonb->'labels') = 'array'
			THEN $2::jsonb->'labels' ELSE '[]'::jsonb END) l
		WHERE coalesce(l.value->>'title', '') <> ''
			AND NOT EXISTS (SELECT 1 FROM task_labels o WHERE o.task_id = $1)
		ORDER BY l.value->>'title', (l.value->>'id')::bigint NULLS LAST
		ON CONFLICT (task_id, title) DO NOTHING`, id, string(snapshot))
	return err
}

// importFields closes the row when t closes it, then sets its archive
// mark (archivedAt kept when it was archived already), description (but
// one edited in Gordon, which it keeps) and creation time, and returns
// its Gordon id.
func importFields(ctx context.Context, tx pgx.Tx, t ImportedTask, archivedAt *time.Time) (int64, error) {
	if t.Close != "" {
		if _, err := tx.Exec(ctx, `UPDATE tasks SET status = $2, updated_at = now()
			WHERE vikunja_id = $1 AND status <> ALL($3)`, t.Row.VikunjaID, string(t.Close), closedStatuses); err != nil {
			return 0, err
		}
	}
	var created *time.Time
	if !t.CreatedAt.IsZero() {
		created = &t.CreatedAt
	}
	var id int64
	err := tx.QueryRow(ctx, `UPDATE tasks SET
			archived_at = CASE WHEN $2 THEN coalesce($3, now()) END,
			description = CASE WHEN description_format = $6 THEN description ELSE $4 END,
			created_at = coalesce($5, created_at)
		WHERE vikunja_id = $1 RETURNING id`,
		t.Row.VikunjaID, t.Archived, archivedAt, t.Description, created, string(FormatMarkdown)).Scan(&id)
	return id, err
}

// importEntries records entries on task's transcript under its
// transcript lock: added, and updated (a recorded Vikunja entry whose body
// or edit time differs).
func importEntries(ctx context.Context, tx pgx.Tx, task int64, entries []ImportedEntry) (added, updated int, err error) {
	if len(entries) == 0 {
		return 0, 0, nil
	}
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, task); err != nil {
		return 0, 0, err
	}
	for _, ie := range entries {
		e := withoutNUL(ie.TranscriptEntry)
		updatedAt := optionalTime(ie.Updated)
		tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries
				(vikunja_id, at, source, kind, author, detail, ref, body, key, historical, source_updated_at)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, NOT EXISTS (SELECT 1 FROM transcript_entries l
				WHERE l.vikunja_id = $1 AND NOT l.historical AND l.at <= $2), $10
			ON CONFLICT (key) DO NOTHING`,
			task, ie.At, string(e.Source), string(e.Kind), e.Author, e.Detail, e.Ref, e.Body, e.Key, updatedAt)
		if err != nil {
			return added, updated, fmt.Errorf("entry %s: %w", e.Key, err)
		}
		if tag.RowsAffected() == 1 {
			added++
			continue
		}
		if ie.KeepBody {
			continue
		}
		tag, err = tx.Exec(ctx, `UPDATE transcript_entries SET body = $3, source_updated_at = $5
			WHERE key = $1 AND vikunja_id = $2 AND source = $4
				AND (body <> $3 OR source_updated_at IS DISTINCT FROM $5)`,
			e.Key, task, e.Body, string(SourceVikunja), updatedAt)
		if err != nil {
			return added, updated, fmt.Errorf("entry %s: %w", e.Key, err)
		}
		updated += int(tag.RowsAffected())
	}
	return added, updated, nil
}

// ImportState is what Gordon holds of a Vikunja task, for the import to
// compare with Vikunja: nothing (Exists false) for a task without a row.
type ImportState struct {
	Exists      bool
	ID          int64
	Row         TaskRow
	Archived    bool
	Description *string
	// DescriptionEdited is a description edited in Gordon (Markdown),
	// which the import keeps.
	DescriptionEdited bool
	CreatedAt         time.Time
	// Imported reports the import's record of the task; Snapshot is its
	// task object as recorded (jsonb's rendering), nil without one.
	Imported bool
	Snapshot json.RawMessage
	// Unarchived is a task the owner unarchived; ArchiveHold what would
	// keep it live were it to be archived now ("" for nothing).
	Unarchived  bool
	ArchiveHold string
	// Bodies are the bodies of the task's Vikunja entries, by key;
	// Updated their source_updated_at (absent when NULL).
	Bodies  map[string]string
	Updated map[string]time.Time
	// Relations are the relations touching the task, by Vikunja ids;
	// those to a task created in Gordon are left out.
	Relations []TaskRelation
}

// ImportStateOf reads what Gordon holds of Vikunja task vikunjaID.
func (s *Store) ImportStateOf(ctx context.Context, vikunjaID int64) (ImportState, error) {
	st := ImportState{Bodies: map[string]string{}, Updated: map[string]time.Time{}}
	var status, mode, origin string
	err := s.pool.QueryRow(ctx, `SELECT t.id, t.project, t.title, t.status, t.mode, coalesce(t.agent, ''),
			coalesce(t.effort, ''), t.flag_local, t.flag_manual_steps, coalesce(t.origin, ''),
			t.archived_at IS NOT NULL, t.description, t.description_format = $2, t.created_at, i.snapshot
		FROM tasks t LEFT JOIN vikunja_imports i ON i.vikunja_id = t.vikunja_id WHERE t.vikunja_id = $1`, vikunjaID,
		string(FormatMarkdown)).
		Scan(&st.ID, &st.Row.Project, &st.Row.Title, &status, &mode, &st.Row.Agent, &st.Row.Effort, &st.Row.Local,
			&st.Row.ManualSteps, &origin, &st.Archived, &st.Description, &st.DescriptionEdited, &st.CreatedAt, &st.Snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Exists, st.Row.VikunjaID, st.Row.Status, st.Row.Mode = true, vikunjaID, TaskStatus(status), TaskMode(mode)
	st.Row.Origin = TaskOrigin(origin)
	st.Imported = st.Snapshot != nil
	if st.Unarchived, err = ownerUnarchived(ctx, s.pool, vikunjaID); err != nil {
		return st, err
	}
	if st.ArchiveHold, err = archiveHold(ctx, s.pool, vikunjaID); err != nil {
		return st, err
	}
	if st.Bodies, st.Updated, err = vikunjaBodies(ctx, s.pool, vikunjaID); err != nil {
		return st, err
	}
	st.Relations, err = relationsByVikunjaID(ctx, s.pool, st.ID)
	return st, err
}

func vikunjaBodies(ctx context.Context, q querier, task int64) (map[string]string, map[string]time.Time, error) {
	rows, err := q.Query(ctx, `SELECT key, body, source_updated_at FROM transcript_entries
		WHERE vikunja_id = $1 AND source = $2 AND key IS NOT NULL`, task, string(SourceVikunja))
	if err != nil {
		return nil, nil, err
	}
	bodies, updated := map[string]string{}, map[string]time.Time{}
	var key, body string
	var at *time.Time
	_, err = pgx.ForEachRow(rows, []any{&key, &body, &at}, func() error {
		bodies[key] = body
		if at != nil {
			updated[key] = *at
		}
		return nil
	})
	return bodies, updated, err
}

// optionalTime is t, NULL when zero.
func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// relationsByVikunjaID reads the relations touching task id whose two
// tasks are Vikunja's. One to a task created in Gordon has no Vikunja id
// to name it by and is none of the import's: replaceRelations keeps it.
func relationsByVikunjaID(ctx context.Context, q querier, id int64) ([]TaskRelation, error) {
	rows, err := q.Query(ctx, `SELECT a.vikunja_id, r.kind, b.vikunja_id
		FROM task_relations r JOIN tasks a ON a.id = r.task_id JOIN tasks b ON b.id = r.other_id
		WHERE (r.task_id = $1 OR r.other_id = $1) AND a.vikunja_id IS NOT NULL AND b.vikunja_id IS NOT NULL
		ORDER BY a.vikunja_id, r.kind, b.vikunja_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskRelation, error) {
		var rel TaskRelation
		var kind string
		err := r.Scan(&rel.Task, &kind, &rel.Other)
		rel.Kind = RelationKind(kind)
		return rel, err
	})
}

// VikunjaTaskID is the Gordon id of the task mirroring Vikunja task
// vikunjaID: the lookup that resolves an old Vikunja link; ErrNoTask when
// Gordon has none.
func (s *Store) VikunjaTaskID(ctx context.Context, vikunjaID int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM tasks WHERE vikunja_id = $1`, vikunjaID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoTask
	}
	return id, err
}

// PassLock is a session of its own holding the task sync's pass lock
// while a caller's function runs, waiting for it: the import takes it
// for each task, so a task sync pass (which skips while it is held) never
// writes a Vikunja snapshot older than the one the import read under it.
type PassLock struct{ conn *pgx.Conn }

// TaskSyncPassLock opens the session PassLock holds the lock on.
func (s *Store) TaskSyncPassLock(ctx context.Context) (*PassLock, error) {
	conn, err := pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, fmt.Errorf("task sync pass session: %w", err)
	}
	return &PassLock{conn: conn}, nil
}

// Hold runs fn holding the pass lock, waiting for a running pass to end
// (or ctx); the lock is released when fn returns.
func (l *PassLock) Hold(ctx context.Context, fn func(context.Context) error) error {
	if _, err := l.conn.Exec(ctx, "SELECT pg_advisory_lock($1)", taskPassLockKey); err != nil {
		return fmt.Errorf("task sync pass lock: %w", err)
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), taskPassReleaseTimeout)
		defer cancel()
		_, _ = l.conn.Exec(release, "SELECT pg_advisory_unlock($1)", taskPassLockKey) //nolint:errcheck // Close releases it too
	}()
	return fn(ctx)
}

// Close ends the session, releasing the lock if held.
func (l *PassLock) Close(ctx context.Context) error { return l.conn.Close(ctx) }

// ForeignEntryKeys are the keys among keys that another task's
// transcript holds than Vikunja task vikunjaID's: the import reports them
// as conflicts (its insert would add nothing).
func (s *Store) ForeignEntryKeys(ctx context.Context, vikunjaID int64, keys []string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT key FROM transcript_entries
		WHERE key = ANY($1) AND vikunja_id <> $2 ORDER BY key`, keys, vikunjaID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ForeignAttachments are the Vikunja attachment ids among ids stored
// under another task than Vikunja task vikunjaID.
func (s *Store) ForeignAttachments(ctx context.Context, vikunjaID int64, ids []int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.vikunja_id FROM task_attachments a JOIN tasks t ON t.id = a.task_id
		WHERE a.vikunja_id = ANY($1) AND t.vikunja_id <> $2 ORDER BY a.vikunja_id`, ids, vikunjaID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// labelCopy is where an imported task's labels stand: Gordon reads them
// in task_labels alone, copied once from its import snapshot.
type labelCopy int

const (
	// labelsNew: the task's first import, which copies its labels.
	labelsNew labelCopy = iota
	// labelsCreators: imported before, its labels copied by the
	// migration 202612130424_imported_task_labels.sql without knowing the
	// trusted creator (a title Vikunja carried twice by different
	// creators); the next import gives such a title to the trusted
	// creator and copies nothing else.
	labelsCreators
	// labelsCopied: done; Gordon owns the task's labels, so a later
	// import changes none, even of a task whose labels were all removed.
	labelsCopied
)

// labelState reads, under the import's lock, where the labels of the
// task of Vikunja id vikunjaID stand, before its import record is
// written.
func labelState(ctx context.Context, tx pgx.Tx, vikunjaID int64) (labelCopy, error) {
	var copied bool
	err := tx.QueryRow(ctx, `SELECT labels_copied FROM vikunja_imports WHERE vikunja_id = $1`, vikunjaID).
		Scan(&copied)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return labelsNew, nil
	case err != nil:
		return 0, err
	case copied:
		return labelsCopied, nil
	}
	return labelsCreators, nil
}

// importLabels copies t's snapshot labels into task_labels for the task
// of Gordon id id as state says, then marks them copied. A first import
// copies them while the task has none (one it already labels in Gordon
// keeps its own), a title carried twice keeping t's trusted creator's
// label, or else the label created first.
func importLabels(ctx context.Context, tx pgx.Tx, id int64, t ImportedTask, state labelCopy) error {
	if state == labelsCopied {
		return nil
	}
	if state == labelsNew {
		if _, err := tx.Exec(ctx, `INSERT INTO task_labels (task_id, title, created_by)
			SELECT DISTINCT ON (l.title) $1, l.title, l.creator FROM (`+snapshotLabels+`) l
			WHERE NOT EXISTS (SELECT 1 FROM task_labels o WHERE o.task_id = $1)
			ORDER BY l.title, (l.creator = $3 AND $3 <> '') DESC, l.id NULLS LAST
			ON CONFLICT (task_id, title) DO NOTHING`, id, string(t.Snapshot), t.TrustedCreator); err != nil {
			return err
		}
	} else if t.TrustedCreator != "" {
		if _, err := tx.Exec(ctx, `UPDATE task_labels SET created_by = $3
			WHERE task_id = $1 AND created_by <> $3
				AND title IN (SELECT l.title FROM (`+snapshotLabels+`) l WHERE l.creator = $3)`,
			id, string(t.Snapshot), t.TrustedCreator); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE vikunja_imports SET labels_copied = true WHERE vikunja_id = $1`, t.Row.VikunjaID)
	return err
}

// snapshotLabels is the query of the labels of the snapshot bound to $2
// that have a title: their title, creator ("" for none) and Vikunja id.
const snapshotLabels = `SELECT e.value->>'title' AS title, coalesce(e.value->'created_by'->>'username', '') AS creator,
			(e.value->>'id')::bigint AS id
		FROM jsonb_array_elements(CASE WHEN jsonb_typeof($2::jsonb->'labels') = 'array'
			THEN $2::jsonb->'labels' ELSE '[]'::jsonb END) e
		WHERE coalesce(e.value->>'title', '') <> ''`

package store

import (
	"context"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// Build streams: the output of fonderie's image builds, stored as a
// task's runs are (run_streams, run_attempts, run_events) but with no
// task (vikunja_id buildVikunjaID). The worker records each build Task
// it lists; ClaimRunStreams then claims it like a run's stream.

// buildVikunjaID is a build stream's vikunja_id: it belongs to no task.
const buildVikunjaID = 0

// taskUIDForm is a Task UID as run_streams accepts it.
var taskUIDForm = regexp.MustCompile(`^[0-9a-f-]+$`)

// BuildTask is a fonderie build Task, by UID and name.
type BuildTask struct {
	UID  string
	Name string
}

// RecordBuildStreams records a stream to follow for each build Task the
// store does not hold yet, and returns how many it recorded. A Task
// without a UID of run_streams' form or without a name is skipped.
func (s *Store) RecordBuildStreams(ctx context.Context, tasks []BuildTask) (int64, error) {
	uids, names := make([]string, 0, len(tasks)), make([]string, 0, len(tasks))
	for _, t := range tasks {
		if t.Name != "" && taskUIDForm.MatchString(t.UID) {
			uids, names = append(uids, t.UID), append(names, t.Name)
		}
	}
	if len(uids) == 0 {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO run_streams (task_uid, run_name, vikunja_id)
		SELECT uid, name, $3 FROM unnest($1::text[], $2::text[]) AS t (uid, name)
		ON CONFLICT (task_uid) DO NOTHING`, uids, names, buildVikunjaID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// BuildRunStream reads the stream of build Task name, its header and
// attempts from one snapshot (the newest, should a Task of that name be
// recorded twice); ErrNoRunStream when there is none.
func (s *Store) BuildRunStream(ctx context.Context, name string) (RunStreamView, error) {
	var v RunStreamView
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var uid string
			err := tx.QueryRow(ctx, `SELECT task_uid FROM run_streams WHERE run_name = $1 AND vikunja_id = $2
				ORDER BY created_at DESC, task_uid DESC LIMIT 1`, name, buildVikunjaID).Scan(&uid)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoRunStream
			}
			if err != nil {
				return err
			}
			v, err = readRunStream(ctx, tx, uid)
			return err
		})
	if err != nil {
		return RunStreamView{}, err
	}
	return v, nil
}

package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Stream classes, in claim order: a live run of a priority family (one
// the owner waits on), any other live run or build, then a finished run
// whose Task is still there (its output read once, after the fact).
const (
	StreamClassTask     = "task"
	StreamClassOther    = "other"
	StreamClassBackfill = "backfill"
)

// StreamClasses are every stream class, in claim order.
var StreamClasses = []string{StreamClassTask, StreamClassOther, StreamClassBackfill}

// StreamClaim is what ClaimRunStreams leases: at most Limit streams, of
// which at most Others are not of StreamClassTask, for TTL, to Owner.
// Priority names the run families (run.Family) whose live runs are
// StreamClassTask.
type StreamClaim struct {
	Owner    string
	Limit    int
	Others   int
	TTL      time.Duration
	Priority []string
}

// streamCandidates are the claimable streams, as the CTEs candidates
// and builds ($1: the priority families, $2: buildVikunjaID), each with
// its class rank (StreamClasses' index) and since when it has been
// claimable: the runs of a task (named by its key, task_id, or, for a
// run on its pull request, by its Gordon id, gordon_task_id: the stream
// is the task's key's) whose Task UID is known (a UID's form) whose
// stream has not ended and is not leased (or its lease, or the wait
// after a failed follow, expired), and the build streams
// RecordBuildStreams recorded in the same state. A run seen for the
// first time is a candidate only while its Task is not gone (not
// finished, or finished with its Task still present); a stream already
// started is one even once its Task is gone, so its follow records how
// it ended.
const streamCandidates = `candidates AS (
		SELECT DISTINCT ON (r.task_uid) r.task_uid, r.name,
			coalesce(nullif((r.identity->>'task_id')::bigint, 0), t.task_key) AS vikunja_id, r.updated_at,
			CASE WHEN r.state = 'finished' THEN 2 WHEN r.family = ANY($1::text[]) THEN 0 ELSE 1 END AS rank,
			coalesce(rs.lease_until, r.created_at) AS since
		FROM runs r LEFT JOIN run_streams rs ON rs.task_uid = r.task_uid
			LEFT JOIN tasks t ON t.id = (r.identity->>'gordon_task_id')::bigint
		WHERE r.task_uid ~ '^[0-9a-f-]+$'
			AND coalesce(nullif((r.identity->>'task_id')::bigint, 0), t.task_key, 0) > 0
			AND (r.state <> 'finished' OR r.task_exists OR rs.task_uid IS NOT NULL)
			AND (rs.task_uid IS NULL OR (rs.ended = '' AND (rs.lease_until IS NULL OR rs.lease_until < now())))
		ORDER BY r.task_uid, r.updated_at
	), builds AS (
		SELECT task_uid, run_name AS name, vikunja_id, updated_at, 1 AS rank,
			coalesce(lease_until, created_at) AS since
		FROM run_streams
		WHERE vikunja_id = $2 AND ended = '' AND (lease_until IS NULL OR lease_until < now())
	), claimable AS (
		SELECT * FROM candidates UNION ALL SELECT * FROM builds
	)`

// ClaimRunStreams leases the streamCandidates c allows, class by class
// (StreamClasses), the least recently updated first within a class. Each
// stream gets a token of its own.
func (s *Store) ClaimRunStreams(ctx context.Context, c StreamClaim) ([]RunStream, error) {
	rows, err := s.pool.Query(ctx, `WITH `+streamCandidates+`, picked AS (
			SELECT * FROM (
				SELECT c.*, row_number() OVER (PARTITION BY c.rank = 0 ORDER BY c.rank, c.updated_at, c.task_uid) AS n
				FROM claimable c
			) c WHERE c.rank = 0 OR c.n <= $6
			ORDER BY c.rank, c.updated_at, c.task_uid LIMIT $4
		), claimed AS (
			INSERT INTO run_streams AS rs (task_uid, run_name, vikunja_id, lease_token, lease_owner, lease_until)
			SELECT task_uid, name, vikunja_id, gen_random_uuid(), $3, now() + make_interval(secs => $5) FROM picked
			ON CONFLICT (task_uid) DO UPDATE SET lease_token = EXCLUDED.lease_token,
				lease_owner = EXCLUDED.lease_owner, lease_until = EXCLUDED.lease_until
				WHERE rs.ended = '' AND (rs.lease_until IS NULL OR rs.lease_until < now())
			RETURNING task_uid, lease_token::text, run_name, vikunja_id, epoch, last_seq
		)
		SELECT c.task_uid, c.lease_token, c.run_name, c.vikunja_id, c.epoch, c.last_seq, p.rank = 0
		FROM claimed c JOIN picked p ON p.task_uid = c.task_uid
		ORDER BY p.rank, p.updated_at, p.task_uid`,
		c.Priority, buildVikunjaID, c.Owner, c.Limit, c.TTL.Seconds(), c.Others)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunStream, error) {
		var rs RunStream
		err := r.Scan(&rs.TaskUID, &rs.Token, &rs.RunName, &rs.VikunjaID, &rs.Epoch, &rs.LastSeq, &rs.Priority)
		return rs, err
	})
}

// StreamWait is how many streams of a class wait for a follower, and
// how long the one waiting longest has (0 with none).
type StreamWait struct {
	Count  int
	Oldest time.Duration
}

// WaitingRunStreams reads, by class (every one of StreamClasses), the
// streams ClaimRunStreams could claim now, with priority its Priority.
// A stream waits since its run was created, or since its last lease (or
// the wait after a failed follow) expired.
func (s *Store) WaitingRunStreams(ctx context.Context, priority []string) (map[string]StreamWait, error) {
	rows, err := s.pool.Query(ctx, `WITH `+streamCandidates+`
		SELECT rank, count(*), extract(epoch FROM max(now() - since))::float8 FROM claimable GROUP BY rank`,
		priority, buildVikunjaID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]StreamWait, len(StreamClasses))
	for _, c := range StreamClasses {
		out[c] = StreamWait{}
	}
	var rank, count int
	var secs float64
	_, err = pgx.ForEachRow(rows, []any{&rank, &count, &secs}, func() error {
		if rank >= 0 && rank < len(StreamClasses) {
			out[StreamClasses[rank]] = StreamWait{Count: count, Oldest: time.Duration(secs * float64(time.Second))}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

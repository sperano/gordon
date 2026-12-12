package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Run events (nextgen Gordon M2.2): each followed run's stream (read from
// its pods, lucarne.transcript/v1),
// stored as it flows (run_streams, run_attempts, run_events). A stream
// is keyed by its Kelos Task's UID; the worker following it holds its
// lease, and every write is fenced by the lease token.

// Run stream end reasons (run_streams.ended): the stream's two end
// reasons, a run whose Task is gone, and a cursor at the stream's end.
const (
	StreamRunFinished = "run_finished"
	StreamRunDeleted  = "run_deleted"
	StreamNotFound    = "run_not_found"
	StreamClosed      = "stream_closed"
)

// RunEventCaps bound what one stream keeps: past either, its oldest
// events are deleted (and counted as dropped) down to the caps less
// one pruneSlackDivisor-th, so a stream at its cap is not pruned on
// every write.
type RunEventCaps struct {
	Events int
	Bytes  int64
}

// pruneSlackDivisor is the share of a cap (1/n) a prune frees beyond it.
const pruneSlackDivisor = 10

// StreamLease names a claimed stream and the token fencing its writes.
type StreamLease struct {
	TaskUID string
	Token   string
}

// RunStream is a stream claimed to follow: its run, its task and the
// position its stored state reflects.
type RunStream struct {
	StreamLease
	RunName   string
	VikunjaID int64
	Epoch     string
	LastSeq   int64
}

// RunAttempt is an attempt's latest state, the contract's Attempt as
// encoded.
type RunAttempt struct {
	ID   string
	Body json.RawMessage
}

// RunEvent is one of the contract's events as encoded, with the fields Gordon
// keys and filters it by.
type RunEvent struct {
	ID      string
	Kind    string
	Attempt string
	Body    json.RawMessage
}

// RunStreamUpdate is what one snapshot or one streamed update adds to a
// stream: its new position, the run (nil: unchanged), attempts and
// events, the source's dropped count (negative: unchanged) and, once
// nothing more will come, why (Ended).
type RunStreamUpdate struct {
	Epoch         string
	LastSeq       int64
	Run           json.RawMessage
	Attempts      []RunAttempt
	Events        []RunEvent
	SourceDropped int64
	Ended         string
}

// ClaimRunStreams leases at most limit streams to follow for ttl: the
// runs of a task (named by its key, task_id, or, for a run on its pull
// request, by its Gordon id, gordon_task_id: the stream is the task's
// key's) whose Task UID is known (a UID's form) whose stream has
// not ended and is not leased (or its lease, or the wait after a failed
// follow, expired), and the build streams RecordBuildStreams recorded
// in the same state. A run seen for the first time gets its stream row
// only while its Task is not gone (not finished, or finished with its
// Task still present); a stream already started is claimed even once its
// Task is gone, so its follow records how it ended. Each stream gets a
// token of its own.
func (s *Store) ClaimRunStreams(ctx context.Context, owner string, limit int, ttl time.Duration) ([]RunStream, error) {
	rows, err := s.pool.Query(ctx, `WITH candidates AS (
			SELECT DISTINCT ON (r.task_uid) r.task_uid, r.name,
				coalesce(nullif((r.identity->>'task_id')::bigint, 0), t.task_key) AS vikunja_id, r.updated_at
			FROM runs r LEFT JOIN run_streams rs ON rs.task_uid = r.task_uid
				LEFT JOIN tasks t ON t.id = (r.identity->>'gordon_task_id')::bigint
			WHERE r.task_uid ~ '^[0-9a-f-]+$'
				AND coalesce(nullif((r.identity->>'task_id')::bigint, 0), t.task_key, 0) > 0
				AND (r.state <> 'finished' OR r.task_exists OR rs.task_uid IS NOT NULL)
				AND (rs.task_uid IS NULL OR (rs.ended = '' AND (rs.lease_until IS NULL OR rs.lease_until < now())))
			ORDER BY r.task_uid, r.updated_at
		), builds AS (
			SELECT task_uid, run_name AS name, vikunja_id, updated_at FROM run_streams
			WHERE vikunja_id = $4 AND ended = '' AND (lease_until IS NULL OR lease_until < now())
		), picked AS (
			SELECT * FROM (SELECT * FROM candidates UNION ALL SELECT * FROM builds) c
			ORDER BY updated_at, task_uid LIMIT $2
		)
		INSERT INTO run_streams AS rs (task_uid, run_name, vikunja_id, lease_token, lease_owner, lease_until)
		SELECT task_uid, name, vikunja_id, gen_random_uuid(), $1, now() + make_interval(secs => $3) FROM picked
		ON CONFLICT (task_uid) DO UPDATE SET lease_token = EXCLUDED.lease_token, lease_owner = EXCLUDED.lease_owner,
			lease_until = EXCLUDED.lease_until
			WHERE rs.ended = '' AND (rs.lease_until IS NULL OR rs.lease_until < now())
		RETURNING task_uid, lease_token::text, run_name, vikunja_id, epoch, last_seq`,
		owner, limit, ttl.Seconds(), buildVikunjaID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunStream, error) {
		var rs RunStream
		err := r.Scan(&rs.TaskUID, &rs.Token, &rs.RunName, &rs.VikunjaID, &rs.Epoch, &rs.LastSeq)
		return rs, err
	})
}

// RenewRunStream extends a stream's lease by ttl; ErrLeaseLost when the
// lease is no longer this follower's.
func (s *Store) RenewRunStream(ctx context.Context, l StreamLease, ttl time.Duration) error {
	return execFenced(ctx, s.pool, `UPDATE run_streams SET lease_until = now() + make_interval(secs => $3)
		WHERE task_uid = $1 AND lease_token = $2::uuid AND ended = ''`, l.TaskUID, l.Token, ttl.Seconds())
}

// ReleaseRunStream gives a stream's lease up; it is not claimed again
// before wait (0: at once). ErrLeaseLost when it was no longer ours.
func (s *Store) ReleaseRunStream(ctx context.Context, l StreamLease, wait time.Duration) error {
	return execFenced(ctx, s.pool, `UPDATE run_streams SET lease_token = NULL, lease_owner = NULL,
			lease_until = now() + make_interval(secs => $3)
		WHERE task_uid = $1 AND lease_token = $2::uuid`, l.TaskUID, l.Token, wait.Seconds())
}

// RecordRunStream writes an update in one transaction fenced by the
// lease, which it renews for ttl (or ends, with the stream): events
// already stored (by their event id) are skipped, attempts replace
// their earlier state, and past caps the oldest events go.
func (s *Store) RecordRunStream(ctx context.Context, l StreamLease, u RunStreamUpdate, ttl time.Duration,
	caps RunEventCaps) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM run_streams WHERE task_uid = $1 AND lease_token = $2::uuid
			AND ended = '' FOR UPDATE`, l.TaskUID, l.Token).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLeaseLost
		}
		if err != nil {
			return err
		}
		if err := upsertAttempts(ctx, tx, l.TaskUID, u.Attempts); err != nil {
			return err
		}
		added, bytes, err := insertEvents(ctx, tx, l.TaskUID, u.Events)
		if err != nil {
			return err
		}
		var events int
		var total int64
		err = tx.QueryRow(ctx, `UPDATE run_streams SET epoch = $2, last_seq = $3, run = coalesce($4::json, run),
				source_dropped = CASE WHEN $5 >= 0 THEN $5 ELSE source_dropped END, ended = $6,
				events = events + $7, bytes = bytes + $8,
				lease_token = CASE WHEN $6 = '' THEN lease_token END,
				lease_owner = CASE WHEN $6 = '' THEN lease_owner END,
				lease_until = CASE WHEN $6 = '' THEN now() + make_interval(secs => $9) END,
				updated_at = now()
			WHERE task_uid = $1 RETURNING events, bytes`,
			l.TaskUID, u.Epoch, u.LastSeq, nullJSON(u.Run), u.SourceDropped, u.Ended, added, bytes, ttl.Seconds(),
		).Scan(&events, &total)
		if err != nil {
			return err
		}
		if events > caps.Events || total > caps.Bytes {
			return pruneStream(ctx, tx, l.TaskUID, caps)
		}
		return nil
	})
}

// nullJSON is raw as a query argument, NULL when empty.
func nullJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

// upsertAttempts stores each attempt's state, the last of an id winning.
func upsertAttempts(ctx context.Context, tx pgx.Tx, uid string, attempts []RunAttempt) error {
	if len(attempts) == 0 {
		return nil
	}
	last := map[string]int{}
	for i, a := range attempts {
		last[a.ID] = i
	}
	ids, bodies := make([]string, 0, len(last)), make([]string, 0, len(last))
	for i, a := range attempts {
		if last[a.ID] == i {
			ids, bodies = append(ids, a.ID), append(bodies, string(a.Body))
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO run_attempts (task_uid, attempt_id, body)
		SELECT $1, id, body::json FROM unnest($2::text[], $3::text[]) AS t(id, body)
		ON CONFLICT (task_uid, attempt_id) DO UPDATE SET body = EXCLUDED.body`, uid, ids, bodies)
	return err
}

// insertEvents stores the events not stored yet, in order; it returns
// how many it added and their bytes. An event that comes before one the
// stream already holds is skipped too: the stream holds a run's history
// in order, less its oldest events past the caps, so such an event is
// stored already or was pruned, and a snapshot read again must not add
// it back as the newest.
func insertEvents(ctx context.Context, tx pgx.Tx, uid string, events []RunEvent) (int, int64, error) {
	if len(events) == 0 {
		return 0, 0, nil
	}
	ids, kinds, attempts, bodies := make([]string, len(events)), make([]string, len(events)),
		make([]string, len(events)), make([]string, len(events))
	for i, e := range events {
		ids[i], kinds[i], attempts[i], bodies[i] = e.ID, e.Kind, e.Attempt, string(e.Body)
	}
	var added int
	var bytes int64
	err := tx.QueryRow(ctx, `WITH batch AS (
			SELECT * FROM unnest($2::text[], $3::text[], $4::text[], $5::text[]) WITH ORDINALITY AS t(id, kind, attempt, body, n)
		), held AS (
			SELECT coalesce(max(b.n), 0) AS n FROM batch b JOIN run_events e ON e.task_uid = $1 AND e.event_id = b.id
		), added AS (
			INSERT INTO run_events (task_uid, event_id, kind, attempt, body, bytes)
			SELECT $1, id, kind, attempt, body::json, octet_length(body)
			FROM batch WHERE n > (SELECT n FROM held)
			ORDER BY n
			ON CONFLICT (task_uid, event_id) DO NOTHING
			RETURNING bytes)
		SELECT count(*), coalesce(sum(bytes), 0) FROM added`, uid, ids, kinds, attempts, bodies).Scan(&added, &bytes)
	return added, bytes, err
}

// pruneStream deletes a stream's oldest events beyond its caps less the
// slack, and counts them as dropped.
func pruneStream(ctx context.Context, tx pgx.Tx, uid string, caps RunEventCaps) error {
	keepEvents := caps.Events - caps.Events/pruneSlackDivisor
	keepBytes := caps.Bytes - caps.Bytes/pruneSlackDivisor
	_, err := tx.Exec(ctx, `WITH ranked AS (
			SELECT id, row_number() OVER w AS n, sum(bytes) OVER w AS b FROM run_events WHERE task_uid = $1
			WINDOW w AS (ORDER BY id DESC)
		), gone AS (
			DELETE FROM run_events e USING ranked r WHERE e.id = r.id AND (r.n > $2 OR r.b > $3)
			RETURNING e.bytes
		)
		UPDATE run_streams SET events = events - g.n, bytes = bytes - g.b, dropped = dropped + g.n
		FROM (SELECT count(*) AS n, coalesce(sum(bytes), 0) AS b FROM gone) g
		WHERE task_uid = $1`, uid, keepEvents, keepBytes)
	return err
}

// PruneRunStreams deletes, with their events and attempts, the streams
// not leased whose last write is older than retention.
func (s *Store) PruneRunStreams(ctx context.Context, retention time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM run_streams
		WHERE updated_at < now() - make_interval(secs => $1)
			AND (lease_token IS NULL OR lease_until < now())`, retention.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

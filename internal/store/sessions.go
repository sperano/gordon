package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNoSession is a session the store does not hold (never uploaded, or
// past its retention).
var ErrNoSession = errors.New("no such session")

// ErrNotTaskRun refuses a session upload whose Task UID is not a run of
// the task: no run has that UID, or its run belongs to another task.
var ErrNotTaskRun = errors.New("not a run of this task")

// SessionPut is a session file a run uploads: its Vikunja task, the run
// (its Kelos Task's UID, or with no UID its run name, which is all a pod
// knows of its Task), the session id Gordon chose for the task and the
// file's bytes.
type SessionPut struct {
	VikunjaID int64
	TaskUID   string
	RunName   string
	SessionID string
	Body      []byte
}

// Session is a stored session file and what names it. Body is nil when
// read without it (PutSession's answer).
type Session struct {
	TaskUID   string
	VikunjaID int64
	RunName   string
	SessionID string
	Body      []byte
	Bytes     int64
	SHA256    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PutSession stores the session file of a run of task p.VikunjaID,
// replacing the one stored for that run before. The run is the one
// whose current Task has UID p.TaskUID (runs.task_uid) or, with no UID,
// the one named p.RunName, stored under its current Task's UID.
// ErrNotTaskRun when the task has no such run, or the named run has no
// Task yet, and nothing is written.
func (s *Store) PutSession(ctx context.Context, p SessionPut) (Session, error) {
	sum := sha256.Sum256(p.Body)
	out := Session{VikunjaID: p.VikunjaID, SessionID: p.SessionID, Bytes: int64(len(p.Body)), SHA256: sum[:]}
	err := s.pool.QueryRow(ctx, `INSERT INTO agent_sessions
			(task_uid, vikunja_id, run_name, session_id, body, bytes, sha256)
		SELECT r.task_uid, $2, r.name, $3, $4, $5, $6 FROM runs r
		WHERE r.task_uid <> '' AND r.identity->>'task_id' = $2::bigint::text
			AND CASE WHEN $1 <> '' THEN r.task_uid = $1 ELSE r.name = $7 END
		ORDER BY r.name LIMIT 1
		ON CONFLICT (task_uid) DO UPDATE SET session_id = EXCLUDED.session_id,
			body = EXCLUDED.body, bytes = EXCLUDED.bytes, sha256 = EXCLUDED.sha256, updated_at = now()
		WHERE agent_sessions.vikunja_id = EXCLUDED.vikunja_id
		RETURNING task_uid, run_name, created_at, updated_at`,
		p.TaskUID, p.VikunjaID, p.SessionID, p.Body, out.Bytes, out.SHA256, p.RunName).
		Scan(&out.TaskUID, &out.RunName, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotTaskRun
	}
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// sessionColumns are the columns scanSession reads, in its order.
const sessionColumns = `task_uid, vikunja_id, run_name, session_id::text, body, bytes, sha256, created_at, updated_at`

func scanSession(row pgx.Row) (Session, error) {
	var out Session
	err := row.Scan(&out.TaskUID, &out.VikunjaID, &out.RunName, &out.SessionID, &out.Body, &out.Bytes,
		&out.SHA256, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	return out, err
}

// SessionOf reads the session file of run uid of task vikunjaID;
// ErrNoSession when there is none (or the run is another task's).
func (s *Store) SessionOf(ctx context.Context, vikunjaID int64, uid string) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM agent_sessions
		WHERE vikunja_id = $1 AND task_uid = $2`, vikunjaID, uid))
}

// LatestSession reads the session file of task vikunjaID written last
// (the task's conversation as it stood when a run last ended);
// ErrNoSession when the task has none.
func (s *Store) LatestSession(ctx context.Context, vikunjaID int64) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM agent_sessions
		WHERE vikunja_id = $1 ORDER BY updated_at DESC, task_uid DESC LIMIT 1`, vikunjaID))
}

// PruneSessions deletes the sessions whose last write is older than
// retention.
func (s *Store) PruneSessions(ctx context.Context, retention time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM agent_sessions
		WHERE updated_at < now() - make_interval(secs => $1)`, retention.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

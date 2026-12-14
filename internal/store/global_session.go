package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
)

// GlobalSessionInbox is the delivery key of the inbox row the global
// Session's actions are queued on (migration
// 202612141819_global_session): no delivery, done from the start.
const GlobalSessionInbox = "gordon/global-session"

// GlobalSessionFamily is the family of the global Session's actions.
const GlobalSessionFamily = "global-session"

// ErrNoGlobalSession is a database whose migrations did not add the
// global Session's row or inbox row.
var ErrNoGlobalSession = errors.New("no global session row")

// GlobalSession is the owner's choice of the global chat's Session
// template and the Session Gordon last saw running.
type GlobalSession struct {
	// Template is the chosen template's name, "" for the
	// configuration's first; Revision counts the choices.
	Template  string
	Revision  int64
	UpdatedAt time.Time
	UpdatedBy string
	// Running reports a Session seen running from RunningTemplate at
	// RunningRevision, with RunningUID, at RunningAt.
	Running         bool
	RunningTemplate string
	RunningRevision int64
	RunningUID      string
	RunningAt       time.Time
}

const globalSessionColumns = `template, revision, updated_at, coalesce(updated_by, ''),
	running_revision IS NOT NULL, coalesce(running_template, ''), coalesce(running_revision, 0),
	coalesce(running_uid, ''), coalesce(running_at, 'epoch')`

func scanGlobalSession(row pgx.Row) (GlobalSession, error) {
	var g GlobalSession
	err := row.Scan(&g.Template, &g.Revision, &g.UpdatedAt, &g.UpdatedBy, &g.Running, &g.RunningTemplate,
		&g.RunningRevision, &g.RunningUID, &g.RunningAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return GlobalSession{}, ErrNoGlobalSession
	}
	return g, err
}

// GlobalSessionState reads the global Session's row.
func (s *Store) GlobalSessionState(ctx context.Context) (GlobalSession, error) {
	return scanGlobalSession(s.pool.QueryRow(ctx, `SELECT `+globalSessionColumns+` FROM global_session`))
}

// SetGlobalSessionTemplate records the owner's (by) choice of template
// and returns the row: a new choice counts a revision, the current one
// again changes nothing.
func (s *Store) SetGlobalSessionTemplate(ctx context.Context, template, by string) (GlobalSession, error) {
	_, err := s.pool.Exec(ctx, `UPDATE global_session SET template = $1, revision = revision + 1,
		updated_at = now(), updated_by = $2 WHERE template IS DISTINCT FROM $1`, template, by)
	if err != nil {
		return GlobalSession{}, err
	}
	return s.GlobalSessionState(ctx)
}

// RecordGlobalSession records the Session uid seen running from
// template at revision, unless a later revision's is recorded already.
func (s *Store) RecordGlobalSession(ctx context.Context, template string, revision int64, uid string) error {
	_, err := s.pool.Exec(ctx, `UPDATE global_session SET running_template = $1, running_revision = $2,
		running_uid = $3, running_at = now()
		WHERE (running_revision IS NULL OR running_revision <= $2)
		AND (running_template, running_revision, running_uid) IS DISTINCT FROM ($1, $2, $3)`, template, revision, uid)
	return err
}

// QueueGlobalSessionAction queues a on the GlobalSessionInbox row,
// unless its key is queued already.
func (s *Store) QueueGlobalSessionAction(ctx context.Context, a action.Action) error {
	tag, err := s.pool.Exec(ctx, `INSERT INTO actions
		(inbox_id, key, kind, target, value, detail, family, project, after_key)
		SELECT id, $2, $3, $4, $5, $6, $7, '', '' FROM inbox WHERE delivery_key = $1
		ON CONFLICT (inbox_id, key) DO NOTHING`,
		GlobalSessionInbox, a.Key, string(a.Kind), string(a.Target), a.Value, a.Detail, GlobalSessionFamily)
	if err != nil {
		return fmt.Errorf("queue %s: %w", a.Key, err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`,
			GlobalSessionInbox).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNoGlobalSession
		}
	}
	return nil
}

// GlobalSessionActionOpen reports a global Session action not finished
// yet: pending, running or ambiguous.
func (s *Store) GlobalSessionActionOpen(ctx context.Context) (bool, error) {
	var open bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE i.delivery_key = $1 AND a.state IN ($2, $3, $4))`,
		GlobalSessionInbox, ActionPending, ActionRunning, ActionAmbiguous).Scan(&open)
	return open, err
}

// GlobalSessionFailure is the newest global Session action when it
// failed for good: its Detail (the replace's globalsession.Spec) and
// LastError.
type GlobalSessionFailure struct {
	Detail    string
	LastError string
}

// LastGlobalSessionFailure reads the newest global Session action and
// reports it when it failed (false when there is none, or it did not
// fail).
func (s *Store) LastGlobalSessionFailure(ctx context.Context) (GlobalSessionFailure, bool, error) {
	var f GlobalSessionFailure
	var state string
	err := s.pool.QueryRow(ctx, `SELECT a.state, a.detail, coalesce(a.last_error, '')
		FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE i.delivery_key = $1 ORDER BY a.id DESC LIMIT 1`, GlobalSessionInbox).Scan(&state, &f.Detail, &f.LastError)
	if errors.Is(err, pgx.ErrNoRows) {
		return GlobalSessionFailure{}, false, nil
	}
	if err != nil || state != ActionFailed {
		return GlobalSessionFailure{}, false, err
	}
	return f, true, nil
}

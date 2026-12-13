package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
)

// AskStallKeyPrefix starts the transcript key of an ask's stall notice:
// ask-stalled/<session>/<action value>, one per ask.
const AskStallKeyPrefix = "ask-stalled/"

// AskStallKey is the stall notice key of the ask-session action to
// Session session with value; StalledAsks builds the same key in SQL
// from the action's target (kelos-session/<namespace>/<session>).
func AskStallKey(session, value string) string {
	return AskStallKeyPrefix + session + "/" + value
}

// askSession is a kelos-session target's Session name: its third
// segment, "" when it has none.
func askSession(target string) string {
	parts := strings.SplitN(target, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// StalledAsk is an ask-session action left without a reply: Session is
// its target's Session, Value its action value (<vikunja id>/<key>),
// State its outbox state, LastError the reason of its last deferral or
// failed attempt.
type StalledAsk struct {
	Session, Value, State, LastError string
	Attempts                         int
	CreatedAt                        time.Time
}

// StalledAsks reads, oldest first, up to limit ask-session actions not
// done (pending, running, ambiguous or dead-lettered) that were queued
// more than olderThan ago but less than lookback ago, and have no stall
// notice yet. The lookback keeps the asks dead-lettered before the
// notice existed from getting one each.
func (s *Store) StalledAsks(ctx context.Context, olderThan, lookback time.Duration, limit int) ([]StalledAsk, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.target, a.value, a.state, a.last_error, a.attempts, a.created_at
		FROM actions a
		WHERE a.kind = $1 AND a.state <> 'done' AND a.created_at < now() - make_interval(secs => $2)
			AND a.created_at > now() - make_interval(secs => $5)
			AND NOT EXISTS (SELECT 1 FROM transcript_entries e
				WHERE e.key = $3 || split_part(a.target, '/', 3) || '/' || a.value)
		ORDER BY a.created_at, a.id LIMIT $4`,
		string(action.AskSession), olderThan.Seconds(), AskStallKeyPrefix, limit, lookback.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StalledAsk, error) {
		var a StalledAsk
		var target string
		err := r.Scan(&target, &a.Value, &a.State, &a.LastError, &a.Attempts, &a.CreatedAt)
		a.Session = askSession(target)
		return a, err
	})
}

// OldestOpenAsks is the age of the oldest ask-session and chat-session
// action still being tried (pending, running or ambiguous: not done nor
// dead-lettered), by kind; a kind with none is absent.
func (s *Store) OldestOpenAsks(ctx context.Context) (map[string]time.Duration, error) {
	rows, err := s.pool.Query(ctx, `SELECT kind, extract(epoch FROM now() - min(created_at))::float8
		FROM actions WHERE kind IN ($1, $2) AND state IN ($3, $4, $5) GROUP BY kind`,
		string(action.AskSession), string(action.ChatSession), ActionPending, ActionRunning, ActionAmbiguous)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Duration{}
	var kind string
	var age float64
	_, err = pgx.ForEachRow(rows, []any{&kind, &age}, func() error {
		out[kind] = time.Duration(age * float64(time.Second))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// AskTurn is one side of a project's last ask-lane exchange, as its
// tasks' transcripts recorded it: Task is the Gordon id of its task.
type AskTurn struct {
	Task int64
	At   time.Time
	// Detail is the entry's: "ask" for an owner's ask and for a
	// completed reply, "ask <status>" for a reply whose turn did not
	// complete.
	Detail string
}

// AskActivity is what the transcripts hold of a project's ask lane: the
// last message an owner sent it and the last reply its Session gave,
// each nil when there is none. It is not the Session's state, which only
// the cluster holds.
type AskActivity struct {
	LastAsk   *AskTurn
	LastReply *AskTurn
}

// askDetail is the detail of an ask's owner message and of a completed
// reply (transcript.DetailAsk, asklane.ReplyDetail); a reply whose turn
// did not complete adds its status after a space.
const askDetail = "ask"

// AskActivity reads the last ask sent on a task of project and the last
// reply the Session session recorded on one. The web role may run it.
func (s *Store) AskActivity(ctx context.Context, project, session string) (AskActivity, error) {
	var out AskActivity
	var err error
	out.LastAsk, err = s.askTurn(ctx, `SELECT t.id, e.at, e.detail FROM transcript_entries e
			JOIN tasks t ON t.vikunja_id = e.vikunja_id
		WHERE t.project = $1 AND e.source = $2 AND e.kind = $3 AND e.detail = $4
		ORDER BY e.id DESC LIMIT 1`, project, string(SourceGordon), string(KindOwnerMessage), askDetail)
	if err != nil {
		return AskActivity{}, err
	}
	out.LastReply, err = s.askTurn(ctx, `SELECT t.id, e.at, e.detail FROM transcript_entries e
			JOIN tasks t ON t.vikunja_id = e.vikunja_id
		WHERE t.project = $1 AND e.source = $2 AND e.kind = $3 AND e.ref = $4
			AND (e.detail = $5 OR left(e.detail, $6) = $5 || ' ')
		ORDER BY e.id DESC LIMIT 1`, project, string(SourceGordon), string(KindAgentReply), session, askDetail,
		len(askDetail)+1)
	if err != nil {
		return AskActivity{}, err
	}
	return out, nil
}

// askTurn reads one turn; nil when the query finds none.
func (s *Store) askTurn(ctx context.Context, query string, args ...any) (*AskTurn, error) {
	var t AskTurn
	err := s.pool.QueryRow(ctx, query, args...).Scan(&t.Task, &t.At, &t.Detail)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

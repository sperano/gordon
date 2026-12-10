package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Snooze is the owner's deferral of a task (v2 migration 0024): it leaves
// the inbox, its status unchanged. Until is a timed snooze's end (nil for
// none; a read gives nil once it is over), which new activity on the
// task clears early; ForBlockers lasts
// until no task blocking it is open.
type Snooze struct {
	Until       *time.Time
	ForBlockers bool
}

// ErrSnoozePast refuses a timed snooze ending no later than now.
var ErrSnoozePast = errors.New("a snooze must end in the future")

// ErrNoOpenBlocker refuses a snooze until the blockers settle on a task
// that no open task blocks: nothing would end it.
var ErrNoOpenBlocker = errors.New("no open task blocks this task: nothing would end the snooze")

// ErrTaskClosed refuses a snooze of a done or won't-do task, which the
// inbox never lists.
var ErrTaskClosed = errors.New("the task is closed: it has nothing to snooze")

// snoozeUpdate sets task $1's snooze to $2 and $3 when it is open (or
// the snooze is ended), its
// timed end is after the database's now and, until the blockers settle,
// an open task blocks it; it answers the task's snooze, whether the
// task is open, the end is in the future, and an open blocker exists,
// so a refusal says why. The checks and the write are one statement, so
// a blocker settling between them cannot leave a snooze nothing ends.
const snoozeUpdate = `WITH cur AS (
		SELECT t.id, t.status NOT IN ('done', 'wont_do') AS open, ($2::timestamptz IS NULL OR $2 > now()) AS future,
			` + openBlockers + ` > 0 AS blocked
		FROM tasks t WHERE t.id = $1 FOR UPDATE
	), upd AS (
		UPDATE tasks t SET snoozed_until = $2, snoozed_for_blockers = $3
		FROM cur WHERE t.id = cur.id AND (cur.open OR ($2::timestamptz IS NULL AND NOT $3)) AND cur.future AND (cur.blocked OR NOT $3)
		RETURNING t.snoozed_until, t.snoozed_for_blockers
	)
	SELECT cur.open, cur.future, cur.blocked, upd.snoozed_until, coalesce(upd.snoozed_for_blockers, false)
	FROM cur LEFT JOIN upd ON true`

// SnoozeTask sets Gordon task id's snooze to s, replacing the one it has
// (the zero Snooze ends it), and answers it: ErrNoTask for no such
// task, ErrTaskClosed for a snooze of a closed one (ending one is
// taken), ErrSnoozePast for a timed end
// not after the database's clock, ErrNoOpenBlocker for a snooze until
// the blockers settle that no open blocker would end. A snooze sets one
// of the two: Until with ForBlockers is refused by the caller.
func (s *Store) SnoozeTask(ctx context.Context, id int64, sn Snooze) (Snooze, error) {
	var open, future, blocked bool
	var out Snooze
	err := s.pool.QueryRow(ctx, snoozeUpdate, id, sn.Until, sn.ForBlockers).
		Scan(&open, &future, &blocked, &out.Until, &out.ForBlockers)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Snooze{}, ErrNoTask
	case err != nil:
		return Snooze{}, err
	case !open && sn != (Snooze{}):
		return Snooze{}, ErrTaskClosed
	case !future:
		return Snooze{}, ErrSnoozePast
	case sn.ForBlockers && !blocked:
		return Snooze{}, ErrNoOpenBlocker
	}
	return out, nil
}

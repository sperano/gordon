package graph

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// MaxSnoozeDays is the longest snooze snoozeTask's days takes.
const MaxSnoozeDays = 365

// hoursPerDay turns a snooze's days into a duration: a day is 24 hours
// from now, whatever the time zone.
const hoursPerDay = 24

// ErrSnoozeChoice refuses a snoozeTask naming not exactly one of days,
// until and untilUnblocked.
var ErrSnoozeChoice = errors.New("snooze needs exactly one of days, until or untilUnblocked true")

// ErrSnoozeDays refuses days outside 1 to MaxSnoozeDays.
var ErrSnoozeDays = fmt.Errorf("days must be an integer from 1 to %d", MaxSnoozeDays)

// The store's refusals of a snooze, which the caller sees as they are.
var (
	ErrSnoozePast    = store.ErrSnoozePast
	ErrNoOpenBlocker = store.ErrNoOpenBlocker
	ErrTaskClosed    = store.ErrTaskClosed
)

// snoozeOf is the snooze snoozeTask's arguments ask for, from now:
// ErrSnoozeChoice unless exactly one is given, ErrSnoozeDays for days
// out of range.
func snoozeOf(now time.Time, days *int, until *time.Time, untilUnblocked *bool) (store.Snooze, error) {
	unblocked := untilUnblocked != nil && *untilUnblocked
	given := 0
	for _, set := range []bool{days != nil, until != nil, unblocked} {
		if set {
			given++
		}
	}
	switch {
	case given != 1:
		return store.Snooze{}, ErrSnoozeChoice
	case unblocked:
		return store.Snooze{ForBlockers: true}, nil
	case until != nil:
		return store.Snooze{Until: until}, nil
	case *days < 1 || *days > MaxSnoozeDays:
		return store.Snooze{}, ErrSnoozeDays
	}
	end := now.Add(time.Duration(*days) * hoursPerDay * time.Hour)
	return store.Snooze{Until: &end}, nil
}

// snoozeTask sets task id's snooze (the zero Snooze ends it) and answers
// the task as it then is.
func (r *Resolver) snoozeTask(ctx context.Context, id ID, sn store.Snooze) (*TaskSummary, error) {
	if _, err := r.Store.SnoozeTask(ctx, int64(id), sn); err != nil {
		if errors.Is(err, store.ErrNoTask) {
			return nil, ErrNoTask
		}
		return nil, err
	}
	v, err := r.Store.TaskView(ctx, int64(id))
	if err != nil {
		return nil, err
	}
	s, err := Summary(v)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

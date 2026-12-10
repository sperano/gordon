package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// notActionable reports a view store.TaskQuery's Actionable leaves out:
// a timed snooze ending after Now, a snooze until unblocked, or a task
// waiting on the owner while an open task blocks it.
func (s *Store) notActionable(v store.TaskView) bool {
	return v.Snooze.Until != nil && v.Snooze.Until.After(s.Now) || v.Snooze.ForBlockers ||
		v.Row.Status == store.StatusWaitingOnYou && v.OpenBlockers > 0
}

// SnoozeTask implements graph.Store as store.Store.SnoozeTask does, with
// Now as the database's clock.
func (s *Store) SnoozeTask(_ context.Context, id int64, sn store.Snooze) (store.Snooze, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SnoozeTask"); err != nil {
		return store.Snooze{}, err
	}
	for i, v := range s.Views {
		if v.ID != id {
			continue
		}
		closed := v.Row.Status == store.StatusDone || v.Row.Status == store.StatusWontDo
		switch {
		case closed && sn != (store.Snooze{}):
			return store.Snooze{}, store.ErrTaskClosed
		case sn.Until != nil && !sn.Until.After(s.Now):
			return store.Snooze{}, store.ErrSnoozePast
		case sn.ForBlockers && v.OpenBlockers == 0:
			return store.Snooze{}, store.ErrNoOpenBlocker
		}
		s.Views[i].Snooze = sn
		return sn, nil
	}
	return store.Snooze{}, store.ErrNoTask
}

package worker

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// slotStore is a SlotWakeStore over fixed slots and waiting parents,
// recording what it queues; keys it stored are not stored again.
type slotStore struct {
	use     map[string]store.SlotUse
	waiting map[string][]int64
	queued  []store.Delivery
	keys    map[string]bool
}

func (s *slotStore) SlotUse(_ context.Context, p string) (store.SlotUse, error) { return s.use[p], nil }

func (s *slotStore) WaitingParents(_ context.Context, p string, limit int) ([]int64, error) {
	return s.waiting[p][:min(limit, len(s.waiting[p]))], nil
}

func (s *slotStore) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	n := 0
	for _, d := range ds {
		if !s.keys[d.DeliveryKey] {
			s.keys[d.DeliveryKey] = true
			s.queued = append(s.queued, d)
			n++
		}
	}
	return n, nil
}

// slotConfig has a parallel project and a sequential one.
func slotConfig() profile.Config {
	return profile.Config{Projects: []profile.Project{
		{Name: "par", VikunjaID: 3, ParallelSubtasks: true},
		{Name: "seq", VikunjaID: 4},
	}}
}

func newSlotWake(s *slotStore, now time.Time) *SlotWake {
	return &SlotWake{Store: s, Config: slotConfig(), Interval: time.Minute, Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// requeuedTasks are the tasks of the queued requeues, with their project.
func requeuedTasks(t *testing.T, ds []store.Delivery) []int64 {
	t.Helper()
	var out []int64
	for _, d := range ds {
		ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
		if err != nil {
			t.Fatal(err)
		}
		if ev.Vikunja.Task.ProjectID != 3 || ev.Vikunja.Synthetic == nil || ev.Vikunja.Synthetic.Depth != 1 {
			t.Fatalf("requeue %+v, want project 3 at depth 1", ev.Vikunja)
		}
		out = append(out, ev.Vikunja.Task.ID)
	}
	return out
}

// TestFreedRunWakesItsProjectsParents pins the event wake-up: a finished
// run of a parallel project requeues its waiting parents once (the same
// run told twice queues nothing more); one of a sequential project or of
// no project wakes nothing.
func TestFreedRunWakesItsProjectsParents(t *testing.T) {
	s := &slotStore{waiting: map[string][]int64{"par": {40, 50}, "seq": {60}}, keys: map[string]bool{}}
	w := newSlotWake(s, time.Unix(0, 0))
	for _, r := range []store.ObservedRun{{Name: "a", InboxID: 7, Project: "par"}, {Name: "a", InboxID: 7, Project: "par"},
		{Name: "b", InboxID: 8, Project: "seq"}, {Name: "c", InboxID: 9}} {
		if err := w.Freed(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if got := requeuedTasks(t, s.queued); !slices.Equal(got, []int64{40, 50}) {
		t.Fatalf("requeued %v, want 40 and 50 once", got)
	}
	if err := w.Freed(ctx, store.ObservedRun{Name: "a", InboxID: 11, Project: "par"}); err != nil || len(s.queued) != 4 {
		t.Fatalf("the run's next generation queued %d, %v, want its own wake-up", len(s.queued), err)
	}
}

// TestSlotBackstop pins the backstop: once per interval it requeues the
// waiting parents of each parallel project with a free slot, none of a
// full one, an unbounded one (nothing waits for a slot) or a sequential
// one.
func TestSlotBackstop(t *testing.T) {
	cases := []struct {
		name string
		use  store.SlotUse
		want int
	}{
		{"free slot", store.SlotUse{Slots: 2, Used: 1}, 2},
		{"full", store.SlotUse{Slots: 2, Used: 2}, 0},
		{"over", store.SlotUse{Slots: 1, Used: 3}, 0},
		{"unbounded", store.SlotUse{}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &slotStore{use: map[string]store.SlotUse{"par": c.use, "seq": {Slots: 5}},
				waiting: map[string][]int64{"par": {40, 50}, "seq": {60}}, keys: map[string]bool{}}
			now := time.Unix(600, 0)
			for range 2 {
				if err := newSlotWake(s, now).Once(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if len(s.queued) != c.want {
				t.Fatalf("queued %d, want %d once per interval", len(s.queued), c.want)
			}
			if err := newSlotWake(s, now.Add(time.Minute)).Once(ctx); err != nil || len(s.queued) != 2*c.want {
				t.Fatalf("next interval queued %d, %v, want %d", len(s.queued), err, 2*c.want)
			}
		})
	}
}

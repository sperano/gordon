package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestModeOf: each mode a start can run in has its task mode, and any
// other mode is do, a mode the schema accepts.
func TestModeOf(t *testing.T) {
	for m, want := range map[profile.Mode]store.TaskMode{
		profile.ModeImplement: store.ModeDo, profile.ModeDiscuss: store.ModeDiscuss,
		profile.ModeOps: store.ModeOps, profile.ModeAWSApply: store.ModeAWSApply,
		profile.ModeAnsibleApply: store.ModeAnsibleApply, profile.ModeAnswer: store.ModeDo,
	} {
		if got := store.ModeOf(m); got != want {
			t.Errorf("ModeOf(%q) = %q, want %q", m, got, want)
		}
	}
}

// projections are the project-status actions queued on inbox row id, as
// key family/project.
func projections(t *testing.T, dbURL string, id int64) []string {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT key || ' ' || family || '/' || project FROM actions
		WHERE inbox_id = $1 AND kind = 'project-status' ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// statusOf is task 5's row status, "" when it has no row.
func statusOf(t *testing.T, s *store.Store) store.TaskStatus {
	t.Helper()
	_, row, err := s.TaskByVikunjaID(ctx, 5)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return row.Status
}

// ignored is a decision of task 5 whose one family ignores the delivery.
func ignored() route.Decision {
	return route.Decision{DeliveryKey: "k", RequestKey: "vikunja/task/5",
		Families: []route.FamilyDecision{{Family: run.VikunjaImplement, Project: "gordon", Outcome: route.Ignore,
			Reason: route.ReasonInProgress}}}
}

// TestCompleteChangesTheStatus: a decision's status change is written
// in its transaction when the row's status is one it changes from, and
// the new status is projected under its own family, the delivery's
// outcome staying the families'; a change from another status writes
// and projects nothing.
func TestCompleteChangesTheStatus(t *testing.T) {
	for _, c := range []struct {
		name       string
		from       []string
		want       store.TaskStatus
		projection []string
	}{
		{"from any", nil, store.StatusWaitingOnYou,
			[]string{"project-status:vikunja/task/5:waiting_on_you vikunja-projection/gordon"}},
		{"from running", []string{route.StatusQueued, route.StatusRunning}, store.StatusWaitingOnYou,
			[]string{"project-status:vikunja/task/5:waiting_on_you vikunja-projection/gordon"}},
		{"from review only", []string{route.StatusReview}, store.StatusRunning, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
			id := accept(t, s, "k")
			dec := ignored()
			dec.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou, From: c.from}
			got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec)
			if err != nil {
				t.Fatal(err)
			}
			if got.Outcome != route.Ignore {
				t.Fatalf("outcome %s, want the families' ignore", got.Outcome)
			}
			if st := statusOf(t, s); st != c.want {
				t.Fatalf("status %q, want %q", st, c.want)
			}
			if p := projections(t, dbURL, id); !slices.Equal(p, c.projection) {
				t.Fatalf("projections %v, want %v", p, c.projection)
			}
			if (got.Projection != nil) != (c.projection != nil) {
				t.Fatalf("recorded projection %+v, want one: %v", got.Projection, c.projection != nil)
			}
			var executed bool
			storetest.QueryRow(t, dbURL, `SELECT executed FROM decisions WHERE inbox_id = $1`, []any{id}, &executed)
			if executed != (c.projection != nil) {
				t.Fatalf("executed %v, want %v", executed, c.projection != nil)
			}
		})
	}
}

// TestCompleteProjectsWhatTheCardLacks: a decision's card that does not
// show the row's status gets it projected, changed or not; one that shows
// it gets nothing; a task without a row projects nothing.
func TestCompleteProjectsWhatTheCardLacks(t *testing.T) {
	for _, c := range []struct {
		name       string
		row        bool
		shown      string
		change     *route.StatusChange
		projection []string
	}{
		{"unshown", true, "", nil, []string{"project-status:vikunja/task/5:running vikunja-projection/gordon"}},
		{"stale", true, route.StatusBacklog, nil, []string{"project-status:vikunja/task/5:running vikunja-projection/gordon"}},
		{"shown", true, route.StatusRunning, nil, nil},
		{"shown, then changed", true, route.StatusRunning,
			&route.StatusChange{TaskID: 5, Status: route.StatusDone},
			[]string{"project-status:vikunja/task/5:done vikunja-projection/gordon"}},
		{"changed to what it shows", true, route.StatusDone,
			&route.StatusChange{TaskID: 5, Status: route.StatusDone}, nil},
		{"no row", false, "", nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			if c.row {
				syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
			}
			id := accept(t, s, "k")
			dec := ignored()
			dec.Card, dec.StatusChange = &route.Card{TaskID: 5, Shown: c.shown}, c.change
			if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
				t.Fatal(err)
			}
			if p := projections(t, dbURL, id); !slices.Equal(p, c.projection) {
				t.Fatalf("projections %v, want %v", p, c.projection)
			}
		})
	}
}

// TestStatusChangeSeedsANewRow: a seeded change of a task without a row
// creates it in the change's status (whatever it changes from), with the
// seed's project, title and mode and its project's default agent and
// effort; an unseeded one creates nothing.
func TestStatusChangeSeedsANewRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-opus",
		DefaultMode: store.ModeDo, DefaultEffort: "high", ConcurrencySlots: 1}}); err != nil {
		t.Fatal(err)
	}
	unseeded := ignored()
	unseeded.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning}
	accept(t, s, "k1")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, unseeded); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, s); st != "" {
		t.Fatalf("unseeded change created a row in %q", st)
	}
	id := accept(t, s, "k2")
	seeded := ignored()
	seeded.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning, From: []string{route.StatusReview},
		Seed: &route.TaskSeed{Project: "gordon", Title: "New", Mode: profile.ModeDiscuss}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, seeded); err != nil {
		t.Fatal(err)
	}
	_, row, err := s.TaskByVikunjaID(ctx, 5)
	want := store.TaskRow{VikunjaID: 5, Project: "gordon", Title: "New", Status: store.StatusRunning,
		Mode: store.ModeDiscuss, Agent: "claude-opus", Effort: "high"}
	if err != nil || row != want {
		t.Fatalf("row %+v, %v; want %+v", row, err, want)
	}
	if p, want := projections(t, dbURL, id), []string{"project-status:vikunja/task/5:running vikunja-projection/gordon"}; !slices.Equal(p, want) {
		t.Fatalf("projections %v, want %v", p, want)
	}
}

// TestDuplicateRequestChangesNoStatus: a second delivery of an owner
// request another delivery handled changes no status.
func TestDuplicateRequestChangesNoStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusWaitingOnYou))
	accept(t, s, "k1")
	second := accept(t, s, "k2")
	items, err := s.Claim(ctx, "w", 2, testTTL)
	if err != nil || len(items) != 2 {
		t.Fatalf("Claim = %d, %v", len(items), err)
	}
	if _, err := s.Complete(ctx, items[0].Lease, dispatch()); err != nil {
		t.Fatal(err)
	}
	dup := dispatch()
	dup.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning}
	got, err := s.Complete(ctx, items[1].Lease, dup)
	if err != nil {
		t.Fatal(err)
	}
	if got.StatusChange != nil || got.Projection != nil {
		t.Fatalf("duplicate kept change %+v, projection %+v", got.StatusChange, got.Projection)
	}
	if st := statusOf(t, s); st != store.StatusWaitingOnYou {
		t.Fatalf("status %q, want waiting_on_you", st)
	}
	if p := projections(t, dbURL, second); len(p) != 0 {
		t.Fatalf("projections %v, want none", p)
	}
}

// TestChangeRunStatus: a run's end changes its task's status once, the
// projection queued on the run generation's inbox row; a second telling
// changes and queues nothing more.
func TestChangeRunStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusRunning))
	id := accept(t, s, "k")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, ignored()); err != nil {
		t.Fatal(err)
	}
	c := route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou, From: []string{route.StatusQueued, route.StatusRunning}}
	for range 2 {
		if err := s.ChangeRunStatus(ctx, id, c); err != nil {
			t.Fatal(err)
		}
	}
	if st := statusOf(t, s); st != store.StatusWaitingOnYou {
		t.Fatalf("status %q, want waiting_on_you", st)
	}
	want := []string{"project-status:vikunja/task/5:waiting_on_you vikunja-projection/gordon"}
	if p := projections(t, dbURL, id); !slices.Equal(p, want) {
		t.Fatalf("projections %v, want %v", p, want)
	}
}

// TestCloseTasksKeepsAClosedStatus: a row already closed keeps the status
// its close set.
func TestCloseTasksKeepsAClosedStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusWontDo))
	if n, err := s.CloseTasks(ctx, []int64{5}, store.StatusDone); n != 0 || err != nil {
		t.Fatalf("CloseTasks = %d, %v; want nothing closed", n, err)
	}
	if st := statusOf(t, s); st != store.StatusWontDo {
		t.Fatalf("status %q, want wont_do", st)
	}
}

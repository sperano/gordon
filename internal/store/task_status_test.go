package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/transcript"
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

// TestModeOfCoversEveryLabelMode: every label mode the configuration
// has maps to a task mode of its own, never to the do fallback.
func TestModeOfCoversEveryLabelMode(t *testing.T) {
	lms := profile.Defaults().LabelModes()
	if len(lms) == 0 {
		t.Fatal("the configuration has no label mode")
	}
	for _, lm := range lms {
		if got := store.ModeOf(lm.Mode); got == store.ModeDo {
			t.Errorf("label mode %q falls back to %q", lm.Mode, got)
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
		Families: []route.FamilyDecision{{Family: run.TaskImplement, Project: "gordon", Outcome: route.Ignore,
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

// TestStatusChangeSeedsUnsettledProjectRow: a seeded change for a task of
// a project with no settings row creates the row with fix suggestions on
// (store.DefaultFixSuggestions) and no default agent or effort.
func TestStatusChangeSeedsUnsettledProjectRow(t *testing.T) {
	s, _ := storetest.Open(t)
	accept(t, s, "k1")
	seeded := ignored()
	seeded.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning,
		Seed: &route.TaskSeed{Project: "unsettled", Title: "New", Mode: profile.ModeDiscuss}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, seeded); err != nil {
		t.Fatal(err)
	}
	_, row, err := s.TaskByVikunjaID(ctx, 5)
	want := store.TaskRow{VikunjaID: 5, Project: "unsettled", Title: "New", Status: store.StatusRunning,
		Mode: store.ModeDiscuss, FixSuggestions: true}
	if err != nil || row != want {
		t.Fatalf("row %+v, %v; want %+v", row, err, want)
	}
}

// TestSeededChangeOnAnExistingRow: a seeded change of a task that has a
// row changes its status alone, from the statuses it names, and never
// rewrites the row's project, title, mode, agent or effort with the
// seed's.
func TestSeededChangeOnAnExistingRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	stored := taskRow(5, store.StatusRunning)
	stored.Agent, stored.Effort = "claude-opus", "high"
	syncAs(t, s, dbURL, stored)
	seed := &route.TaskSeed{Project: "other", Title: "Seeded", Mode: profile.ModeDiscuss}
	for i, c := range []struct {
		from []string
		want store.TaskStatus
	}{
		{[]string{route.StatusBacklog}, store.StatusRunning},
		{[]string{route.StatusRunning}, store.StatusReview},
	} {
		dec := ignored()
		dec.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusReview, From: c.from, Seed: seed}
		accept(t, s, fmt.Sprintf("k%d", i))
		if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
			t.Fatal(err)
		}
		want := stored
		want.Status = c.want
		if _, row, err := s.TaskByVikunjaID(ctx, 5); err != nil || row != want {
			t.Fatalf("from %v: row %+v, %v; want %+v", c.from, row, err, want)
		}
	}
}

// TestWithTaskStatus: fn runs holding the target's lock, with the row's
// status read on the lock's transaction, "" for a task without a row;
// fn's error is returned.
func TestWithTaskStatus(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusReview))
	other, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	const target = "vikunja/projection/vikunja/task/5"
	for id, want := range map[int64]store.TaskStatus{5: store.StatusReview, 6: ""} {
		err := s.WithTaskStatus(ctx, target, id, func(ctx context.Context, got store.TaskStatus) error {
			if got != want {
				t.Errorf("task %d: status %q, want %q", id, got, want)
			}
			var free bool
			if err := other.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`,
				"gordon-target:"+target).Scan(&free); err != nil {
				return err
			}
			if free {
				t.Errorf("task %d: the target lock was free while fn ran", id)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	boom := errors.New("boom")
	if err := s.WithTaskStatus(ctx, target, 5, func(context.Context, store.TaskStatus) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("WithTaskStatus = %v, want fn's error", err)
	}
}

// TestWithTaskStatusReadsAfterTheLock: a status committed while fn's
// caller waits for the target lock is the one fn sees.
func TestWithTaskStatusReadsAfterTheLock(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncAs(t, s, dbURL, taskRow(5, store.StatusReview))
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	const target = "vikunja/projection/vikunja/task/5"
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, "gordon-target:"+target); err != nil {
		t.Fatal(err)
	}
	got := make(chan store.TaskStatus, 1)
	done := make(chan error, 1)
	go func() {
		done <- s.WithTaskStatus(ctx, target, 5, func(_ context.Context, st store.TaskStatus) error {
			got <- st
			return nil
		})
	}()
	waitForLockWaiter(t, dbURL)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE vikunja_id = $1`, int64(5), string(store.StatusDone))
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, "gordon-target:"+target); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := <-got; st != store.StatusDone {
		t.Fatalf("status %q, want done (committed before the lock was released)", st)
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

// TestRunEndReviewIfPROpen: the end of a run that leaves its task in
// review while its agent pull request is open (ReviewIfPROpen) reads the
// newest pull request event of the task's transcript: opened or reopened
// puts the running task back in review, closed or merged since, or no
// pull request at all, leaves it waiting on the owner; without the flag
// an open pull request changes nothing.
func TestRunEndReviewIfPROpen(t *testing.T) {
	end := route.StatusChange{Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}, ReviewIfPROpen: true}
	for i, c := range []struct {
		name   string
		events []string
		flag   bool
		want   string
	}{
		{"opened", []string{transcript.PROpened}, true, route.StatusReview},
		{"reopened", []string{transcript.PROpened, transcript.PRClosed, transcript.PRReopened}, true, route.StatusReview},
		{"closed since", []string{transcript.PROpened, transcript.PRClosed}, true, route.StatusWaitingOnYou},
		{"merged since", []string{transcript.PROpened, transcript.PRMerged}, true, route.StatusWaitingOnYou},
		{"no pull request", nil, true, route.StatusWaitingOnYou},
		{"open without the flag", []string{transcript.PROpened}, false, route.StatusWaitingOnYou},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			task := int64(700 + i)
			seedSchedTask(t, dbURL, task, route.StatusRunning, 0)
			// Another task's open pull request is not this one's.
			storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, detail)
				VALUES ($1, 'github', 'pr_event', $2)`, task+100, transcript.PROpened)
			for _, e := range c.events {
				storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, detail)
					VALUES ($1, 'github', 'pr_event', $2)`, task, e)
			}
			// A later entry of another kind is no pull request event.
			storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, detail)
				VALUES ($1, 'gordon', 'run_event', 'succeeded')`, task)
			accept(t, s, "obs")
			inbox := claimOne(t, s, "w").ID
			change := end
			change.TaskID, change.ReviewIfPROpen = task, c.flag
			if err := s.ChangeRunStatus(ctx, inbox, change); err != nil {
				t.Fatal(err)
			}
			if got := taskStatus(t, dbURL, task); got != c.want {
				t.Errorf("status %s, want %s", got, c.want)
			}
		})
	}
}

// TestRunEndReviewIfPROpenFrom: the review the flag picks still applies
// only from the change's statuses: a task closed while its run ran
// stays closed.
func TestRunEndReviewIfPROpenFrom(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, 710, route.StatusDone, 0)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, detail)
		VALUES (710, 'github', 'pr_event', $1)`, transcript.PROpened)
	accept(t, s, "obs")
	inbox := claimOne(t, s, "w").ID
	if err := s.ChangeRunStatus(ctx, inbox, route.StatusChange{TaskID: 710, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}, ReviewIfPROpen: true}); err != nil {
		t.Fatal(err)
	}
	if got := taskStatus(t, dbURL, 710); got != route.StatusDone {
		t.Errorf("status %s, want done", got)
	}
}

// TestSeededChangeSpendsNoIDOnAnExistingRow: a seeded status change of a
// task that has a row draws no Gordon id, so the next task seeded takes
// the id right after its row's.
func TestSeededChangeSpendsNoIDOnAnExistingRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seed := &route.TaskSeed{Project: "gordon", Title: "New", Mode: profile.ModeDiscuss}
	for i, task := range []int64{5, 5, 5, 6} {
		dec := ignored()
		dec.StatusChange = &route.StatusChange{TaskID: task, Status: route.StatusRunning, Seed: seed}
		accept(t, s, fmt.Sprintf("k%d", i))
		if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := gordonIDOf(t, dbURL, 6), gordonIDOf(t, dbURL, 5)+1; got != want {
		t.Fatalf("task 6's Gordon id %d, want %d", got, want)
	}
}

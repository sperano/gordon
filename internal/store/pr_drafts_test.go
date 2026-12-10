package store_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const draftRepo = "sperano/vigie"

// drafted reads pull request n's draft record.
func drafted(t *testing.T, s *store.Store, n int) (time.Time, bool) {
	t.Helper()
	at, ok, err := s.Drafted(ctx, draftRepo, n)
	if err != nil {
		t.Fatal(err)
	}
	return at, ok
}

// TestDraftRecordRenewAndClear: each conversion attempt renews the
// record's time, and a clear deletes only the record of the time it
// read, never a newer one.
func TestDraftRecordRenewAndClear(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, ok := drafted(t, s, 4); ok {
		t.Fatal("a record before any conversion")
	}
	if err := s.MarkDrafted(ctx, draftRepo, 4); err != nil {
		t.Fatal(err)
	}
	first, ok := drafted(t, s, 4)
	if !ok {
		t.Fatal("no record after the conversion")
	}
	if err := s.MarkDrafted(ctx, draftRepo, 4); err != nil { // a retried attempt
		t.Fatal(err)
	}
	renewed, _ := drafted(t, s, 4)
	if !renewed.After(first) {
		t.Fatalf("renewed at %v, want after %v", renewed, first)
	}
	if err := s.ClearDrafted(ctx, draftRepo, 4, first); err != nil {
		t.Fatal(err)
	}
	if _, ok := drafted(t, s, 4); !ok {
		t.Fatal("an older read cleared the renewed record")
	}
	if err := s.ClearDrafted(ctx, draftRepo, 4, renewed); err != nil {
		t.Fatal(err)
	}
	if _, ok := drafted(t, s, 4); ok {
		t.Fatal("record kept after its clear")
	}
}

// TestObserveDraft: a fresh read clears the record of a merged or closed
// pull request, of a ready one only past the margin, and records a draft
// still carrying the retired label; the owner's own draft gets none.
func TestObserveDraft(t *testing.T) {
	s, _ := storetest.Open(t)
	future, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	cases := []struct {
		name   string
		record bool
		o      store.DraftObservation
		want   bool
	}{
		{"merged or closed", true, store.DraftObservation{Draft: true, ClearBefore: past}, false},
		{"ready by hand", true, store.DraftObservation{Open: true, ClearBefore: future}, false},
		{"ready, read racing the conversion", true, store.DraftObservation{Open: true, ClearBefore: past}, true},
		{"Gordon's draft", true, store.DraftObservation{Open: true, Draft: true, ClearBefore: future}, true},
		{"the owner's draft", false, store.DraftObservation{Open: true, Draft: true, ClearBefore: future}, false},
		{"retired label", false, store.DraftObservation{Open: true, Draft: true, Retired: true, ClearBefore: future}, true},
		{"retired label, recorded", true, store.DraftObservation{Open: true, Draft: true, Retired: true}, true},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := i + 1
			if c.record {
				if err := s.MarkDrafted(ctx, draftRepo, n); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := drafted(t, s, n)
			c.o.Repository, c.o.Number = draftRepo, n
			if err := s.ObserveDraft(ctx, c.o); err != nil {
				t.Fatal(err)
			}
			at, ok := drafted(t, s, n)
			if ok != c.want {
				t.Fatalf("record %v, want %v", ok, c.want)
			}
			if ok && c.record && !at.Equal(before) {
				t.Errorf("record time %v changed from %v", at, before)
			}
		})
	}
}

// seedFollowUp stores a follow-up run of pull request pr in project.
func seedFollowUp(t *testing.T, dbURL, name, project string, pr int, state string) {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('github', $1, 'issue_comment', '', '{}', '{}') RETURNING id`, []any{"seed/" + name}, &inbox)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state)
		VALUES ($1, 'pr-followup', $2, $3, jsonb_build_object('pr', $4::int), '{}', $5)`,
		name, project, inbox, pr, state)
}

// TestActiveFollowUps: another unfinished follow-up of the pull request
// in one of its projects is active; the run itself, a finished one, one
// of another pull request or of another project's are not.
func TestActiveFollowUps(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedFollowUp(t, dbURL, "self", "vigie", 4, "active")
	seedFollowUp(t, dbURL, "done", "vigie", 4, store.RunFinished)
	seedFollowUp(t, dbURL, "other-pr", "vigie", 5, "active")
	seedFollowUp(t, dbURL, "other-project", "gordon", 4, "active")
	if active, err := s.ActiveFollowUps(ctx, []string{"vigie"}, 4, "self"); err != nil || active {
		t.Fatalf("active %v %v, want none besides itself", active, err)
	}
	seedFollowUp(t, dbURL, "queued", "vigie", 4, "submitting")
	if active, err := s.ActiveFollowUps(ctx, []string{"vigie"}, 4, "self"); err != nil || !active {
		t.Fatalf("active %v %v, want the queued follow-up", active, err)
	}
}

// TestDraftGrants: the worker keeps the draft records; the receiver
// does not read them.
func TestDraftGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.MarkDrafted(ctx, draftRepo, 4); err != nil {
		t.Fatalf("worker MarkDrafted: %v", err)
	}
	if err := ws.MarkDrafted(ctx, draftRepo, 4); err != nil {
		t.Fatalf("worker MarkDrafted renewing: %v", err)
	}
	at, ok, err := ws.Drafted(ctx, draftRepo, 4)
	if err != nil || !ok {
		t.Fatalf("worker Drafted = %v %v", ok, err)
	}
	if err := ws.ObserveDraft(ctx, store.DraftObservation{Repository: draftRepo, Number: 5, Open: true, Draft: true,
		Retired: true}); err != nil {
		t.Fatalf("worker ObserveDraft: %v", err)
	}
	if err := ws.ClearDrafted(ctx, draftRepo, 4, at); err != nil {
		t.Fatalf("worker ClearDrafted: %v", err)
	}
	if _, err := ws.ActiveFollowUps(ctx, []string{"vigie"}, 4, ""); err != nil {
		t.Fatalf("worker ActiveFollowUps: %v", err)
	}
	if _, err := ws.StaleDrafts(ctx, []store.RepositoryProject{{Repository: draftRepo, Project: "vigie"}}, time.Minute); err != nil {
		t.Fatalf("worker StaleDrafts: %v", err)
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	if _, err := rconn.Exec(ctx, `SELECT 1 FROM pull_request_drafts`); !denied(err) {
		t.Errorf("receiver read = %v, want permission denied", err)
	}
}

// staleAge is how long ago a stale draft's follow-up finished and its
// record was written: past the grace.
const (
	staleGrace = 2 * time.Minute
	staleAge   = time.Hour
)

// seedEndedFollowUp stores a follow-up run of pull request pr in project
// in state with its last observed phase, updated age ago.
func seedEndedFollowUp(t *testing.T, dbURL, name, project string, pr int, state, phase string, age time.Duration) int64 {
	t.Helper()
	seedFollowUp(t, dbURL, name, project, pr, state)
	var inbox int64
	storetest.QueryRow(t, dbURL, `UPDATE runs SET phase = $2, updated_at = now() - make_interval(secs => $3)
		WHERE name = $1 RETURNING inbox_id`, []any{name, phase, age.Seconds()}, &inbox)
	return inbox
}

// seedDraft records pull request n of repo as Gordon's draft, age ago.
func seedDraft(t *testing.T, dbURL, repo string, n int, age time.Duration) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO pull_request_drafts (repository, number, drafted_at)
		VALUES ($1, $2, now() - make_interval(secs => $3))`, repo, n, age.Seconds())
}

// TestStaleDrafts: a draft whose follow-ups all finished, the latest not
// Failed, past the grace, is stale, with its latest run; the run whose
// Task the succeeded-task cleaner deleted before the observer saw it
// finish (finished, its last phase Running: sperano/gordon#110) is the
// regression case. A draft with a follow-up still unfinished, whose
// latest follow-up failed or finished within the grace, recorded within
// the grace, with no follow-up, or of a repository not configured, is
// not.
func TestStaleDrafts(t *testing.T) {
	s, dbURL := storetest.Open(t)
	// 1: the #110 case; its earlier follow-up is not the latest.
	seedDraft(t, dbURL, draftRepo, 1, staleAge)
	seedEndedFollowUp(t, dbURL, "pr1-old", "vigie", 1, store.RunFinished, "Succeeded", 2*staleAge)
	gone := seedEndedFollowUp(t, dbURL, "pr1-gone", "vigie", 1, store.RunFinished, "Running", staleAge)
	// 2: a cancelled follow-up after one whose mark-ready waited for it.
	seedDraft(t, dbURL, draftRepo, 2, staleAge)
	seedEndedFollowUp(t, dbURL, "pr2-first", "vigie", 2, store.RunFinished, "Succeeded", 2*staleAge)
	cancelled := seedEndedFollowUp(t, dbURL, "pr2-cancelled", "vigie", 2, store.RunFinished, store.PhaseCancelled, staleAge)
	// 3: another follow-up still queued, finished longer ago than none.
	seedDraft(t, dbURL, draftRepo, 3, staleAge)
	seedEndedFollowUp(t, dbURL, "pr3-done", "vigie", 3, store.RunFinished, "Succeeded", staleAge)
	seedEndedFollowUp(t, dbURL, "pr3-queued", "vigie", 3, "submitting", "", 2*staleAge)
	// 4: the latest follow-up failed; its notice says the draft stays.
	seedDraft(t, dbURL, draftRepo, 4, staleAge)
	seedEndedFollowUp(t, dbURL, "pr4-done", "vigie", 4, store.RunFinished, "Succeeded", 2*staleAge)
	seedEndedFollowUp(t, dbURL, "pr4-failed", "vigie", 4, store.RunFinished, "Failed", staleAge)
	// 5: finished within the grace: the observer's own mark-ready's.
	seedDraft(t, dbURL, draftRepo, 5, staleAge)
	seedEndedFollowUp(t, dbURL, "pr5-recent", "vigie", 5, store.RunFinished, "Succeeded", 0)
	// 6: recorded within the grace: a conversion still settling.
	seedDraft(t, dbURL, draftRepo, 6, 0)
	seedEndedFollowUp(t, dbURL, "pr6-done", "vigie", 6, store.RunFinished, "Succeeded", staleAge)
	// 7: no follow-up (a draft the previous release labelled).
	seedDraft(t, dbURL, draftRepo, 7, staleAge)
	// 8: the follow-up is another project's, not the repository's.
	seedDraft(t, dbURL, draftRepo, 8, staleAge)
	seedEndedFollowUp(t, dbURL, "pr8-elsewhere", "gordon", 8, store.RunFinished, "Succeeded", staleAge)
	// 9: a repository not configured.
	seedDraft(t, dbURL, "sperano/other", 9, staleAge)
	seedEndedFollowUp(t, dbURL, "pr9-other", "other", 9, store.RunFinished, "Succeeded", staleAge)

	got, err := s.StaleDrafts(ctx, []store.RepositoryProject{{Repository: draftRepo, Project: "vigie"},
		{Repository: "sperano/gordon", Project: "gordon"}}, staleGrace)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.StaleDraft{{Repository: draftRepo, Number: 1, Run: "pr1-gone", InboxID: gone, Project: "vigie"},
		{Repository: draftRepo, Number: 2, Run: "pr2-cancelled", InboxID: cancelled, Project: "vigie"}}
	if len(got) != len(want) {
		t.Fatalf("stale %+v, want %+v", got, want)
	}
	for i, w := range want {
		at, _ := drafted(t, s, w.Number)
		w.DraftedAt = at
		if g := got[i]; g.Repository != w.Repository || g.Number != w.Number || g.Run != w.Run ||
			g.InboxID != w.InboxID || g.Project != w.Project || !g.DraftedAt.Equal(w.DraftedAt) {
			t.Errorf("stale[%d] %+v, want %+v", i, g, w)
		}
	}
	none, err := s.StaleDrafts(ctx, nil, staleGrace)
	if err != nil || len(none) != 0 {
		t.Errorf("without projects %v %v, want none", none, err)
	}
}

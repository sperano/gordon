package ghlife

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
)

const (
	vigieRepo = "sperano/vigie"
	// followUp is the run a mark-ready is for, other another follow-up
	// of the same pull request.
	followUp = "vik-5-vigie-followup-4-cmt77"
	other    = "vik-5-vigie-followup-4-cmt78"
)

// fakeDrafts is the draft records and the follow-up runs still active,
// by pull request number; clock makes each record's time distinct.
type fakeDrafts struct {
	at     map[int]time.Time
	active []string
	clock  time.Time
	err    error
	clears int
}

func newDrafts() *fakeDrafts {
	return &fakeDrafts{at: map[int]time.Time{}, clock: time.Unix(1000, 0)}
}

func (f *fakeDrafts) MarkDrafted(_ context.Context, repo string, n int) error {
	if f.err != nil {
		return f.err
	}
	f.clock = f.clock.Add(time.Second)
	f.at[n] = f.clock
	return nil
}

func (f *fakeDrafts) Drafted(_ context.Context, repo string, n int) (time.Time, bool, error) {
	at, ok := f.at[n]
	return at, ok, f.err
}

func (f *fakeDrafts) ClearDrafted(_ context.Context, repo string, n int, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.clears++
	if f.at[n].Equal(at) {
		delete(f.at, n)
	}
	return nil
}

func (f *fakeDrafts) ActiveFollowUps(_ context.Context, projects []string, n int, except string) (bool, error) {
	if !slices.Contains(projects, "vigie") {
		return false, errors.New("pull request of no vigie project")
	}
	return slices.ContainsFunc(f.active, func(name string) bool { return name != except }), f.err
}

// draftExecutor is the executor with the draft records d and the run
// runs.
func draftExecutor(f *fakeGitHub, d *fakeDrafts, runs fakeRuns) *Executor {
	e, _ := executor(f, runs)
	e.Drafts, e.Projects = d, profiletest.Defaults().Projects
	return e
}

func convert(run string) action.Action {
	a := action.New(action.ConvertDraft, pr4, "")
	a.Detail = run
	return a
}

// TestConvertRecordsGordonsDraft: the conversion records the draft as
// Gordon's before its mutation, so one whose answer is lost is recorded
// too; a pull request already a draft (the owner's) is left alone and
// recorded nothing of.
func TestConvertRecordsGordonsDraft(t *testing.T) {
	f, d := newFake(t), newDrafts()
	e := draftExecutor(f, d, nil)
	f.failNext["draft"] = true
	if err := e.Execute(ctx, convert(followUp)); !outcome.IsAmbiguous(err) {
		t.Fatalf("a 500 after the conversion is %v, want ambiguous", err)
	}
	if ok, err := e.Recover(ctx, convert(followUp)); !ok || err != nil {
		t.Fatalf("recover %v %v, want the draft found", ok, err)
	}
	if _, ok := d.at[4]; !ok {
		t.Fatal("no draft record after the conversion")
	}
	owners, od := newFake(t), newDrafts()
	owners.draft = true
	if err := draftExecutor(owners, od, nil).Execute(ctx, convert(followUp)); err != nil {
		t.Fatal(err)
	}
	if len(owners.wrote()) != 0 || len(od.at) != 0 {
		t.Errorf("owner's draft: writes %v, records %v; want none", owners.wrote(), od.at)
	}
}

// TestConvertSkipsAFinishedRun: a conversion carried out after its run
// ended would leave a draft nobody marks ready: nothing is written.
func TestConvertSkipsAFinishedRun(t *testing.T) {
	f, d := newFake(t), newDrafts()
	e := draftExecutor(f, d, fakeRuns{followUp: {Name: followUp, State: store.RunFinished}})
	if err := e.Execute(ctx, convert(followUp)); err != nil {
		t.Fatal(err)
	}
	if len(f.wrote()) != 0 || len(d.at) != 0 {
		t.Errorf("writes %v, records %v; want none", f.wrote(), d.at)
	}
	e = draftExecutor(f, d, fakeRuns{followUp: {Name: followUp, State: "active"}})
	if err := e.Execute(ctx, convert(followUp)); err != nil || !f.draft {
		t.Fatalf("active run: %v, draft %v; want drafted", err, f.draft)
	}
}

// TestMarkReadyCases: a succeeded follow-up's mark-ready writes only to
// Gordon's own draft, when no other follow-up of the pull request is
// active, and clears the record unless a conversion renewed it.
func TestMarkReadyCases(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(*fakeGitHub, *fakeDrafts)
		writes  []string
		records bool
	}{
		{"Gordon's draft", func(f *fakeGitHub, d *fakeDrafts) { f.draft = true; d.at[4] = d.clock }, []string{"ready " + prNode}, false},
		{"the owner's draft: no record", func(f *fakeGitHub, _ *fakeDrafts) { f.draft = true }, nil, false},
		{"another follow-up active", func(f *fakeGitHub, d *fakeDrafts) {
			f.draft, d.at[4], d.active = true, d.clock, []string{followUp, other}
		}, nil, true},
		{"only this run active", func(f *fakeGitHub, d *fakeDrafts) {
			f.draft, d.at[4], d.active = true, d.clock, []string{followUp}
		}, []string{"ready " + prNode}, false},
		{"marked ready by hand", func(_ *fakeGitHub, d *fakeDrafts) { d.at[4] = d.clock }, nil, false},
		{"merged", func(f *fakeGitHub, d *fakeDrafts) { f.draft, f.prStateName, d.at[4] = true, "MERGED", d.clock }, nil, false},
		{"closed", func(f *fakeGitHub, d *fakeDrafts) { f.draft, f.prStateName, d.at[4] = true, "CLOSED", d.clock }, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, d := newFake(t), newDrafts()
			c.setup(f, d)
			e := draftExecutor(f, d, nil)
			for range 2 { // a redelivered run end writes nothing more
				if err := e.Execute(ctx, action.Ready(vigieRepo, 4, followUp)); err != nil {
					t.Fatal(err)
				}
			}
			if got := f.wrote(); !slices.Equal(got, c.writes) {
				t.Errorf("writes %v, want %v", got, c.writes)
			}
			if _, ok := d.at[4]; ok != c.records {
				t.Errorf("record %v, want %v", ok, c.records)
			}
		})
	}
}

// TestMarkReadyAmbiguousAndRenewed: a mark-ready whose answer is lost is
// recovered from the pull request (ready: record cleared), and a record a
// conversion renewed after the read stays for that conversion's run.
func TestMarkReadyAmbiguousAndRenewed(t *testing.T) {
	f, d := newFake(t), newDrafts()
	f.draft, d.at[4] = true, d.clock
	e := draftExecutor(f, d, nil)
	f.failNext["ready"] = true
	if err := e.Execute(ctx, action.Ready(vigieRepo, 4, followUp)); !outcome.IsAmbiguous(err) {
		t.Fatalf("a 500 after marking ready is %v, want ambiguous", err)
	}
	if ok, err := e.Recover(ctx, action.Ready(vigieRepo, 4, followUp)); !ok || err != nil {
		t.Fatalf("recover %v %v, want applied", ok, err)
	}
	if _, ok := d.at[4]; ok {
		t.Error("record kept after the pull request was found ready")
	}
	read := d.clock
	d.at[4] = read.Add(time.Minute) // a conversion renewed it
	if err := d.ClearDrafted(ctx, vigieRepo, 4, read); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.at[4]; !ok {
		t.Error("a renewed record was cleared by an older read")
	}
}

// TestMarkReadyWithoutRecordsDoesNothing: without a record store no pull
// request is marked ready.
func TestMarkReadyWithoutRecordsDoesNothing(t *testing.T) {
	f := newFake(t)
	f.draft = true
	e, _ := executor(f, nil)
	if err := e.Execute(ctx, action.Ready(vigieRepo, 4, followUp)); err != nil || len(f.wrote()) != 0 {
		t.Errorf("%v, writes %v; want none", err, f.wrote())
	}
}

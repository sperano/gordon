package worker

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakeBaseUpdates answers the branch updates recorded, a commit's
// parents, two refs' comparisons (by "base...head") and a head's check
// runs, and records what it was asked; fail names the read that fails.
type fakeBaseUpdates struct {
	updates  []route.BranchUpdate
	parents  []string
	compares map[string]Comparison
	checks   []event.CheckRun
	fail     string
	asked    []string
}

var errBaseRead = errors.New("read failed")

func (f *fakeBaseUpdates) answer(read string) error {
	f.asked = append(f.asked, read)
	if f.fail == read {
		return errBaseRead
	}
	return nil
}

func (f *fakeBaseUpdates) BranchUpdates(context.Context, string, int) ([]route.BranchUpdate, error) {
	return f.updates, f.answer("updates")
}

func (f *fakeBaseUpdates) Parents(_ context.Context, _, commit string) ([]string, error) {
	return f.parents, f.answer("parents " + commit)
}

func (f *fakeBaseUpdates) Compare(_ context.Context, _, base, head string) (Comparison, error) {
	return f.compares[base+"..."+head], f.answer("compare " + base + "..." + head)
}

func (f *fakeBaseUpdates) CheckRuns(_ context.Context, _, commit string) ([]event.CheckRun, error) {
	return f.checks, f.answer("checks " + commit)
}

// The commits of a branch update: the reviewed head, the base it merged
// and the merge, the pull request's fresh head.
const (
	updFrom  = "aaaa"
	updBase  = "bbbb"
	updMerge = "cccc"
)

// baseOnlyCompares are the comparisons of updMerge bringing in only
// updBase: updBase on main, the reviewed change, the same change on the
// base and the base's own change elsewhere.
func baseOnlyCompares() map[string]Comparison {
	own := []ChangedFile{{Filename: "a.go", Status: "modified", SHA: "f1"}}
	return map[string]Comparison{
		updBase + "...main":        {Status: compareAhead},
		updBase + "..." + updFrom:  {Files: own},
		updBase + "..." + updMerge: {Files: own},
		updFrom + "..." + updBase:  {Files: []ChangedFile{{Filename: "b.go", Status: "modified", SHA: "f2"}}},
	}
}

// baseOnlyReads are the reads of a push found to bring in only the base.
var baseOnlyReads = []string{"updates", "parents " + updMerge, "compare " + updBase + "...main",
	"compare " + updBase + "..." + updFrom, "compare " + updBase + "..." + updMerge,
	"compare " + updFrom + "..." + updBase, "checks " + updFrom}

func withCompare(key string, c Comparison) map[string]Comparison {
	m := baseOnlyCompares()
	m[key] = c
	return m
}

// freshPRs answers the fresh pull request at the merge's head, on main.
type freshPRs struct{ recordingPRs }

func (r *freshPRs) PullRequest(ctx context.Context, repo string, n int, files bool) (event.PullRequest, error) {
	pr, err := r.recordingPRs.PullRequest(ctx, repo, n, files)
	pr.HeadSHA, pr.BaseRef = updMerge, "main"
	return pr, err
}

// TestReadBaseUpdate pins how a synchronize's head is told to be
// Gordon's branch update: a merge commit whose first parent is a head
// Gordon recorded updating and whose second is on the base branch,
// changing nothing but what the reviewed head changed, read with that
// head's check runs; a pull request Gordon never updated costs no
// GitHub read.
func TestReadBaseUpdate(t *testing.T) {
	cfg := profiletest.Defaults()
	repo := cfg.Projects[0].Repository
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "synchronize", GitHub: &event.GitHub{Repository: repo,
		OnPullRequest: true, PullRequest: event.PullRequest{Number: 3, HeadRef: "feature", Author: "sperano"}}}
	updated := route.BranchUpdate{Sibling: 9, From: updFrom, Result: route.UpdateUpdated}
	current := route.BranchUpdate{Sibling: 9, From: updFrom, Result: route.UpdateCurrent}
	ups := []route.BranchUpdate{updated}
	merge := []string{updFrom, updBase}
	checks := []event.CheckRun{{ID: 1, Name: "review/pr-challenger"}}
	unreviewed := Comparison{Files: []ChangedFile{{Filename: "a.go", Status: "modified", SHA: "f1"},
		{Filename: "evil.go", Status: "added", SHA: "f9"}}}
	cases := []struct {
		name  string
		f     fakeBaseUpdates
		want  *route.BaseUpdate
		reads []string
	}{
		{"updated", fakeBaseUpdates{updates: ups, parents: merge, compares: baseOnlyCompares(), checks: checks},
			&route.BaseUpdate{From: updFrom, Checks: checks}, baseOnlyReads},
		{"never updated", fakeBaseUpdates{}, nil, []string{"updates"}},
		{"only current", fakeBaseUpdates{updates: []route.BranchUpdate{current}, parents: merge}, nil,
			[]string{"updates"}},
		{"other first parent", fakeBaseUpdates{updates: ups, parents: []string{updBase, updFrom}}, nil,
			[]string{"updates", "parents " + updMerge}},
		{"no merge commit", fakeBaseUpdates{updates: ups, parents: []string{updFrom}}, nil,
			[]string{"updates", "parents " + updMerge}},
		{"second parent off the base branch", fakeBaseUpdates{updates: ups, parents: merge,
			compares: withCompare(updBase+"...main", Comparison{Status: "diverged"})}, nil, baseOnlyReads[:3]},
		{"second parent is the base", fakeBaseUpdates{updates: ups, parents: merge, checks: checks,
			compares: withCompare(updBase+"...main", Comparison{Status: compareIdentical})},
			&route.BaseUpdate{From: updFrom, Checks: checks}, baseOnlyReads},
		{"unreviewed file", fakeBaseUpdates{updates: ups, parents: merge,
			compares: withCompare(updBase+"..."+updMerge, unreviewed)}, nil, baseOnlyReads[:6]},
		{"truncated listing", fakeBaseUpdates{updates: ups, parents: merge,
			compares: withCompare(updBase+"..."+updMerge, Comparison{Truncated: true})}, nil, baseOnlyReads[:5]},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := StateReader{Config: cfg, Tasks: &recordingTasks{}, PRs: &freshPRs{}, Linked: &fakeLinked{}, BaseUpdates: &c.f}
			st, err := r.Read(context.Background(), ev, replay.Ledger{})
			if err != nil {
				t.Fatal(err)
			}
			if (st.BaseUpdate == nil) != (c.want == nil) || c.want != nil &&
				(st.BaseUpdate.From != c.want.From || !slices.Equal(st.BaseUpdate.Checks, c.want.Checks)) {
				t.Errorf("base update %+v, want %+v", st.BaseUpdate, c.want)
			}
			if !slices.Equal(c.f.asked, c.reads) {
				t.Errorf("reads %v, want %v", c.f.asked, c.reads)
			}
		})
	}
	for _, failing := range baseOnlyReads {
		t.Run("failed "+failing, func(t *testing.T) {
			f := &fakeBaseUpdates{updates: ups, parents: merge, compares: baseOnlyCompares(), checks: checks, fail: failing}
			r := StateReader{Config: cfg, Tasks: &recordingTasks{}, PRs: &freshPRs{}, Linked: &fakeLinked{}, BaseUpdates: f}
			if _, err := r.Read(context.Background(), ev, replay.Ledger{}); !errors.Is(err, errBaseRead) {
				t.Errorf("err %v, want %v", err, errBaseRead)
			}
		})
	}
}

// TestBaseUpdateNotReadOnOpen: a pull request opened reads no branch
// update.
func TestBaseUpdateNotReadOnOpen(t *testing.T) {
	cfg := profiletest.Defaults()
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "opened", GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository,
		OnPullRequest: true, PullRequest: event.PullRequest{Number: 3, HeadRef: "feature", Author: "sperano"}}}
	f := &fakeBaseUpdates{}
	r := StateReader{Config: cfg, Tasks: &recordingTasks{}, PRs: &recordingPRs{}, Linked: &fakeLinked{}, BaseUpdates: f}
	if _, err := r.Read(context.Background(), ev, replay.Ledger{}); err != nil || f.asked != nil {
		t.Errorf("reads %v, %v; want none", f.asked, err)
	}
}

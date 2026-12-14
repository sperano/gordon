package worker

import (
	"context"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakeBaseUpdates answers the branch updates recorded, a commit's
// parents and a head's check runs, and records what it was asked.
type fakeBaseUpdates struct {
	updates []route.BranchUpdate
	parents []string
	checks  []event.CheckRun
	asked   []string
}

func (f *fakeBaseUpdates) BranchUpdates(context.Context, string, int) ([]route.BranchUpdate, error) {
	f.asked = append(f.asked, "updates")
	return f.updates, nil
}

func (f *fakeBaseUpdates) Parents(_ context.Context, _, commit string) ([]string, error) {
	f.asked = append(f.asked, "parents "+commit)
	return f.parents, nil
}

func (f *fakeBaseUpdates) CheckRuns(_ context.Context, _, commit string) ([]event.CheckRun, error) {
	f.asked = append(f.asked, "checks "+commit)
	return f.checks, nil
}

// TestReadBaseUpdate pins how a synchronize's head is told to be
// Gordon's branch update: a merge commit whose first parent is a head
// Gordon recorded updating, read with that head's check runs; a pull
// request Gordon never updated costs no GitHub read.
func TestReadBaseUpdate(t *testing.T) {
	cfg := profile.Defaults()
	repo := cfg.Projects[0].Repository
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "synchronize", GitHub: &event.GitHub{Repository: repo,
		OnPullRequest: true, PullRequest: event.PullRequest{Number: 3, HeadRef: "feature", Author: "sperano"}}}
	updated := route.BranchUpdate{Sibling: 9, From: "aaaa", Result: route.UpdateUpdated}
	current := route.BranchUpdate{Sibling: 9, From: "aaaa", Result: route.UpdateCurrent}
	checks := []event.CheckRun{{ID: 1, Name: "review/pr-challenger"}}
	cases := []struct {
		name  string
		f     fakeBaseUpdates
		want  *route.BaseUpdate
		reads []string
	}{
		{"updated", fakeBaseUpdates{updates: []route.BranchUpdate{updated}, parents: []string{"aaaa", "base"}, checks: checks},
			&route.BaseUpdate{From: "aaaa", Checks: checks}, []string{"updates", "parents ", "checks aaaa"}},
		{"never updated", fakeBaseUpdates{}, nil, []string{"updates"}},
		{"only current", fakeBaseUpdates{updates: []route.BranchUpdate{current}, parents: []string{"aaaa", "base"}}, nil,
			[]string{"updates"}},
		{"other first parent", fakeBaseUpdates{updates: []route.BranchUpdate{updated}, parents: []string{"base", "aaaa"}}, nil,
			[]string{"updates", "parents "}},
		{"no merge commit", fakeBaseUpdates{updates: []route.BranchUpdate{updated}, parents: []string{"aaaa"}}, nil,
			[]string{"updates", "parents "}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := StateReader{Config: cfg, Tasks: &recordingTasks{}, PRs: &recordingPRs{}, Linked: &fakeLinked{}, BaseUpdates: &c.f}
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
}

// TestBaseUpdateNotReadOnOpen: a pull request opened reads no branch
// update.
func TestBaseUpdateNotReadOnOpen(t *testing.T) {
	cfg := profile.Defaults()
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "opened", GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository,
		OnPullRequest: true, PullRequest: event.PullRequest{Number: 3, HeadRef: "feature", Author: "sperano"}}}
	f := &fakeBaseUpdates{}
	r := StateReader{Config: cfg, Tasks: &recordingTasks{}, PRs: &recordingPRs{}, Linked: &fakeLinked{}, BaseUpdates: f}
	if _, err := r.Read(context.Background(), ev, replay.Ledger{}); err != nil || f.asked != nil {
		t.Errorf("reads %v, %v; want none", f.asked, err)
	}
}

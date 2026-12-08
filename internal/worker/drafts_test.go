package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakeDraftRecords records the draft observations a read applies.
type fakeDraftRecords struct {
	seen []store.DraftObservation
	err  error
}

func (f *fakeDraftRecords) ObserveDraft(_ context.Context, o store.DraftObservation) error {
	f.seen = append(f.seen, o)
	return f.err
}

// TestPullRequestReadObservesItsDraft: each fresh pull request read
// reaches the draft records: open or not, draft or not, the retired
// follow-up label on a draft only, and a clear cut-off the margin before
// the read.
func TestPullRequestReadObservesItsDraft(t *testing.T) {
	cfg := profile.Defaults()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	labelled := []string{route.RetiredFollowUpLabel}
	cases := []struct {
		name string
		pr   event.PullRequest
		want store.DraftObservation
	}{
		{"ready", event.PullRequest{State: event.PullRequestOpen}, store.DraftObservation{Open: true}},
		{"owner's draft", event.PullRequest{State: event.PullRequestOpen, Draft: true},
			store.DraftObservation{Open: true, Draft: true}},
		{"retired label on a draft", event.PullRequest{State: event.PullRequestOpen, Draft: true, Labels: labelled},
			store.DraftObservation{Open: true, Draft: true, Retired: true}},
		{"retired label on a ready pull request", event.PullRequest{State: event.PullRequestOpen, Labels: labelled},
			store.DraftObservation{Open: true}},
		{"merged", event.PullRequest{State: "closed", Merged: true, Draft: true, Labels: labelled},
			store.DraftObservation{Draft: true, Retired: true}},
		{"closed", event.PullRequest{State: "closed"}, store.DraftObservation{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pr := c.pr
			pr.Repository, pr.Number = cfg.Projects[0].Repository, 3
			pr.Author, pr.HeadRef = cfg.Policy.GitHubOwner, "kelos/vikunja-5"
			d := &fakeDraftRecords{}
			r := StateReader{Config: cfg, PRs: fixedPRs{pr: pr}, Linked: &fakeLinked{}, Tasks: taskFive(), Drafts: d,
				Now: func() time.Time { return now }}
			if _, err := r.Read(context.Background(), prCommentEvent(cfg), replay.Ledger{}); err != nil {
				t.Fatal(err)
			}
			if len(d.seen) == 0 {
				t.Fatal("no draft observation")
			}
			got := d.seen[0]
			want := c.want
			want.Repository, want.Number, want.ClearBefore = cfg.Projects[0].Repository, 3, now.Add(-DraftClearMargin)
			if got != want {
				t.Errorf("observed %+v, want %+v", got, want)
			}
		})
	}
}

// TestPullRequestReadFailsOnADraftRecordError: a record that cannot be
// kept fails the read, retried, rather than leaving a stale record.
func TestPullRequestReadFailsOnADraftRecordError(t *testing.T) {
	cfg := profile.Defaults()
	pr := event.PullRequest{Repository: cfg.Projects[0].Repository, Number: 3, Author: cfg.Policy.GitHubOwner,
		State: event.PullRequestOpen, HeadRef: "kelos/vikunja-5"}
	boom := errors.New("boom")
	r := StateReader{Config: cfg, PRs: fixedPRs{pr: pr}, Linked: &fakeLinked{}, Tasks: taskFive(),
		Drafts: &fakeDraftRecords{err: boom}}
	if _, err := r.Read(context.Background(), prCommentEvent(cfg), replay.Ledger{}); !errors.Is(err, boom) {
		t.Errorf("read %v, want the record error", err)
	}
}

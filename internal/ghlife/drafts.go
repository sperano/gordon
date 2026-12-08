package ghlife

import (
	"context"
	"errors"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/store"
)

// Drafts is the part of the store the draft writes use: the draft
// records of the pull requests Gordon converted itself
// (pull_request_drafts) and the follow-up runs still active.
type Drafts interface {
	MarkDrafted(ctx context.Context, repository string, number int) error
	Drafted(ctx context.Context, repository string, number int) (time.Time, bool, error)
	ClearDrafted(ctx context.Context, repository string, number int, at time.Time) error
	ActiveFollowUps(ctx context.Context, projects []string, number int, except string) (bool, error)
}

// draftApplied: the pull request is a draft already, which the
// conversion leaves alone and records nothing of (the owner's draft, or
// an earlier follow-up's still recorded), or the run the conversion is
// for (its Detail) has already finished: drafting now would leave a draft
// its end can no longer mark ready.
func (e *Executor) draftApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	if done, err := e.runFinished(ctx, a.Detail); err != nil || done {
		return done, err
	}
	st, err := e.state(ctx, t, githubapp.Draft)
	return err == nil && st.Draft, err
}

// runFinished reports whether the named run is finished; no name, or a
// run the store does not have, is not.
func (e *Executor) runFinished(ctx context.Context, name string) (bool, error) {
	if name == "" || e.Runs == nil {
		return false, nil
	}
	r, err := e.Runs.RunInfo(ctx, name)
	if errors.Is(err, store.ErrUnknownRun) {
		return false, nil
	}
	return err == nil && r.State == store.RunFinished, err
}

const convertToDraft = `mutation($pull: ID!) { convertPullRequestToDraft(input: {pullRequestId: $pull}) { pullRequest { isDraft } } }`

// convertDraft records the draft as Gordon's, then converts the pull
// request: the record is written (its time renewed) before every attempt
// of the mutation, so one whose answer is lost is recorded all the same.
func (e *Executor) convertDraft(ctx context.Context, a action.Action, t Target) error {
	st, err := e.state(ctx, t, githubapp.Draft)
	if err != nil {
		return err
	}
	if e.Drafts != nil {
		if err := e.Drafts.MarkDrafted(ctx, t.FullName(), int(t.N)); err != nil {
			return err
		}
	}
	return e.W.GraphQL(ctx, t.Repo, githubapp.Draft, convertToDraft, map[string]any{"pull": st.ID}, nil, true)
}

// readyApplied reports nothing left to write for a mark-ready: no draft
// record (the owner's draft, or none), another follow-up of the pull
// request still active or queued (its end marks it ready, the record
// stays), or the pull request no longer a draft or no longer open (the
// record it read is cleared, no write). Checked at each attempt, not only
// when the run ended.
func (e *Executor) readyApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	at, ok, err := e.draftRecord(ctx, t)
	if err != nil || !ok {
		return !ok, err
	}
	active, err := e.Drafts.ActiveFollowUps(ctx, e.projectsOf(t.FullName()), int(t.N), a.Detail)
	if err != nil || active {
		return active, err
	}
	st, err := e.state(ctx, t, githubapp.Draft)
	if err != nil {
		return false, err
	}
	if st.Draft && st.Open {
		return false, nil
	}
	return true, e.Drafts.ClearDrafted(ctx, t.FullName(), int(t.N), at)
}

// draftRecord reads the pull request's draft record; none without a
// record store.
func (e *Executor) draftRecord(ctx context.Context, t Target) (time.Time, bool, error) {
	if e.Drafts == nil {
		return time.Time{}, false, nil
	}
	return e.Drafts.Drafted(ctx, t.FullName(), int(t.N))
}

const markReady = `mutation($pull: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $pull}) { pullRequest { isDraft } } }`

// markReady marks Gordon's draft ready for review, then clears the record
// it read; a record a conversion renewed meanwhile stays. A clear that
// fails is retried: the next attempt finds the pull request ready and
// clears it without a write.
func (e *Executor) markReady(ctx context.Context, _ action.Action, t Target) error {
	at, ok, err := e.draftRecord(ctx, t)
	if err != nil || !ok {
		return err
	}
	st, err := e.state(ctx, t, githubapp.Draft)
	if err != nil {
		return err
	}
	if err := e.W.GraphQL(ctx, t.Repo, githubapp.Draft, markReady, map[string]any{"pull": st.ID}, nil, true); err != nil {
		return err
	}
	return e.Drafts.ClearDrafted(ctx, t.FullName(), int(t.N), at)
}

// projectsOf are the names of the routing projects of repository: their
// follow-up runs are the pull request's.
func (e *Executor) projectsOf(repository string) []string {
	var out []string
	for _, p := range e.Projects {
		if p.Repository == repository {
			out = append(out, p.Name)
		}
	}
	return out
}

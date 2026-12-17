package worker

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/upstream"
)

// TestStateReaderReadsACompleteChainsParents pins that a chain whose
// subtasks are all done also gets its parents read (the router closes a
// nested one), one with a subtask open or none at all does not, and a failed parent read
// leaves the whole state unread (the router retries).
func TestStateReaderReadsACompleteChainsParents(t *testing.T) {
	chain := event.Task{ID: 1, ProjectID: 3, Labels: []string{"chain"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2}}, Parents: []event.Related{{ID: 7}}}}
	tasks := &fakeTasks{tasks: map[int64]event.Task{1: chain, 2: {ID: 2, Done: true},
		7: {ID: 7, Labels: []string{"chain"}}}}
	sr := StateReader{Config: profile.Defaults(), Tasks: tasks, Thread: tasks}
	st, err := sr.Read(context.Background(), chainUpdate(1), chainRunning)
	if err != nil || st.Task == nil || !st.ParentsRead || len(st.Parents) != 1 || st.Parents[0].ID != 7 ||
		!st.Parents[0].HasLabel("chain") {
		t.Fatalf("complete chain state %+v (%v), want its parent read", st, err)
	}
	tasks.tasks[2] = event.Task{ID: 2}
	st, err = sr.Read(context.Background(), chainUpdate(1), chainRunning)
	if err != nil || st.Task == nil || st.ParentsRead || st.Parents != nil {
		t.Fatalf("open chain state %+v (%v), want no parents read", st, err)
	}
	tasks.tasks[2] = event.Task{ID: 2, Done: true}
	delete(tasks.tasks, 7)
	st, err = sr.Read(context.Background(), chainUpdate(1), chainRunning)
	var ue *upstream.Error
	if st.Task != nil || st.ParentsRead || !errors.As(err, &ue) || ue.Class != upstream.NotFound {
		t.Fatalf("missing parent: state %+v, err %v, want no state and the not-found read", st, err)
	}
	// A chain with no subtasks is not complete: its missing parent is
	// never read, so the router decides no-tasks.
	empty := chain
	empty.Relations.Subtasks = nil
	tasks.tasks[1] = empty
	st, err = sr.Read(context.Background(), chainUpdate(1), chainRunning)
	if err != nil || st.Task == nil || st.ParentsRead || st.Parents != nil || len(st.Subtasks) != 0 {
		t.Fatalf("empty chain state %+v (%v), want its parents unread", st, err)
	}
}

// fakeReviews answers whether a review has inline comments, or fails.
type fakeReviews struct {
	inline bool
	err    error
	reads  []int64
}

func (f *fakeReviews) ReviewHasComments(_ context.Context, _ string, _ int, review int64) (bool, error) {
	f.reads = append(f.reads, review)
	return f.inline, f.err
}

// closedState is GitHub's state of a closed pull request.
const closedState = "closed"

// fixedPRs returns pr, or fails with err.
type fixedPRs struct {
	pr  event.PullRequest
	err error
}

func (f fixedPRs) PullRequest(context.Context, string, int, bool) (event.PullRequest, error) {
	return f.pr, f.err
}

// TestStateReaderReadsAnImplicitReviewsInlineComments: an owner's
// bodyless review on a fresh agent PR (a task branch; a variant label
// alone makes none) is read for its inline comments while implicit
// requests are on; a failed or missing reader leaves them unread.
func TestStateReaderReadsAnImplicitReviewsInlineComments(t *testing.T) {
	cfg := profile.Defaults()
	cfg.Policy.ImplicitRequests = true
	ev := event.Event{Kind: event.GitHubReview, Action: "submitted", Actor: cfg.Policy.GitHubOwner, RequestKey: "github/req/88",
		GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository, OnPullRequest: true, CommentKind: event.CommentKindReview,
			CommentID: 88, PullRequest: event.PullRequest{Number: 3}}}
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-7"}}
	reviews := &fakeReviews{inline: true}
	st, err := StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: agent, Reviews: reviews}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.PullRequest == nil || st.ReviewInline == nil || !*st.ReviewInline || len(reviews.reads) != 1 || reviews.reads[0] != 88 {
		t.Fatalf("state %+v (%v), reads %v; want review 88's inline comments read", st, err, reviews.reads)
	}
	labelled := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "feature", Labels: []string{"kelos:" + cfg.DefaultVariant}}}
	reviews = &fakeReviews{inline: true}
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: labelled, Reviews: reviews}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.ReviewInline != nil || len(reviews.reads) != 0 {
		t.Errorf("label-only PR: state %+v (%v), reads %v; want no inline read", st, err, reviews.reads)
	}
	down := errors.New("github down")
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: agent, Reviews: &fakeReviews{err: down}}.Read(context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, down) || st.ReviewInline != nil || st.PullRequest == nil {
		t.Errorf("failing reader: state %+v, %v; want the PR, no inline comments and the error", st, err)
	}
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: agent}.Read(context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, errNoReviews) || st.ReviewInline != nil {
		t.Errorf("no reader: state %+v, %v; want errNoReviews", st, err)
	}
	reviews = &fakeReviews{inline: true}
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: &recordingPRs{}, Reviews: reviews}.Read(context.Background(), ev,
		replay.Ledger{Requests: []string{"github/req/88"}})
	if err != nil || st.PullRequest != nil || len(reviews.reads) != 0 {
		t.Errorf("handled request: state %+v, %v, reads %v; want nothing read", st, err, reviews.reads)
	}
}

// TestStateReaderSkipsTheInlineReadOffAnAgentPR: an owner's bodyless
// review is not read for its inline comments when the fresh pull request
// is no agent PR, hand-opened or closed (the router ignores it without
// them), or is unread (the router retries for the PR), so a failing
// inline read cannot retry it.
func TestStateReaderSkipsTheInlineReadOffAnAgentPR(t *testing.T) {
	cfg := profile.Defaults()
	cfg.Policy.ImplicitRequests = true
	ev := event.Event{Kind: event.GitHubReview, Action: "submitted", Actor: cfg.Policy.GitHubOwner, RequestKey: "github/req/88",
		GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository, OnPullRequest: true, CommentKind: event.CommentKindReview,
			CommentID: 88, PullRequest: event.PullRequest{Number: 3}}}
	down := errors.New("github down")
	byHand := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "feature"}}
	reviews := &fakeReviews{err: down}
	st, err := StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: byHand, Reviews: reviews}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.PullRequest == nil || st.ReviewInline != nil || len(reviews.reads) != 0 {
		t.Errorf("hand-opened PR: state %+v, %v, reads %v; want the PR and no inline read", st, err, reviews.reads)
	}
	closedAgent := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: closedState,
		HeadRef: "kelos/task-7"}}
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: closedAgent, Reviews: reviews}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.PullRequest == nil || st.ReviewInline != nil || len(reviews.reads) != 0 {
		t.Errorf("closed agent PR: state %+v, %v, reads %v; want the PR and no inline read", st, err, reviews.reads)
	}
	unread := errors.New("pr unavailable")
	st, err = StateReader{Config: cfg, Refs: sevenIsFive(), Linked: &fakeLinked{}, Tasks: taskFive(), PRs: fixedPRs{err: unread}, Reviews: reviews}.Read(context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, unread) || errors.Is(err, down) || st.ReviewInline != nil || len(reviews.reads) != 0 {
		t.Errorf("unread PR: state %+v, %v, reads %v; want the PR error alone", st, err, reviews.reads)
	}
}

// TestStateReaderWithoutAThreadLeavesTheChainUnread: a chain's notices
// are read from the task's thread; without a thread reader the chain is
// left unread (the router retries), as with a failed read.
func TestStateReaderWithoutAThreadLeavesTheChainUnread(t *testing.T) {
	chain := event.Task{ID: 1, ProjectID: 3, Labels: []string{"chain"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2}}}}
	tasks := &fakeTasks{tasks: map[int64]event.Task{1: chain, 2: {ID: 2}}}
	st, err := StateReader{Config: profile.Defaults(), Tasks: tasks}.Read(context.Background(), chainUpdate(1), chainRunning)
	if st.Task != nil || !errors.Is(err, errNoThread) {
		t.Fatalf("state %+v, err %v; want no state and %v", st, err, errNoThread)
	}
	tasks.down = true
	st, err = StateReader{Config: profile.Defaults(), Tasks: noThreadTasks{tasks}, Thread: tasks}.Read(context.Background(),
		chainUpdate(1), chainRunning)
	var ue *upstream.Error
	if st.Task != nil || !errors.As(err, &ue) || ue.Class != upstream.Unavailable {
		t.Fatalf("thread down: state %+v, err %v; want no state and the unavailable read", st, err)
	}
}

// noThreadTasks reads tasks from f whatever its outage, which only its
// thread reads see.
type noThreadTasks struct{ f *fakeTasks }

func (n noThreadTasks) Task(ctx context.Context, id int64) (event.Task, error) {
	n.f.mu.Lock()
	t, ok := n.f.tasks[id]
	n.f.mu.Unlock()
	if !ok {
		return event.Task{}, &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.NotFound, Status: 404}
	}
	return t, nil
}

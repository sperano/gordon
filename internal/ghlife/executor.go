package ghlife

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/worker"
)

// Executor performs the GitHub actions (the outbox's Executor).
type Executor struct {
	W      *Writer
	Policy profile.Policy
	Runs   lifecycle.Runs
	Lock   lifecycle.Locker
	// Notices records the notices' posts.
	Notices NoticeLog
	// Links make the task page link of a private repository's notices;
	// Namespace is the Kelos namespace a failure notice's retry names.
	Links     lifecycle.Links
	Namespace string
	// Messages reads a failed run's Task status message for its notice
	// (nil: none).
	Messages lifecycle.TaskMessages
	// Limits reads a stopped run's limit for its gave-up notice (nil:
	// none); MaxRestarts is the restarts it names (0: the default).
	Limits      lifecycle.TaskLimits
	MaxRestarts int
	// Tasks posts a refused merge's notice on its task (nil: a refused
	// merge fails).
	Tasks worker.Executor
	// Drafts keeps the draft records: a conversion records its draft,
	// and a mark-ready reads it, with the follow-ups still active (nil:
	// nothing is recorded and no pull request is marked ready).
	Drafts Drafts
	// Projects locate a pull request's projects (their follow-up runs).
	Projects []profile.Project
	// Siblings records the sibling trial merges and branch updates (nil:
	// they fail); Bounds holds them back as the conflict runs' bounds do
	// (nil: unbounded).
	Siblings SiblingMerges
	Bounds   *ConflictBounds
	// Resolutions records the speculative resolutions of sibling pull
	// requests (nil: their writes fail); Kick, when set, asks for a
	// conflict scan of a repository's base branch once one falls back
	// (ConflictReconciler.Kick).
	Resolutions SiblingResolutions
	Kick        func(repo, branch string)
}

// handler is one kind: applied checks whether the write is already
// there (nothing left to do), write makes it.
type handler struct {
	applied func(ctx context.Context, a action.Action, t Target) (bool, error)
	write   func(ctx context.Context, a action.Action, t Target) error
}

func (e *Executor) handler(k action.Kind) (handler, bool) {
	switch k {
	case action.React:
		return handler{e.reactApplied, e.react}, true
	case action.AddLabel:
		return handler{retiredDraftLabel, nil}, true
	case action.ConvertDraft:
		return handler{e.draftApplied, e.convertDraft}, true
	case action.MarkReady:
		return handler{e.readyApplied, e.markReady}, true
	case action.RemoveLabel:
		return handler{e.unlabelApplied, e.removeLabel}, true
	case action.SkippedChecks:
		return handler{e.checkApplied, e.postCheck}, true
	case action.ReviewCheck:
		return handler{e.reviewCheckApplied, e.completeReviewCheck}, true
	case action.PostNotice:
		return handler{e.noticeApplied, e.postNotice}, true // checks again under the target lock
	case action.MergePullRequest:
		return handler{e.mergeApplied, e.merge}, true
	case action.MergeNow:
		return handler{e.mergeApplied, e.mergeNow}, true
	case action.ClosePullRequest:
		return handler{e.closeApplied, e.closePull}, true
	case action.TrialMerge:
		return handler{e.trialApplied, e.trialMerge}, true
	case action.UpdateBranch:
		return handler{e.updateApplied, e.updateBranch}, true
	case action.SiblingResolve:
		return handler{e.resolveApplied, e.resolve}, true
	case action.SiblingReplay:
		return handler{e.settledApplied, e.replay}, true
	case action.SiblingDiscard:
		return handler{e.settledApplied, e.discard}, true
	}
	return handler{}, false
}

// Execute makes the write unless it is already there.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	h, ok := e.handler(a.Kind)
	if !ok {
		return outcome.Permanent(fmt.Errorf("no GitHub writer for %s", a.Kind))
	}
	t, err := ParseTarget(a)
	if err != nil {
		return err
	}
	done, err := h.applied(ctx, a, t)
	if err != nil || done {
		return err
	}
	return h.write(ctx, a, t)
}

// Recover reports whether the write is there.
func (e *Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	h, ok := e.handler(a.Kind)
	if !ok {
		return false, nil
	}
	t, err := ParseTarget(a)
	if err != nil {
		return false, err
	}
	return h.applied(ctx, a, t)
}

func pullTarget(a action.Action, t Target) error {
	if t.Kind != "pull" {
		return outcome.Permanent(fmt.Errorf("%s needs a pull request target: %s", a.Kind, a.Target))
	}
	return nil
}

// reactions maps the router's reaction names to GraphQL's content.
var reactions = map[string]string{"eyes": "EYES"}

const reactedQuery = `query($id: ID!) { node(id: $id) { ... on Reactable { reactionGroups { content viewerHasReacted } } } }`

const addReaction = `mutation($subject: ID!, $content: ReactionContent!) { addReaction(input: {subjectId: $subject, content: $content}) { reaction { content } } }`

func reaction(a action.Action) (string, error) {
	content, ok := reactions[a.Value]
	if !ok || a.Detail == "" {
		return "", outcome.Permanent(fmt.Errorf("reaction %q on node %q", a.Value, a.Detail))
	}
	return content, nil
}

// reactApplied reports the App's reaction on the comment's or review's
// node (its Detail): addReaction is a no-op once it is there.
func (e *Executor) reactApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	content, err := reaction(a)
	if err != nil {
		return false, err
	}
	var out struct {
		Node *struct {
			ReactionGroups []reactionGroup `json:"reactionGroups"`
		} `json:"node"`
	}
	if err := e.W.GraphQL(ctx, t.Repo, githubapp.PullRequests, reactedQuery, map[string]any{"id": a.Detail}, &out, false); err != nil {
		return false, err
	}
	if out.Node == nil {
		return false, outcome.Permanent(fmt.Errorf("no reactable node %s", a.Detail))
	}
	return slices.ContainsFunc(out.Node.ReactionGroups, func(g reactionGroup) bool {
		return g.Content == content && g.ViewerHasReacted
	}), nil
}

type reactionGroup struct {
	Content          string `json:"content"`
	ViewerHasReacted bool   `json:"viewerHasReacted"`
}

func (e *Executor) react(ctx context.Context, a action.Action, t Target) error {
	content, _ := reaction(a)
	return e.W.GraphQL(ctx, t.Repo, githubapp.PullRequests, addReaction,
		map[string]any{"subject": a.Detail, "content": content}, nil, true)
}

const prStateQuery = `query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { ` +
	`pullRequest(number: $number) { id isDraft state labels(first: 100) { nodes { name } } } } }`

// prOpen is GraphQL's PullRequestState of an open pull request (the
// others are CLOSED and MERGED).
const prOpen = "OPEN"

// prState is a pull request's draft flag, whether it is open, and its
// labels (github_reactor.PULL_REQUEST_STATE).
type prState struct {
	ID     string
	Draft  bool
	Open   bool
	Labels []string
}

func (e *Executor) state(ctx context.Context, t Target, perms map[string]string) (prState, error) {
	var out struct {
		Repository *struct {
			PullRequest *struct {
				ID      string `json:"id"`
				IsDraft bool   `json:"isDraft"`
				State   string `json:"state"`
				Labels  struct {
					Nodes []struct {
						Name string `json:"name"`
					} `json:"nodes"`
				} `json:"labels"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": t.Owner, "name": t.Name, "number": t.N}
	if err := e.W.GraphQL(ctx, t.Repo, perms, prStateQuery, vars, &out, false); err != nil {
		return prState{}, err
	}
	if out.Repository == nil || out.Repository.PullRequest == nil {
		return prState{}, outcome.Permanent(fmt.Errorf("pull request %s#%d not found", t.FullName(), t.N))
	}
	pr := out.Repository.PullRequest
	st := prState{ID: pr.ID, Draft: pr.IsDraft, Open: pr.State == prOpen}
	for _, l := range pr.Labels.Nodes {
		st.Labels = append(st.Labels, l.Name)
	}
	return st, nil
}

// retiredDraftLabel is an add-label on a pull request: only the draft
// label of a follow-up, which Gordon no longer adds (the follow-up
// converts its pull request to a draft directly). One queued by an
// earlier release is done without a write, so the draft conversion
// waiting for it still runs.
func retiredDraftLabel(_ context.Context, a action.Action, t Target) (bool, error) {
	return true, pullTarget(a, t)
}

func (e *Executor) unlabelApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	st, err := e.state(ctx, t, githubapp.PullRequests)
	return err == nil && !slices.Contains(st.Labels, a.Value), err
}

// removeLabel removes the label; one the PR lacks is no error
// (cap_review_rounds.GitHub.remove_label).
func (e *Executor) removeLabel(ctx context.Context, a action.Action, t Target) error {
	p := path("repos", t.Owner, t.Name, "issues", fmt.Sprint(t.N), "labels", a.Value)
	err := e.W.REST(ctx, t.Repo, githubapp.PullRequests, http.MethodDelete, p, nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// checkSpec parses a skipped check's value, <check>@<head sha>.
func checkSpec(a action.Action) (string, string, error) {
	i := strings.LastIndex(a.Value, "@")
	if i <= 0 || i == len(a.Value)-1 {
		return "", "", outcome.Permanent(fmt.Errorf("skipped check %q", a.Value))
	}
	return a.Value[:i], a.Value[i+1:], nil
}

// checkApplied: a skipped run of that check is on the head already. A
// redelivery to the reactor posted it again; GitHub keeps the latest run
// of a name, so one is enough. A run that concluded otherwise (a failed
// review) is no skip: the skip is posted over it.
func (e *Executor) checkApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	check, sha, err := checkSpec(a)
	if err != nil {
		return false, err
	}
	var out struct {
		CheckRuns []checkRun `json:"check_runs"`
	}
	p := path("repos", t.Owner, t.Name, "commits", sha, "check-runs") + "?check_name=" + url.QueryEscape(check)
	if err := e.W.REST(ctx, t.Repo, githubapp.Checks, http.MethodGet, p, nil, &out); err != nil {
		return false, err
	}
	return slices.ContainsFunc(out.CheckRuns, func(r checkRun) bool {
		return r.Status == checkCompleted && r.Conclusion == checkSkipped
	}), nil
}

type checkRun struct {
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// A posted skip: a finished check run concluded skipped.
const (
	checkCompleted = "completed"
	checkSkipped   = "skipped"
)

// postCheck posts review_skip.check_run_body.
func (e *Executor) postCheck(ctx context.Context, a action.Action, t Target) error {
	check, sha, _ := checkSpec(a)
	kind, value, ok := strings.Cut(a.Detail, ":")
	if !ok || value == "" {
		return outcome.Permanent(fmt.Errorf("skipped check reason %q", a.Detail))
	}
	body := map[string]any{"name": check, "head_sha": sha, "status": checkCompleted, "conclusion": checkSkipped,
		"output": map[string]string{"title": "Not reviewed", "summary": SkippedSummary(check, kind, value)}}
	return e.W.REST(ctx, t.Repo, githubapp.Checks, http.MethodPost, path("repos", t.Owner, t.Name, "check-runs"), body, nil)
}

// SkippedSummary is review_skip.check_run_body's summary; a "base" kind
// is a branch update's push, carrying the reviewed head's check. A "label" kind
// is a skip an earlier release queued for a `kelos:no-review` PR.
func SkippedSummary(check, kind, value string) string {
	if kind == "base" {
		return fmt.Sprintf("This push only brought in the base branch, and `%s` passed on the reviewed head `%s`. "+
			"This check is skipped so that the required `%s` check does not hold the merge.", check, notice.ShortSHA(value), check)
	}
	which := fmt.Sprintf("labelled `%s`", value)
	switch kind {
	case "author":
		which = fmt.Sprintf("opened by `%s`", value)
	case "branch":
		which = fmt.Sprintf("from a `%s` branch", value)
	}
	return fmt.Sprintf("Pull requests %s are not reviewed. This check is skipped so that the required `%s` check does not hold the merge.",
		which, check)
}

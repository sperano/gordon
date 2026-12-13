package route_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

type prOpts struct {
	action, author, head, headRepo string
	sha                            string // the delivery's head; defaults to the fresh PR's
	draft, merged                  bool
	labels                         []string
}

func prEvent(t *testing.T, o prOpts) event.Delivery {
	labels := []map[string]any{}
	for _, l := range o.labels {
		labels = append(labels, map[string]any{"name": l})
	}
	if o.headRepo == "" {
		o.headRepo = repo
	}
	if o.sha == "" {
		o.sha = freshHead
	}
	state := "open"
	if o.action == "closed" {
		state = "closed"
	}
	return ghDelivery(t, "pull_request", map[string]any{"action": o.action, "sender": map[string]any{"login": o.author},
		"pull_request": map[string]any{"number": 4, "state": state, "draft": o.draft, "merged": o.merged,
			"user": map[string]any{"login": o.author}, "labels": labels, "base": map[string]any{"ref": "main"},
			"head": map[string]any{"ref": o.head, "sha": o.sha, "repo": map[string]any{"full_name": o.headRepo}}}})
}

// freshHead is openPR's head; oldHead is a head pushed over since.
const (
	freshHead = "abc12345"
	oldHead   = "0ld01234"
)

// reviewDispatch is one reviewer's submission and the supersede of the
// older heads' reviews that waits for it.
var reviewDispatch = []string{"submit-task:kelos/kelos-agents/grdn-7-vigie-challenger-4-abc12345",
	"supersede-reviews:kelos/kelos-agents/grdn-7-vigie-challenger-4-abc12345"}

func TestReviewGates(t *testing.T) {
	r := router()
	open := withLinked(route.State{PullRequest: openPR()})
	labelled := withLinked(route.State{PullRequest: openPR("kelos:no-review")})
	closed := withLinked(route.State{PullRequest: &event.PullRequest{Repository: repo, Number: 4, State: "closed", Author: "sperano", HeadSHA: "abc12345"}})
	drafted := withLinked(route.State{PullRequest: &event.PullRequest{Repository: repo, Number: 4, State: "open", Author: "sperano", Draft: true, HeadSHA: "abc12345"}})
	byStranger, byRenovate := openPR(), openPR()
	byStranger.Author, byRenovate.Author = "mallory", "renovate[bot]"
	skipped := []string{"post-skipped-checks:github/sperano/vigie/pull/4:review/pr-challenger@abc12345"}
	cases := []struct {
		name    string
		o       prOpts
		st      route.State
		outcome route.Outcome
		reason  string
		actions []string
	}{
		{"draft", prOpts{action: "opened", author: "sperano", head: "feature", draft: true}, open, route.Ignore, route.ReasonDraft, nil},
		{"stranger", prOpts{action: "opened", author: "mallory", head: "feature"}, withLinked(route.State{PullRequest: byStranger}),
			route.Reject, route.ReasonAuthorNotAllowed, nil},
		{"fresh author not allowed", prOpts{action: "opened", author: "sperano", head: "feature"}, withLinked(route.State{PullRequest: byStranger}),
			route.Reject, route.ReasonAuthorNotAllowed, nil},
		{"fresh author allowed", prOpts{action: "opened", author: "mallory", head: "feature"}, open,
			route.Dispatch, "", reviewDispatch},
		{"fresh skip author", prOpts{action: "opened", author: "sperano", head: "feature"}, withLinked(route.State{PullRequest: byRenovate}),
			route.Act, route.ReasonSkipAuthor, skipped},
		{"image-build", prOpts{action: "ready_for_review", author: "sperano", head: "image-build/x"},
			open, route.Act, route.ReasonSkipBranch, skipped},
		{"onboard", prOpts{action: "opened", author: "sperano", head: "onboard/x"},
			open, route.Act, route.ReasonSkipBranch, skipped},
		{"onboard, labelled", prOpts{action: "synchronize", author: "sperano", head: "onboard/x", labels: []string{"kelos:no-review"}},
			labelled, route.Act, route.ReasonSkipBranch, skipped},
		{"fork image-build", prOpts{action: "opened", author: "sperano", head: "image-build/x", headRepo: "fork/vigie"},
			open, route.Dispatch, "", reviewDispatch},
		{"prefix inside the branch", prOpts{action: "opened", author: "sperano", head: "feature/image-build/x"},
			open, route.Dispatch, "", reviewDispatch},
		{"labelled other branch", prOpts{action: "opened", author: "sperano", head: "feature", labels: []string{"kelos:no-review"}},
			labelled, route.Dispatch, "", reviewDispatch},
		{"stranger on image-build", prOpts{action: "opened", author: "mallory", head: "image-build/x"},
			withLinked(route.State{PullRequest: byStranger}), route.Reject, route.ReasonAuthorNotAllowed, nil},
		{"image-build draft", prOpts{action: "opened", author: "sperano", head: "image-build/x", draft: true},
			open, route.Ignore, route.ReasonDraft, nil},
		{"closed since", prOpts{action: "synchronize", author: "sperano", head: "feature"}, closed, route.Stale, route.ReasonPullRequestClosed, nil},
		{"drafted since", prOpts{action: "synchronize", author: "sperano", head: "feature"}, drafted, route.Stale, route.ReasonDraft, nil},
		{"synchronize pushed over", prOpts{action: "synchronize", author: "sperano", head: "feature", sha: oldHead}, open,
			route.Stale, route.ReasonHeadMoved, nil},
		{"opened pushed over", prOpts{action: "opened", author: "sperano", head: "feature", sha: oldHead}, open,
			route.Stale, route.ReasonHeadMoved, nil},
		{"ready pushed over, drafted since", prOpts{action: "ready_for_review", author: "sperano", head: "feature", sha: oldHead}, drafted,
			route.Stale, route.ReasonHeadMoved, nil},
		{"ready pushed over, closed since", prOpts{action: "ready_for_review", author: "sperano", head: "feature", sha: oldHead}, closed,
			route.Stale, route.ReasonPullRequestClosed, nil},
		{"ready pushed over", prOpts{action: "ready_for_review", author: "sperano", head: "feature", sha: oldHead}, open,
			route.Dispatch, "", reviewDispatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := family(t, r.Decide(prEvent(t, c.o), c.st, replay.Ledger{}))
			expectFamily(t, fd, run.PRReview, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, append([]string{}, c.actions...)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
		})
	}
}

// TestBranchSkipNamesItsPrefix: the skipped checks of an image-build or
// onboarding PR name the branch prefix their summary shows.
func TestBranchSkipNamesItsPrefix(t *testing.T) {
	r := router()
	for _, head := range []string{"image-build/vigie-1", "onboard/vigie"} {
		o := prOpts{action: "opened", author: "sperano", head: head}
		fd := family(t, r.Decide(prEvent(t, o), withLinked(route.State{PullRequest: openPR()}), replay.Ledger{}))
		want := route.SkipByBranch + head[:strings.Index(head, "/")+1]
		if len(fd.Actions) != 1 || fd.Actions[0].Detail != want {
			t.Errorf("%s: actions %+v, want one detailed %q", head, fd.Actions, want)
		}
	}
}

// TestReadyForReviewAfterDraftPush: a push and `gh pr ready` landing
// together send a synchronize built while the PR was a draft and a
// ready_for_review naming the head before the push. The ready_for_review
// reviews the fresh head exactly once, and a later delivery for that head
// starts no second review.
func TestReadyForReviewAfterDraftPush(t *testing.T) {
	r := router()
	stillDraft := openPR()
	stillDraft.Draft = true
	push := prOpts{action: "synchronize", author: "sperano", head: "kelos/vikunja-5", draft: true}
	fd := family(t, r.Decide(prEvent(t, push), withLinked(route.State{PullRequest: stillDraft}), replay.Ledger{}))
	expectFamily(t, fd, run.PRReview, route.Ignore, route.ReasonDraft)

	ready := prOpts{action: "ready_for_review", author: "sperano", head: "kelos/vikunja-5", sha: oldHead}
	fd = family(t, r.Decide(prEvent(t, ready), withLinked(route.State{PullRequest: openPR()}), replay.Ledger{}))
	expectFamily(t, fd, run.PRReview, route.Dispatch, "")
	want := "grdn-7-vigie-challenger-4-" + freshHead
	if len(fd.Runs) != 1 || fd.Runs[0].Name != want || fd.Runs[0].Identity.HeadSHA != freshHead {
		t.Fatalf("runs %+v, want one named %s on %s", fd.Runs, want, freshHead)
	}
	if got := keys(fd.Actions); !slices.Equal(got, reviewDispatch) {
		t.Errorf("actions %v, want %v", got, reviewDispatch)
	}

	led := replay.Ledger{Runs: []route.RunRecord{{Name: want, Active: true}}}
	for _, later := range []prOpts{ready, {action: "synchronize", author: "sperano", head: "kelos/vikunja-5"}} {
		fd = family(t, r.Decide(prEvent(t, later), withLinked(route.State{PullRequest: openPR()}), led))
		expectFamily(t, fd, run.PRReview, route.Duplicate, route.ReasonRunActive)
		if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
			t.Errorf("%s after the review: runs %v actions %v", later.action, fd.Runs, keys(fd.Actions))
		}
	}
}

// TestReviewRunNameFromFreshBranch: only the fresh head branch decides
// whether a review is named after its Vikunja task.
func TestReviewRunNameFromFreshBranch(t *testing.T) {
	r := router()
	other := openPR()
	other.HeadRef = "feature"
	cases := []struct {
		name string
		o    prOpts
		pr   *event.PullRequest
		want string
	}{
		{"agent branch", prOpts{action: "opened", author: "sperano", head: "feature"}, openPR(),
			"grdn-7-vigie-challenger-4-abc12345"},
		{"other branch", prOpts{action: "synchronize", author: "sperano", head: "kelos/vikunja-5"}, other,
			"notask-vigie-challenger-4-abc12345"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := family(t, r.Decide(prEvent(t, c.o), withLinked(route.State{PullRequest: c.pr}), replay.Ledger{}))
			if len(fd.Runs) != 1 || fd.Runs[0].Name != c.want || fd.Runs[0].Identity.HeadRef != c.pr.HeadRef {
				t.Errorf("runs %+v, want one named %s on %s", fd.Runs, c.want, c.pr.HeadRef)
			}
		})
	}
}

func TestReviewRunsDeduplicateAndRefuse(t *testing.T) {
	r := router()
	o := prOpts{action: "synchronize", author: "sperano", head: "feature"}
	pr := openPR()
	pr.Files = []string{"cmd/main.go"}
	led := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-7-vigie-challenger-4-abc12345", Active: true}}}
	fd := family(t, r.Decide(prEvent(t, o), withLinked(route.State{PullRequest: pr}), led))
	if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-7-vigie-idiomatic-go-4-abc12345" {
		t.Errorf("partial duplicate: %+v", fd)
	}
	allActive := replay.Ledger{Runs: append(slices.Clone(led.Runs), route.RunRecord{Name: "grdn-7-vigie-idiomatic-go-4-abc12345", Active: true})}
	expectFamily(t, family(t, r.Decide(prEvent(t, o), withLinked(route.State{PullRequest: pr}), allActive)), run.PRReview, route.Duplicate, route.ReasonRunActive)
	led.Runs = append(led.Runs, route.RunRecord{Name: "grdn-7-vigie-idiomatic-go-4-abc12345", Exists: true})
	expectFamily(t, family(t, r.Decide(prEvent(t, o), withLinked(route.State{PullRequest: pr}), led)), run.PRReview, route.Duplicate, route.ReasonRunExists)
	none := router()
	none.Config.CommonReviewer = nil
	pr.Files = []string{"README.md"}
	expectFamily(t, family(t, none.Decide(prEvent(t, o), withLinked(route.State{PullRequest: pr}), replay.Ledger{})), run.PRReview, route.Ignore, route.ReasonNoReviewers)
	pr.Files = []string{"cmd/main.go"}
	r.Config.CommonReviewer = []profile.Reviewer{{Name: "pr-challenger", Variant: "deepseek", Effort: "high"}}
	refused := family(t, r.Decide(prEvent(t, o), withLinked(route.State{PullRequest: pr}), replay.Ledger{}))
	expectFamily(t, refused, run.PRReview, route.Reject, profile.CodeUnsupportedEffort)
	if len(refused.Runs) != 0 || len(refused.Actions) != 0 {
		t.Errorf("refused review keeps runs %v actions %v", refused.Runs, keys(refused.Actions))
	}
}

// TestPROpenOnAnOpenTask: an agent PR opened on an open task out of the
// Review bucket labels it `pr open` and announces the PR, and moves no
// card: Gordon's status (review) is the decision's, not a bucket.
func TestPROpenOnAnOpenTask(t *testing.T) {
	agent := prOpts{action: "opened", author: "sperano", head: "kelos/vikunja-5"}
	open := &event.Task{ID: 5, Labels: []string{"in progress"}, Buckets: []string{"Doing"}}
	d := router().Decide(prEvent(t, agent), withLinked(route.State{PullRequest: openPR(), Task: open}), replay.Ledger{})
	if len(d.Families) != 2 {
		t.Fatalf("families %+v", d.Families)
	}
	fd := d.Families[1]
	expectFamily(t, fd, run.PROpen, route.Act, "")
	want := []action.Action{
		{Key: "add-label:vikunja/task/5:pr open", Kind: action.AddLabel, Target: action.VikunjaTask(5), Value: "pr open"},
		{Key: "post-notice:vikunja/task/5:pr-open:sperano/vigie#4", Kind: action.PostNotice, Target: action.VikunjaTask(5),
			Value: route.NoticePROpen, Detail: "sperano/vigie#4"},
	}
	if !reflect.DeepEqual(fd.Actions, want) {
		t.Errorf("actions\n%+v\nwant\n%+v", fd.Actions, want)
	}
	if slices.ContainsFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.MoveBucket }) {
		t.Errorf("pr-open queued a move-bucket: %v", keys(fd.Actions))
	}
}

func TestTaskLink(t *testing.T) {
	r := router()
	agent := prOpts{action: "opened", author: "sperano", head: "kelos/vikunja-5"}
	done := &event.Task{ID: 5, Done: true, Labels: []string{"pr open"}, Buckets: []string{"Doing"}}
	d := r.Decide(prEvent(t, agent), withLinked(route.State{PullRequest: openPR(), Task: done}), replay.Ledger{})
	if len(d.Families) != 2 {
		t.Fatalf("families %+v", d.Families)
	}
	if got := keys(d.Families[1].Actions); !slices.Equal(got, []string{"post-notice:vikunja/task/5:pr-open:sperano/vigie#4"}) {
		t.Errorf("pr-open on a done, labelled task: %v", got)
	}
	other := r.Decide(prEvent(t, agent), withLinked(route.State{PullRequest: openPR(), Task: &event.Task{ID: 6}}), replay.Ledger{})
	expectFamily(t, other.Families[1], run.PROpen, route.Retry, route.ReasonStateUnavailable)
	closed := prOpts{action: "closed", author: "sperano", head: "kelos/vikunja-5"}
	shut := &event.PullRequest{Repository: repo, Number: 4, State: "closed"}
	labelled := &event.Task{ID: 5, Labels: []string{"in progress", "pr open", "action-needed"}}
	fd := family(t, r.Decide(prEvent(t, closed), withLinked(route.State{PullRequest: shut, Task: labelled}), replay.Ledger{}))
	want := []string{"remove-label:vikunja/task/5:pr open"}
	if fd.Family != run.MergeClose || !slices.Equal(keys(fd.Actions), want) {
		t.Errorf("unmerged close %s %v, want %v", fd.Family, keys(fd.Actions), want)
	}
	mergedSince := &event.PullRequest{Repository: repo, Number: 4, State: "closed", Merged: true}
	fd = family(t, r.Decide(prEvent(t, closed), withLinked(route.State{PullRequest: mergedSince, Task: labelled}), replay.Ledger{}))
	want = []string{"mark-done:vikunja/task/5", "remove-label:vikunja/task/5:pr open",
		"post-notice:vikunja/task/5:merged:sperano/vigie#4",
		"post-notice:vikunja/task/5:merge-steps:sperano/vigie#4"}
	if !slices.Equal(keys(fd.Actions), want) {
		t.Errorf("unmerged delivery of a merged PR %v, want %v", keys(fd.Actions), want)
	}
	if steps := fd.Actions[len(fd.Actions)-1]; steps.After != fd.Actions[len(fd.Actions)-2].Key {
		t.Errorf("merge-steps waits for %q, want the merged notice", steps.After)
	}
	draft := prOpts{action: "opened", author: "sperano", head: "kelos/vikunja-5", draft: true}
	both := r.Decide(prEvent(t, draft), withLinked(route.State{PullRequest: openPR(), Task: labelled}), replay.Ledger{})
	expect(t, both, route.Act, "")
	edited := r.Decide(prEvent(t, prOpts{action: "edited", author: "sperano", head: "kelos/vikunja-5"}), withLinked(route.State{PullRequest: openPR()}), replay.Ledger{})
	expect(t, edited, route.Ignore, route.ReasonActionNotRouted)
	for _, a := range []string{"edited", "labeled"} {
		unrouted := r.Decide(prEvent(t, prOpts{action: a, author: "sperano", head: "kelos/vikunja-5"}), route.State{}, replay.Ledger{})
		expect(t, unrouted, route.Ignore, route.ReasonActionNotRouted)
	}
	closedFeature := r.Decide(prEvent(t, prOpts{action: "closed", author: "sperano", head: "feature"}), route.State{}, replay.Ledger{})
	expect(t, closedFeature, route.Ignore, route.ReasonActionNotRouted)
	expect(t, r.Decide(prEvent(t, agent), route.State{}, replay.Ledger{}), route.Retry, route.ReasonStateUnavailable)
}

package ghlife

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// trialAction is the trial merge of pull request 4's head with PR 9's.
func trialAction() action.Action { return action.Trial("sperano/vigie", 4, prHead, 9, sibHead) }

// trialRef is the trial's branch path.
const trialRef = "/repos/sperano/vigie/git/refs/heads/gordon-trial-4-11111111-9-22222222"

// TestTrialMergeOutcomes pins the trial: a [skip ci] commit of the head's
// tree on the head, a branch at it, the sibling's head merged into the
// branch, the branch deleted, and the result recorded with the pull
// request's head branch: clean on 201, conflict on 409, failed on any
// other refusal.
func TestTrialMergeOutcomes(t *testing.T) {
	for status, want := range map[int]string{0: route.TrialClean, http.StatusConflict: route.TrialConflict,
		http.StatusForbidden: route.TrialFailed, http.StatusUnprocessableEntity: route.TrialFailed} {
		f, l := newFakeGit(t), &fakeSiblingMerges{}
		f.status["merge"] = status
		if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err != nil {
			t.Fatalf("%d: %v", status, err)
		}
		wantCalls := []string{"GET /repos/sperano/vigie/pulls/4", "GET /repos/sperano/vigie/pulls/4",
			"GET /repos/sperano/vigie/git/commits/" + prHead, "POST /repos/sperano/vigie/git/commits",
			"POST /repos/sperano/vigie/git/refs", "POST /repos/sperano/vigie/merges", "DELETE " + trialRef}
		if got := f.called(); !slices.Equal(got, wantCalls) {
			t.Errorf("%d: calls %v, want %v", status, got, wantCalls)
		}
		rec := store.TrialMergeRecord{Sibling: 9, SiblingHead: sibHead, Result: want}
		rec.PR.Repository, rec.PR.Number, rec.PR.HeadSHA, rec.PR.HeadRef = "sperano/vigie", 4, prHead, "kelos/task-5"
		if len(l.trials) != 1 || !trialEqual(l.trials[0], rec) {
			t.Errorf("%d: recorded %+v, want %+v", status, l.trials, rec)
		}
	}
}

func trialEqual(a, b store.TrialMergeRecord) bool {
	return a.PR.Repository == b.PR.Repository && a.PR.Number == b.PR.Number && a.PR.HeadSHA == b.PR.HeadSHA &&
		a.PR.HeadRef == b.PR.HeadRef && a.Sibling == b.Sibling && a.SiblingHead == b.SiblingHead && a.Result == b.Result
}

// TestTrialMergeWritesSkipCI pins what the trial writes: a commit of the
// head's own tree with the head as its only parent, a branch at that
// commit, and a merge of the sibling's head into the branch, every
// commit message carrying [skip ci].
func TestTrialMergeWritesSkipCI(t *testing.T) {
	f := newFakeGit(t)
	if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), trialAction()); err != nil {
		t.Fatal(err)
	}
	commit, ref, merge := f.bodies["commit"], f.bodies["create-ref"], f.bodies["merge"]
	if commit["tree"] != headTree || len(commit["parents"].([]any)) != 1 || commit["parents"].([]any)[0] != prHead ||
		!strings.Contains(commit["message"].(string), "[skip ci]") {
		t.Errorf("commit %v", commit)
	}
	if ref["ref"] != "refs/heads/gordon-trial-4-11111111-9-22222222" || ref["sha"] != trialHeadC {
		t.Errorf("ref %v", ref)
	}
	if merge["base"] != "gordon-trial-4-11111111-9-22222222" || merge["head"] != sibHead ||
		!strings.Contains(merge["commit_message"].(string), "[skip ci]") {
		t.Errorf("merge %v", merge)
	}
}

// TestTrialMergeMovesALeftoverBranch: a branch an earlier attempt left
// (422 on its creation) is moved to the new commit, forced.
func TestTrialMergeMovesALeftoverBranch(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.status["create-ref"] = http.StatusUnprocessableEntity
	if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.called(), "PATCH "+trialRef) || f.bodies["move-ref"]["force"] != true ||
		f.bodies["move-ref"]["sha"] != trialHeadC || len(l.trials) != 1 || l.trials[0].Result != route.TrialClean {
		t.Errorf("calls %v move %v recorded %+v", f.called(), f.bodies["move-ref"], l.trials)
	}
}

// TestTrialMergeAmbiguousRecordsNothing: a merge GitHub answers with a
// 5xx may have applied: the error is ambiguous, nothing is recorded,
// and the branch is still deleted; the retry starts over.
func TestTrialMergeAmbiguousRecordsNothing(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.status["merge"] = http.StatusBadGateway
	err := siblingExecutor(f, l).Execute(context.Background(), trialAction())
	if !outcome.IsAmbiguous(err) || len(l.trials) != 0 || !slices.Contains(f.called(), "DELETE "+trialRef) {
		t.Errorf("err %v recorded %+v calls %v", err, l.trials, f.called())
	}
}

// TestTrialMergeFailedDeleteRetries: a branch GitHub would not delete
// fails the attempt (retried) before anything is recorded; one already
// gone (404, or 422 for a missing ref) is no error.
func TestTrialMergeFailedDeleteRetries(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.status["delete-ref"] = http.StatusServiceUnavailable
	err := siblingExecutor(f, l).Execute(context.Background(), trialAction())
	if !outcome.IsAmbiguous(err) || len(l.trials) != 0 {
		t.Errorf("err %v recorded %+v, want a retry and nothing recorded", err, l.trials)
	}
	for _, gone := range []int{http.StatusNotFound, http.StatusUnprocessableEntity} {
		f, l = newFakeGit(t), &fakeSiblingMerges{}
		f.status["delete-ref"] = gone
		if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err != nil || len(l.trials) != 1 ||
			l.trials[0].Result != route.TrialClean {
			t.Errorf("%d: err %v recorded %+v, want the clean trial recorded", gone, err, l.trials)
		}
	}
}

// TestTrialMergeKeepsBothErrors: an attempt whose merge and branch
// delete both fail returns both, the delete's not dropped, and records
// nothing.
func TestTrialMergeKeepsBothErrors(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.status["merge"] = http.StatusBadGateway
	f.status["delete-ref"] = http.StatusServiceUnavailable
	err := siblingExecutor(f, l).Execute(context.Background(), trialAction())
	var statuses []int
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		for _, e := range joined.Unwrap() {
			if st := (*ErrStatus)(nil); errors.As(e, &st) {
				statuses = append(statuses, st.Status)
			}
		}
	}
	want := []int{http.StatusBadGateway, http.StatusServiceUnavailable}
	if !outcome.IsAmbiguous(err) || !slices.Equal(statuses, want) || len(l.trials) != 0 {
		t.Errorf("err %v statuses %v recorded %+v, want both errors %v and nothing recorded", err, statuses, l.trials, want)
	}
}

// TestTrialMergeCancelledStillDeletesTheBranch: an attempt cancelled
// while its merge is under way still deletes its branch, and records
// nothing.
func TestTrialMergeCancelledStillDeletesTheBranch(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.onMerge = cancel
	err := siblingExecutor(f, l).Execute(ctx, trialAction())
	if !errors.Is(err, context.Canceled) || len(l.trials) != 0 || !slices.Contains(f.called(), "DELETE "+trialRef) {
		t.Errorf("err %v recorded %+v calls %v, want cancelled, nothing recorded, the branch deleted", err, l.trials, f.called())
	}
}

// TestTrialMergeCancelledAfterSuccessfulResponse reaches the post-REST
// cancellation check: the merge transport answers successfully after it
// cancels the attempt, so the trial is not recorded and its branch is deleted.
func TestTrialMergeCancelledAfterSuccessfulResponse(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := f.Client()
	transport := &cancelSuccessfulMerge{base: client.Transport, cancel: cancel}
	client.Transport = transport
	e := siblingExecutor(f, l)
	e.W.HTTP = client

	err := e.Execute(ctx, trialAction())
	if !errors.Is(err, context.Canceled) || !transport.merged || len(l.trials) != 0 ||
		!slices.Contains(f.called(), "DELETE "+trialRef) {
		t.Errorf("err %v merged %t recorded %+v calls %v, want cancelled after merge, nothing recorded, the branch deleted",
			err, transport.merged, l.trials, f.called())
	}
}

type cancelSuccessfulMerge struct {
	base   http.RoundTripper
	cancel context.CancelFunc
	merged bool
}

func (t *cancelSuccessfulMerge) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodPost || r.URL.Path != "/repos/sperano/vigie/merges" {
		return t.base.RoundTrip(r)
	}
	t.merged = true
	t.cancel()
	return &http.Response{
		StatusCode: http.StatusCreated,
		Status:     "201 Created",
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    r,
	}, nil
}

// TestTrialMergeApplied: a trial recorded, or a pull request merged,
// closed or moved to another head, writes nothing.
func TestTrialMergeApplied(t *testing.T) {
	recorded := &fakeSiblingMerges{trials: []store.TrialMergeRecord{{Sibling: 9, SiblingHead: sibHead, Result: route.TrialClean}}}
	recorded.trials[0].PR.Repository, recorded.trials[0].PR.Number, recorded.trials[0].PR.HeadSHA = "sperano/vigie", 4, prHead
	cases := map[string]func(*fakeGit) *fakeSiblingMerges{
		"recorded": func(*fakeGit) *fakeSiblingMerges { return recorded },
		"closed":   func(f *fakeGit) *fakeSiblingMerges { f.state = "closed"; return &fakeSiblingMerges{} },
		"moved":    func(f *fakeGit) *fakeSiblingMerges { f.head = sibHead; return &fakeSiblingMerges{} },
	}
	for name, setup := range cases {
		f := newFakeGit(t)
		l := setup(f)
		n := len(l.trials)
		if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if slices.ContainsFunc(f.called(), func(c string) bool { return !strings.HasPrefix(c, "GET ") }) || len(l.trials) != n {
			t.Errorf("%s: calls %v recorded %+v, want no write", name, f.called(), l.trials)
		}
	}
}

// TestTrialMergeRefusesABadAction: a detail naming no sibling and head,
// a sibling number that is not positive, a sibling head or head that is
// not a SHA are refused for good, writing nothing, as is a trial with no
// ledger.
func TestTrialMergeRefusesABadAction(t *testing.T) {
	cases := map[string]func(*action.Action){
		"no head":          func(a *action.Action) { a.Detail = "9" },
		"sibling zero":     func(a *action.Action) { a.Detail = "0@" + sibHead },
		"sibling negative": func(a *action.Action) { a.Detail = "-9@" + sibHead },
		"sibling head":     func(a *action.Action) { a.Detail = "9@notasha" },
		"head":             func(a *action.Action) { a.Value = "notasha" },
	}
	for name, spoil := range cases {
		f := newFakeGit(t)
		bad := trialAction()
		spoil(&bad)
		if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), bad); !outcome.IsPermanent(err) ||
			len(f.called()) != 0 {
			t.Errorf("%s: %v, calls %v; want permanent and no call", name, err, f.called())
		}
	}
	f := newFakeGit(t)
	if err := (&Executor{W: f.writer()}).Execute(context.Background(), trialAction()); !outcome.IsPermanent(err) {
		t.Errorf("no ledger: %v, want permanent", err)
	}
}

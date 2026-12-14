package ghlife

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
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
		rec.PR.Repository, rec.PR.Number, rec.PR.HeadSHA, rec.PR.HeadRef = "sperano/vigie", 4, prHead, "kelos/vikunja-5"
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
	if !worker.IsAmbiguous(err) || len(l.trials) != 0 || !slices.Contains(f.called(), "DELETE "+trialRef) {
		t.Errorf("err %v recorded %+v calls %v", err, l.trials, f.called())
	}
}

// TestTrialMergeFailedDeleteRetries: a branch GitHub would not delete
// fails the attempt (retried) before anything is recorded; one already
// gone is no error.
func TestTrialMergeFailedDeleteRetries(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.status["delete-ref"] = http.StatusServiceUnavailable
	if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err == nil || len(l.trials) != 0 {
		t.Errorf("err %v recorded %+v, want a retry and nothing recorded", err, l.trials)
	}
	f, l = newFakeGit(t), &fakeSiblingMerges{}
	f.status["delete-ref"] = http.StatusNotFound
	if err := siblingExecutor(f, l).Execute(context.Background(), trialAction()); err != nil || len(l.trials) != 1 {
		t.Errorf("err %v recorded %+v, want the trial recorded", err, l.trials)
	}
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

// TestTrialMergeRefusesABadAction: a detail naming no sibling and head is
// refused for good, as is a trial with no ledger.
func TestTrialMergeRefusesABadAction(t *testing.T) {
	f := newFakeGit(t)
	bad := trialAction()
	bad.Detail = "9"
	if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), bad); !worker.IsPermanent(err) {
		t.Errorf("bad detail: %v, want permanent", err)
	}
	if err := (&Executor{W: f.writer()}).Execute(context.Background(), trialAction()); !worker.IsPermanent(err) {
		t.Errorf("no ledger: %v, want permanent", err)
	}
}

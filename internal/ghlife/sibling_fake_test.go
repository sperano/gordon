package ghlife

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Heads of the sibling write tests: pull request 4's, the sibling's,
// and the trial commit GitHub creates.
const (
	prHead     = "1111111111111111111111111111111111111111"
	sibHead    = "2222222222222222222222222222222222222222"
	trialHeadC = "3333333333333333333333333333333333333333"
	headTree   = "4444444444444444444444444444444444444444"
)

// fakeGit is GitHub's git, merge and update-branch API for pull request
// 4 of sperano/vigie. status answers an operation with that HTTP status
// instead of applying it (0: applied); calls records each request as
// "<METHOD> <path>", bodies the decoded bodies by operation.
type fakeGit struct {
	*httptest.Server
	mu       sync.Mutex
	head     string
	baseRef  string
	state    string
	behindBy int
	// headAfter is pull request 4's head once a 422 update-branch is
	// answered (empty: unchanged).
	headAfter string
	status    map[string]int
	// onMerge runs when the trial merge is asked, before it is answered.
	onMerge func()
	calls   []string
	bodies  map[string]map[string]any
}

func newFakeGit(t *testing.T) *fakeGit {
	f := &fakeGit{head: prHead, baseRef: "main", status: map[string]int{}, bodies: map[string]map[string]any{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeGit) Token(context.Context, string, map[string]string) (string, error) {
	return "tok", nil
}

func (f *fakeGit) writer() *Writer { return &Writer{App: f, BaseURL: f.URL, HTTP: f.Client()} }

func (f *fakeGit) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// op names a request by what it does.
func op(r *http.Request) string {
	p := strings.TrimPrefix(r.URL.Path, "/repos/sperano/vigie/")
	switch {
	case r.Method == http.MethodGet && p == "pulls/4":
		return "pull"
	case r.Method == http.MethodGet && strings.HasPrefix(p, "git/commits/"):
		return "read-commit"
	case r.Method == http.MethodPost && p == "git/commits":
		return "commit"
	case r.Method == http.MethodPost && p == "git/refs":
		return "create-ref"
	case r.Method == http.MethodPatch && strings.HasPrefix(p, "git/refs/heads/"):
		return "move-ref"
	case r.Method == http.MethodDelete && strings.HasPrefix(p, "git/refs/heads/"):
		return "delete-ref"
	case r.Method == http.MethodPost && p == "merges":
		return "merge"
	case r.Method == http.MethodGet && strings.HasPrefix(p, "compare/"):
		return "compare"
	case r.Method == http.MethodPut && p == "pulls/4/update-branch":
		return "update-branch"
	}
	return "unknown"
}

func (f *fakeGit) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := op(r)
	f.calls = append(f.calls, r.Method+" "+r.URL.EscapedPath())
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.bodies[o] = body
	if o == "merge" && f.onMerge != nil {
		f.onMerge()
	}
	if st := f.status[o]; st != 0 {
		if o == "update-branch" && st == http.StatusUnprocessableEntity && f.headAfter != "" {
			f.head = f.headAfter
		}
		w.WriteHeader(st)
		reply(w, map[string]string{"message": "refused"})
		return
	}
	switch o {
	case "pull":
		reply(w, map[string]any{"state": cmp.Or(f.state, pullOpen), "head": map[string]string{"sha": f.head, "ref": "kelos/vikunja-5"},
			"base": map[string]string{"ref": f.baseRef}})
	case "read-commit":
		reply(w, map[string]any{"sha": prHead, "tree": map[string]string{"sha": headTree}})
	case "commit":
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{"sha": trialHeadC})
	case "create-ref", "merge":
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{})
	case "move-ref":
		reply(w, map[string]string{})
	case "delete-ref":
		w.WriteHeader(http.StatusNoContent)
	case "compare":
		reply(w, map[string]int{"behind_by": f.behindBy})
	case "update-branch":
		w.WriteHeader(http.StatusAccepted)
		reply(w, map[string]string{"message": "Updating pull request branch."})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// fakeSiblingMerges is the sibling merge ledger in memory.
type fakeSiblingMerges struct {
	trials  []store.TrialMergeRecord
	updates []store.BranchUpdateRecord
}

func (f *fakeSiblingMerges) TrialMerged(_ context.Context, repo string, number int, head string, sibling int,
	siblingHead string) (bool, error) {
	return slices.ContainsFunc(f.trials, func(r store.TrialMergeRecord) bool {
		return r.PR.Repository == repo && r.PR.Number == number && r.PR.HeadSHA == head && r.Sibling == sibling &&
			r.SiblingHead == siblingHead
	}), nil
}

func (f *fakeSiblingMerges) RecordTrialMerge(_ context.Context, r store.TrialMergeRecord) error {
	f.trials = append(f.trials, r)
	return nil
}

func (f *fakeSiblingMerges) BranchUpdates(_ context.Context, repo string, number int) ([]route.BranchUpdate, error) {
	var out []route.BranchUpdate
	for _, u := range f.updates {
		if u.PR.Repository == repo && u.PR.Number == number {
			out = append(out, route.BranchUpdate{Sibling: u.Sibling, From: u.PR.HeadSHA, Result: u.Result})
		}
	}
	return out, nil
}

func (f *fakeSiblingMerges) RecordBranchUpdate(_ context.Context, r store.BranchUpdateRecord) error {
	f.updates = append(f.updates, r)
	return nil
}

// siblingExecutor is an executor on f with the ledger l and no bounds.
func siblingExecutor(f *fakeGit, l *fakeSiblingMerges) *Executor {
	return &Executor{W: f.writer(), Siblings: l}
}

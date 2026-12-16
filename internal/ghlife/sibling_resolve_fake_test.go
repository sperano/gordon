package ghlife

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Commits of the speculative resolution tests: the side branch's
// resolved head, the base branch's tip and its tree, the commit recording
// that the base holds the sibling's head, and the merge GitHub makes on
// the side branch.
const (
	sideHead  = "5555555555555555555555555555555555555555"
	baseTip   = "6666666666666666666666666666666666666666"
	baseTree  = "7777777777777777777777777777777777777777"
	holdsHead = "8888888888888888888888888888888888888888"
	sideMerge = "9999999999999999999999999999999999999999"
)

// The pull requests of the resolution tests: 4 (the later one, on
// prBranch) and its sibling 9 (the earlier one).
const (
	laterPR   = 4
	earlierPR = 9
	prBranch  = "kelos/vikunja-5"
)

// side is the tests' side branch: pull request 4's head against 9's.
var side = route.SideBranch(laterPR, prHead, earlierPR, sibHead)

// fakePull is one pull request of fakeRepo.
type fakePull struct {
	state  string
	merged bool
	head   string
	ref    string
}

// fakeRepo is GitHub's pulls, refs, commits, merges and compare API for
// sperano/vigie, with state: a ref moved by a merge or a fast-forward
// moves, and a pull request whose branch moves gets the new head.
// status refuses an operation with that HTTP status; holds lists the
// "<head>><commit>" pairs whose comparison says head holds commit.
type fakeRepo struct {
	*httptest.Server
	mu     sync.Mutex
	pulls  map[int]*fakePull
	refs   map[string]string
	holds  map[string]bool
	status map[string]int
	// onStatus runs when a refusal is answered.
	onStatus func(op string)
	calls    []string
	bodies   map[string]map[string]any
}

// newFakeRepo is pull request 4 open at prHead, 9 merged at sibHead, the
// side branch resolved (holding both heads) and main at baseTip.
func newFakeRepo(t *testing.T) *fakeRepo {
	f := &fakeRepo{
		pulls: map[int]*fakePull{
			laterPR:   {state: pullOpen, head: prHead, ref: prBranch},
			earlierPR: {state: "closed", merged: true, head: sibHead, ref: "kelos/vikunja-7"},
		},
		refs:   map[string]string{side: sideHead, "main": baseTip, prBranch: prHead},
		holds:  map[string]bool{sideHead + ">" + prHead: true, sideHead + ">" + sibHead: true},
		status: map[string]int{}, bodies: map[string]map[string]any{},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRepo) Token(context.Context, string, map[string]string) (string, error) {
	return "tok", nil
}

func (f *fakeRepo) writer() *Writer { return &Writer{App: f, BaseURL: f.URL, HTTP: f.Client()} }

func (f *fakeRepo) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// wrote are the calls that write.
func (f *fakeRepo) wrote() []string {
	return slices.DeleteFunc(f.called(), func(c string) bool { return strings.HasPrefix(c, "GET ") })
}

// repoOp names a request by what it does, and the ref or pull request
// it names.
func repoOp(r *http.Request) (string, string) {
	p := strings.TrimPrefix(r.URL.Path, "/repos/sperano/vigie/")
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(p, "pulls/"):
		return "pull", strings.TrimPrefix(p, "pulls/")
	case r.Method == http.MethodGet && strings.HasPrefix(p, "git/ref/heads/"):
		return "ref", strings.TrimPrefix(p, "git/ref/heads/")
	case r.Method == http.MethodGet && strings.HasPrefix(p, "git/commits/"):
		return "read-commit", strings.TrimPrefix(p, "git/commits/")
	case r.Method == http.MethodPost && p == "git/commits":
		return "commit", ""
	case r.Method == http.MethodPost && p == "git/refs":
		return "create-ref", ""
	case r.Method == http.MethodPatch && strings.HasPrefix(p, "git/refs/heads/"):
		return "move-ref", strings.TrimPrefix(p, "git/refs/heads/")
	case r.Method == http.MethodDelete && strings.HasPrefix(p, "git/refs/heads/"):
		return "delete-ref", strings.TrimPrefix(p, "git/refs/heads/")
	case r.Method == http.MethodPost && p == "merges":
		return "merge", ""
	case r.Method == http.MethodGet && strings.HasPrefix(p, "compare/"):
		return "compare", strings.TrimPrefix(p, "compare/")
	}
	return "unknown", ""
}

func (f *fakeRepo) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, name := repoOp(r)
	f.calls = append(f.calls, r.Method+" "+r.URL.EscapedPath())
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.bodies[o] = body
	if st := f.status[o]; st != 0 {
		if f.onStatus != nil {
			f.onStatus(o)
		}
		w.WriteHeader(st)
		reply(w, map[string]string{"message": "refused"})
		return
	}
	f.answer(w, o, name, body)
}

func (f *fakeRepo) answer(w http.ResponseWriter, o, name string, body map[string]any) {
	switch o {
	case "pull":
		f.pull(w, name)
	case "ref":
		f.ref(w, name)
	case "read-commit":
		reply(w, map[string]any{"sha": name, "tree": map[string]string{"sha": baseTree}})
	case "commit":
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{"sha": holdsHead})
	case "create-ref":
		f.refs[strings.TrimPrefix(body["ref"].(string), "refs/heads/")] = body["sha"].(string)
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{})
	case "move-ref":
		f.moveRef(name, body["sha"].(string))
		reply(w, map[string]string{})
	case "delete-ref":
		delete(f.refs, name)
		w.WriteHeader(http.StatusNoContent)
	case "merge":
		f.refs[body["base"].(string)] = sideMerge
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{"sha": sideMerge})
	case "compare":
		base, head, _ := strings.Cut(name, "...")
		status := "diverged"
		if f.holds[head+">"+base] {
			status = "ahead"
		}
		reply(w, map[string]string{"status": status})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeRepo) pull(w http.ResponseWriter, number string) {
	n, _ := strconv.Atoi(number)
	p, ok := f.pulls[n]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	reply(w, map[string]any{"state": p.state, "merged": p.merged,
		"head": map[string]string{"sha": p.head, "ref": p.ref}, "base": map[string]string{"ref": "main"}})
}

func (f *fakeRepo) ref(w http.ResponseWriter, escaped string) {
	name, _ := url.PathUnescape(escaped)
	sha, ok := f.refs[name]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		reply(w, map[string]string{"message": "Not Found"})
		return
	}
	reply(w, map[string]any{"object": map[string]string{"sha": sha}})
}

// moveRef moves a branch, and the head of the pull request on it.
func (f *fakeRepo) moveRef(name, sha string) {
	f.refs[name] = sha
	for _, p := range f.pulls {
		if p.ref == name {
			p.head = sha
		}
	}
}

// fakeResolutions is the speculative resolution ledger in memory: a
// resolution in outcomes is recorded ("" pending), run answers
// ResolveRunOf.
type fakeResolutions struct {
	outcomes map[store.ResolutionKey]string
	started  []event.PullRequest
	settled  []string
	run      store.ResolveRun
}

func newFakeResolutions() *fakeResolutions {
	return &fakeResolutions{outcomes: map[store.ResolutionKey]string{}}
}

// key is the tests' resolution: pull request 4's head against 9's.
var resKey = store.ResolutionKey{Repository: "sperano/vigie", Number: laterPR, Head: prHead, Sibling: earlierPR,
	SiblingHead: sibHead}

func (f *fakeResolutions) StartResolution(_ context.Context, pr event.PullRequest, sibling int,
	siblingHead string) (bool, error) {
	k := store.ResolutionKey{Repository: pr.Repository, Number: pr.Number, Head: pr.HeadSHA, Sibling: sibling,
		SiblingHead: siblingHead}
	if _, ok := f.outcomes[k]; ok {
		return false, nil
	}
	f.outcomes[k] = ""
	f.started = append(f.started, pr)
	return true, nil
}

func (f *fakeResolutions) RefuseResolution(_ context.Context, k store.ResolutionKey, headRef string) error {
	if _, ok := f.outcomes[k]; !ok {
		f.outcomes[k] = route.ResolveFailed
		f.settled = append(f.settled, route.ResolveFailed+" "+headRef)
	}
	return nil
}

func (f *fakeResolutions) SettleResolution(_ context.Context, k store.ResolutionKey, headRef,
	outcome string) (bool, error) {
	if o, ok := f.outcomes[k]; !ok || o != "" {
		return false, nil
	}
	f.outcomes[k] = outcome
	f.settled = append(f.settled, outcome+" "+headRef)
	return true, nil
}

func (f *fakeResolutions) Resolution(_ context.Context, k store.ResolutionKey) (route.Resolution, error) {
	o, ok := f.outcomes[k]
	if !ok {
		return route.Resolution{}, store.ErrNoResolution
	}
	return route.Resolution{Head: k.Head, Sibling: k.Sibling, SiblingHead: k.SiblingHead, Outcome: o}, nil
}

func (f *fakeResolutions) ResolveRunOf(context.Context, store.ResolutionKey) (store.ResolveRun, error) {
	return f.run, nil
}

// resolveExecutor is an executor on f with the ledger l, no bounds, and
// a kick that records "<repo> <branch>" in kicks.
func resolveExecutor(f *fakeRepo, l *fakeResolutions, kicks *[]string) *Executor {
	return &Executor{W: f.writer(), Resolutions: l, Kick: func(repo, branch string) {
		*kicks = append(*kicks, repo+" "+branch)
	}}
}

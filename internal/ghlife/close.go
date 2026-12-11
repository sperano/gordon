package ghlife

import (
	"context"
	"fmt"
	"net/http"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
)

// pullOpen is GitHub's state of an open pull request.
const pullOpen = "open"

// closeApplied reports nothing left to close: the pull request closed or
// merged already, by this close or anyone.
func (e *Executor) closeApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	p, err := e.pullState(ctx, t)
	if err != nil {
		return false, err
	}
	return p.Merged || p.State != pullOpen, nil
}

// closePull closes the pull request unmerged (a deleted task's): its
// branch stays.
func (e *Executor) closePull(ctx context.Context, _ action.Action, t Target) error {
	p := path("repos", t.Owner, t.Name, "pulls", fmt.Sprint(t.N))
	return e.W.REST(ctx, t.Repo, githubapp.PullRequests, http.MethodPatch, p, map[string]string{"state": "closed"}, nil)
}

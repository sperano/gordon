package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/renovate"
	"github.com/sperano/gordon/internal/worker"
)

// PullRequests reads a fresh GitHub pull request
// (upstream.GitHub.PullRequest).
type PullRequests interface {
	PullRequest(ctx context.Context, repo string, number int, withFiles bool) (event.PullRequest, error)
}

// errNoPullRequests is a create-major-task action with no pull-request
// reader configured.
var errNoPullRequests = errors.New("no pull-request reader for create-major-task")

// majorPlan is what a create-major-task action names.
type majorPlan struct {
	rule    profile.MajorTask
	project int64
	number  int
	// key is the update's package and target major (renovate.Update.Key).
	key string
}

// majorPlan is the action's configured rule, in the target project, and
// its pull request and update.
func (e *Executor) majorPlan(a action.Action) (majorPlan, error) {
	kind, project, err := target(a)
	if err != nil {
		return majorPlan{}, err
	}
	rule, ok := profile.Config{MajorTasks: e.MajorTasks}.MajorTaskOn(a.Value)
	num, key, found := strings.Cut(a.Detail, ":")
	number, nerr := strconv.Atoi(num)
	switch {
	case kind != "project":
		return majorPlan{}, worker.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	case !ok:
		return majorPlan{}, worker.Permanent(fmt.Errorf("no major-task rule for %q", a.Value))
	case rule.ProjectID != project:
		return majorPlan{}, worker.Permanent(fmt.Errorf("major tasks of %s go to project %d, not %d",
			rule.Repository, rule.ProjectID, project))
	case !found || nerr != nil || number <= 0 || !strings.Contains(key, "@"):
		return majorPlan{}, worker.Permanent(fmt.Errorf("%s detail %q is not <number>:<package>@<major>", a.Kind, a.Detail))
	}
	return majorPlan{rule: rule, project: project, number: number, key: key}, nil
}

// majorTaskExists reports a task Gordon created in the project, done or
// not, carrying the update's mark: Vikunja's search by the package's
// title text finds the candidates, the mark and the author decide.
func (e *Executor) majorTaskExists(ctx context.Context, plan majorPlan) (bool, error) {
	mark := renovate.Mark(plan.rule.Repository, plan.key)
	search := renovate.SearchText(renovate.PackageOf(plan.key))
	for _, done := range []bool{false, true} {
		found := false
		err := e.W.SearchProjectTasks(ctx, plan.project, done, search, func(t Task) bool {
			found = t.CreatedBy.Username == e.Policy.VikunjaServiceUser && renovate.HasMark(t.Description, mark)
			return found
		})
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

// majorTaskApplied: the update's task exists.
func (e *Executor) majorTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	plan, err := e.majorPlan(a)
	if err != nil {
		return false, err
	}
	return e.majorTaskExists(ctx, plan)
}

// createMajorTask reads the pull request fresh and, when it still
// proposes the update, creates the update's task unless one exists,
// under the project's lock (two actions never create two tasks). The task
// is created unassigned and unlabelled in the project's default bucket;
// in an auto-assign project vikunja-auto-assign then assigns the agent
// user, and an agent starts only once the owner moves it to Doing. A pull request retargeted meanwhile
// creates nothing for the update it dropped.
func (e *Executor) createMajorTask(ctx context.Context, a action.Action) error {
	plan, err := e.majorPlan(a)
	if err != nil {
		return err
	}
	if e.PRs == nil {
		return worker.Permanent(errNoPullRequests)
	}
	pr, err := e.PRs.PullRequest(ctx, plan.rule.Repository, plan.number, false)
	if err != nil {
		return err
	}
	u, ok := renovate.Find(renovate.Updates(pr.Body), plan.key)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		exists, err := e.majorTaskExists(ctx, plan)
		if err != nil || exists {
			return err
		}
		desc := renovate.Description(renovate.PullRequest{Repository: plan.rule.Repository, Number: plan.number,
			URL: pr.URL, Body: pr.Body}, u)
		_, err = e.W.CreateTask(ctx, plan.project, renovate.Title(u), desc, 0)
		return err
	})
}

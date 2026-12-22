package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/renovate"
	"github.com/sperano/gordon/internal/store"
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
	case kind != targetProject:
		return majorPlan{}, outcome.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	case !ok:
		return majorPlan{}, outcome.Permanent(fmt.Errorf("no major-task rule for %q", a.Value))
	case rule.ProjectID != project:
		return majorPlan{}, outcome.Permanent(fmt.Errorf("major tasks of %s go to project %d, not %d",
			rule.Repository, rule.ProjectID, project))
	case !found || nerr != nil || number <= 0 || !strings.Contains(key, "@"):
		return majorPlan{}, outcome.Permanent(fmt.Errorf("%s detail %q is not <number>:<package>@<major>", a.Kind, a.Detail))
	}
	return majorPlan{rule: rule, project: project, number: number, key: key}, nil
}

// MajorCreateKey is the create key of the task of a Renovate update
// (its package and target major) in repository repo.
func MajorCreateKey(repo, key string) string {
	return store.CreateKey(store.CreateMajorTask, repo+"/"+key)
}

// MajorTaskRows finds the task of a Renovate update
// (store.Store.MarkedTasks).
type MajorTaskRows interface {
	MarkedTasks(ctx context.Context, createKey, project, mark string, match func(string) bool) (own bool,
		legacy []int64, err error)
}

// errNoMajorRows is a create-major-task with no task rows to find its
// update's task in.
var errNoMajorRows = errors.New("no major task rows")

// majorTaskExists reports the update's task in Gordon, done or not: the
// one its create key names, or one Gordon holds carrying the update's
// mark that Gordon's user created (a pasted mark counts for nothing).
func (e *Executor) majorTaskExists(ctx context.Context, plan majorPlan) (bool, error) {
	if e.MajorRows == nil {
		return false, outcome.Permanent(errNoMajorRows)
	}
	mark := renovate.Mark(plan.rule.Repository, plan.key)
	// The description holds the mark HTML-escaped (renovate.HasMark).
	own, legacy, err := e.MajorRows.MarkedTasks(ctx, MajorCreateKey(plan.rule.Repository, plan.key),
		e.projectName(plan.project), html.EscapeString(mark), func(d string) bool { return renovate.HasMark(d, mark) })
	if err != nil || own {
		return own, err
	}
	for _, key := range legacy {
		if ok, err := e.madeByGordon(ctx, key, true); err != nil || ok {
			return ok, err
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
// proposes the update, creates the update's task in Gordon unless one
// exists, under the project's lock (two actions never create two tasks;
// its create key keeps a retry from creating a second). The task is
// created unlabelled in the backlog, assigned to its project's
// auto-assign agent (none without one), and an agent starts only once
// the owner starts it. A pull request retargeted meanwhile creates
// nothing for the update it dropped.
func (e *Executor) createMajorTask(ctx context.Context, a action.Action) error {
	plan, err := e.majorPlan(a)
	if err != nil {
		return err
	}
	if e.PRs == nil {
		return outcome.Permanent(errNoPullRequests)
	}
	if err := e.requireGordon(); err != nil {
		return err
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
		_, _, err = e.Gordon.CreateGordonTask(ctx, store.NewGordonTask{
			CreateKey: MajorCreateKey(plan.rule.Repository, plan.key),
			Row: store.TaskRow{Project: e.projectName(plan.project), Title: renovate.Title(u), Mode: store.ModeDo,
				Agent: e.autoAssignVariant(plan.project), Description: store.FillDescription(desc)}})
		return err
	})
}

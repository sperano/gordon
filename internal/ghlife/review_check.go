package ghlife

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// checkRunsPageSize is the check runs of one name a head lists at once:
// a reviewer posts one per review, so one page holds them.
const checkRunsPageSize = 100

// checkFailure is the conclusion of a check Gordon completes for its
// review run.
const checkFailure = "failure"

// unfinishedTitle is the title of the check Gordon completes.
const unfinishedTitle = "Reviewer exited without posting"

// reviewCheck is what a complete-review-check names: the check, the head
// it is on, the run that left it and when that run ended (zero when
// unknown).
type reviewCheck struct {
	check, sha, run string
	ended           time.Time
}

func parseReviewCheck(a action.Action) (reviewCheck, error) {
	check, head, err := checkSpec(a)
	if err != nil {
		return reviewCheck{}, err
	}
	name, ended, ok := strings.Cut(a.Detail, "@")
	if !ok || name == "" || !sha.MatchString(head) {
		return reviewCheck{}, worker.Permanent(fmt.Errorf("review check %q of %q", a.Value, a.Detail))
	}
	rc := reviewCheck{check: check, sha: head, run: name}
	if ended != "" {
		if rc.ended, err = time.Parse(time.RFC3339, ended); err != nil {
			return reviewCheck{}, worker.Permanent(fmt.Errorf("review check end %q: %w", ended, err))
		}
	}
	return rc, nil
}

// reviewRun is the part of a check run the completion reads.
type reviewRun struct {
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
}

// unfinishedCheck is the check the run left unfinished, read fresh: the
// latest run of its name on its head, when that is not completed, was
// started before the run ended (a later one is a newer review's) and the
// head is still the open pull request's. It returns 0 when there is
// nothing to complete.
func (e *Executor) unfinishedCheck(ctx context.Context, rc reviewCheck, t Target) (int64, error) {
	p, err := e.pullState(ctx, t)
	if err != nil || p.Merged || p.State != pullOpen || p.Head.SHA != rc.sha {
		return 0, err
	}
	var out struct {
		CheckRuns []reviewRun `json:"check_runs"`
	}
	q := path("repos", t.Owner, t.Name, "commits", rc.sha, "check-runs") + "?check_name=" + url.QueryEscape(rc.check) +
		"&per_page=" + strconv.Itoa(checkRunsPageSize)
	if err := e.W.REST(ctx, t.Repo, githubapp.Checks, http.MethodGet, q, nil, &out); err != nil {
		return 0, err
	}
	var latest reviewRun
	for _, r := range out.CheckRuns {
		if r.ID > latest.ID {
			latest = r
		}
	}
	if latest.ID == 0 || latest.Status == checkCompleted || (!rc.ended.IsZero() && latest.StartedAt.After(rc.ended)) {
		return 0, nil
	}
	return latest.ID, nil
}

// reviewCheckApplied: nothing is left to complete (the check is
// completed, by the reviewer or this action, or superseded).
func (e *Executor) reviewCheckApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	rc, err := parseReviewCheck(a)
	if err != nil {
		return false, err
	}
	id, err := e.unfinishedCheck(ctx, rc, t)
	return id == 0, err
}

// completeReviewCheck posts the notice, then completes the check as
// failed. In that order, a retry after a lost completion finds the notice
// (its own key) and completes the check; a completion first would leave
// a lost notice for good, the check reading as done.
func (e *Executor) completeReviewCheck(ctx context.Context, a action.Action, t Target) error {
	rc, err := parseReviewCheck(a)
	if err != nil {
		return err
	}
	id, err := e.unfinishedCheck(ctx, rc, t)
	if err != nil || id == 0 {
		return err
	}
	if err := e.unfinishedNotice(ctx, a.Target, rc.run, t); err != nil {
		return err
	}
	body := map[string]any{"status": checkCompleted, "conclusion": checkFailure,
		"output": map[string]string{"title": unfinishedTitle, "summary": UnfinishedSummary(rc.run)}}
	return e.W.REST(ctx, t.Repo, githubapp.Checks, http.MethodPatch,
		path("repos", t.Owner, t.Name, "check-runs", strconv.FormatInt(id, 10)), body, nil)
}

// unfinishedNotice posts the review-unfinished notice of the run name
// unless it is there.
func (e *Executor) unfinishedNotice(ctx context.Context, target action.Target, name string, t Target) error {
	n := action.Notice(target, notice.ReviewUnfinished, name)
	done, err := e.noticeApplied(ctx, n, t)
	if err != nil || done {
		return err
	}
	return e.postNotice(ctx, n, t)
}

// UnfinishedSummary is the summary of the check Gordon completes for the
// review run name.
func UnfinishedSummary(name string) string {
	return fmt.Sprintf("The review run `%s` ended without posting its review or completing this check, "+
		"so Gordon marked it failed. Re-review the pull request to review this head again.", name)
}

// unfinishedText is the review-unfinished notice of the run name: its
// check, and the task page link on a private repository only, as for the
// failure notice.
func (e *Executor) unfinishedText(ctx context.Context, name string, t Target) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	if r.Identity.Reviewer == "" {
		return "", worker.Permanent(fmt.Errorf("review run %s has no reviewer", name))
	}
	u := notice.ReviewUnfinishedInfo{Task: name, Check: route.ReviewCheckPrefix + r.Identity.Reviewer,
		Trigger: e.Policy.Trigger, Namespace: e.Namespace}
	task := runTask(r)
	if !e.Links.MayLinkRef(task) {
		return notice.ReviewUnfinishedText(u), nil
	}
	repo, err := e.visibility(ctx, t)
	if err != nil || !repo.Private {
		return notice.ReviewUnfinishedText(u), err
	}
	if u.TaskURL, err = e.Links.RefPage(ctx, task); err != nil {
		return "", err
	}
	return notice.ReviewUnfinishedText(u), nil
}

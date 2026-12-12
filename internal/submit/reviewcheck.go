package submit

import (
	"context"
	"log/slog"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// ReviewCheckPrefix starts a reviewer's check run name:
// review/<reviewer>, which the reviewer Task creates and completes.
const ReviewCheckPrefix = "review/"

// Review check results, the review_run_checks_total result label: the
// check run of the ended review run was completed, still unfinished, or
// missing, or it could not be read.
const (
	CheckCompleted  = "completed"
	CheckUnfinished = "unfinished"
	CheckMissing    = "missing"
	CheckUnread     = "error"
)

// CheckResults lists every review check result.
var CheckResults = []string{CheckCompleted, CheckUnfinished, CheckMissing, CheckUnread}

// CheckReader reads a head's check runs (ghlife.Reads).
type CheckReader interface {
	CheckRuns(ctx context.Context, repo, sha string) ([]event.CheckRun, error)
}

// ReviewChecks is the observer's Ended hook that reads, when a review run
// ends, its review/<reviewer> check run on the head it reviewed, counts
// what it finds and logs a review run that ended with its check
// unfinished or missing: the reviewer exited without posting. It only
// reads and never fails the observation: a read that fails is counted
// and logged. It runs after the observation is recorded, so a retried
// observation does not count or log a run twice.
type ReviewChecks struct {
	GitHub   CheckReader
	Projects []profile.Project
	Metrics  *metrics.Metrics
	Log      *slog.Logger
}

// Finished reads a review run's check; any other run reads nothing.
func (c *ReviewChecks) Finished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	if r.Family != run.PRReview || r.Reviewer == "" || r.HeadSHA == "" {
		return nil
	}
	repo := c.repository(r.Project)
	result, status := c.check(ctx, repo, r)
	c.Metrics.ReviewRunChecks.WithLabelValues(result).Inc()
	if result == CheckCompleted || result == CheckUnread {
		return nil
	}
	c.Log.Warn("review run ended with its check unfinished", "task", r.Name, "repository", repo, "pr", r.PR,
		"head_sha", r.HeadSHA, "phase", t.Phase(), "check", ReviewCheckPrefix+r.Reviewer, "check_status", status)
	return nil
}

// check is the result of the run's check on its head, and the check's
// status ("" when missing or unread).
func (c *ReviewChecks) check(ctx context.Context, repo string, r store.ObservedRun) (string, string) {
	if c.GitHub == nil || repo == "" {
		c.Log.Warn("review check not read", "task", r.Name, "project", r.Project)
		return CheckUnread, ""
	}
	runs, err := c.GitHub.CheckRuns(ctx, repo, r.HeadSHA)
	if err != nil {
		c.Log.Warn("review check not read", "task", r.Name, "repository", repo, "error", err)
		return CheckUnread, ""
	}
	latest, ok := latestCheck(runs, ReviewCheckPrefix+r.Reviewer)
	switch {
	case !ok:
		return CheckMissing, ""
	case latest.Status == event.CheckRunCompleted:
		return CheckCompleted, latest.Status
	}
	return CheckUnfinished, latest.Status
}

// repository is the repository of the named project, "" for none.
func (c *ReviewChecks) repository(project string) string {
	for _, p := range c.Projects {
		if p.Name == project {
			return p.Repository
		}
	}
	return ""
}

// latestCheck is the check run named name of the highest id.
func latestCheck(runs []event.CheckRun, name string) (event.CheckRun, bool) {
	var out event.CheckRun
	found := false
	for _, c := range runs {
		if c.Name == name && (!found || c.ID > out.ID) {
			out, found = c, true
		}
	}
	return out, found
}

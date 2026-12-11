package worker

import (
	"context"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// CheckRecorder records the check runs a readiness read found
// unfinished on a pull request's head (store.Store.RecordUnfinishedChecks).
type CheckRecorder interface {
	RecordUnfinishedChecks(ctx context.Context, repo string, number int, head string,
		checks []store.UnfinishedCheck) error
}

// recordChecks records the latest run of each check name among runs that
// is unfinished (none recorded without a recorder): what the gauge of
// check runs open too long counts. It feeds a metric only, so a failed
// write is logged, never the read's failure.
func (s StateReader) recordChecks(ctx context.Context, pr event.PullRequest, runs []event.CheckRun) {
	if s.Readiness.Checks == nil {
		return
	}
	err := s.Readiness.Checks.RecordUnfinishedChecks(ctx, pr.Repository, pr.Number, pr.HeadSHA, unfinished(runs))
	if err != nil {
		s.logger().Warn("unfinished check runs not recorded", "repository", pr.Repository, "pr", pr.Number,
			"error", err)
	}
}

// unfinished are the checks whose latest run (the highest id) is not
// completed and has a start time, in the order runs first names them.
func unfinished(runs []event.CheckRun) []store.UnfinishedCheck {
	latest := map[string]event.CheckRun{}
	var order []string
	for _, c := range runs {
		cur, seen := latest[c.Name]
		if !seen {
			order = append(order, c.Name)
		}
		if !seen || c.ID > cur.ID {
			latest[c.Name] = c
		}
	}
	var out []store.UnfinishedCheck
	for _, name := range order {
		c := latest[name]
		if name != "" && c.Status != event.CheckRunCompleted && !c.StartedAt.IsZero() {
			out = append(out, store.UnfinishedCheck{Name: name, Started: c.StartedAt})
		}
	}
	return out
}

package submit

import "fmt"

// Why Gordon holds a run back: its variant's concurrency limit is full,
// another unfinished Task holds its branch in its Workspace, or another
// run of its task answers first (one responder per task).
const (
	HoldLimit  = "limit"
	HoldBranch = "branch"
	HoldTask   = "task"
)

// Hold is why a run's submission is deferred.
type Hold struct {
	// Run is the held run's Task name.
	Run    string
	Reason string
	// Variant, Running and Limit describe a full variant limit; Account
	// is the subscription account the limit counts the variant's runs
	// of, "" for a run of no account (one budget per variant).
	Variant        string
	Account        string
	Running, Limit int
	// Branch and Holder are a held branch and the Task holding it; for a
	// task hold, Holder is the run of the task that answers first.
	Branch, Holder string
}

// Message is the hold in a log line or a deferral reason.
func (h Hold) Message() string {
	switch h.Reason {
	case HoldBranch:
		return fmt.Sprintf("branch %s held by %s", h.Branch, h.Holder)
	case HoldTask:
		return fmt.Sprintf("task answered first by %s", h.Holder)
	}
	if h.Account != "" {
		return fmt.Sprintf("variant %s on account %s runs %d of %d", h.Variant, h.Account, h.Running, h.Limit)
	}
	return fmt.Sprintf("variant %s runs %d of %d", h.Variant, h.Running, h.Limit)
}

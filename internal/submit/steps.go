package submit

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// stepLogCut opens a log whose start was cut.
const stepLogCut = "[...]\n"

// StepLogStore records a step run's end (store.Store.RecordStepLog).
type StepLogStore interface {
	RecordStepLog(ctx context.Context, l store.StepLog) error
}

// StepLogs is the observer's hook for post-merge step runs: each one's
// end puts its log (the runner's response) on its task's transcript and
// asks for its task's decision, which runs the next step or announces
// the failure or the end.
type StepLogs struct {
	Store    StepLogStore
	Projects []profile.Project
	// Steps are the routing file's post_merge_steps: the command line's
	// words and the log limit.
	Steps profile.PostMergeSteps
}

// Finished records a step run's end; any other run is not a step's.
func (s *StepLogs) Finished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	if r.Family != run.PostMergeSteps || r.TaskID <= 0 {
		return nil
	}
	i := slices.IndexFunc(s.Projects, func(p profile.Project) bool { return p.Name == r.Project })
	if i < 0 {
		return nil
	}
	return s.Store.RecordStepLog(ctx, store.StepLog{Task: r.TaskID, Project: s.Projects[i].ID, Run: r.Name,
		Phase: t.Phase(), Log: tail(t.Response(), s.Steps.Limits.LogBytes()), Command: s.Steps.CommandWords()})
}

// tail is the last max bytes of log, marked as cut when it was, starting
// on a line when one starts in the kept part, and never inside a UTF-8
// sequence. A max not above the marker's length keeps the marker alone
// (the configured limit is at least profile.MinStepLogBytes).
func tail(log string, max int) string {
	if len(log) <= max {
		return log
	}
	cut := min(len(log)-max+len(stepLogCut), len(log))
	for cut < len(log) && !utf8.RuneStart(log[cut]) {
		cut++
	}
	kept := log[cut:]
	for i := 0; i < len(kept); i++ {
		if kept[i] == '\n' {
			return stepLogCut + kept[i+1:]
		}
	}
	return stepLogCut + kept
}

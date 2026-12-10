package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandComplete: a complete marks an open task done without the
// Won't Do label, after cancelling its live runs; a done task is refused.
func TestCommandComplete(t *testing.T) {
	r := router()
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandComplete}, route.State{Task: inBucket("To-Do", nil)}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if got, want := keys(fd.Actions), []string{"mark-done:vikunja/task/5"}; !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	if fd.Actions[0].After != "" {
		t.Errorf("done waits for %q, want nothing", fd.Actions[0].After)
	}

	tk := inBucket("Doing", []string{"in progress", "queued"}, "claude-opus")
	_, fd = decideCmd(t, r, event.Command{Name: event.CommandComplete}, route.State{Task: tk}, replay.Ledger{Runs: []route.RunRecord{liveRun}})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if got, want := keys(fd.Actions), []string{"cancel-run:vikunja/task/5", "mark-done:vikunja/task/5"}; !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	cancel, done := fd.Actions[0], fd.Actions[1]
	if cancel.Detail != liveRun.Name || done.After != cancel.Key {
		t.Errorf("cancel %+v, done %+v: want task 5's live run %s cancelled, then done", cancel, done, liveRun.Name)
	}

	_, fd = decideCmd(t, r, event.Command{Name: event.CommandComplete}, route.State{Task: &event.Task{ID: 5, ProjectID: 136, Done: true}}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskDone)
}

// TestCompleteStatus: a complete makes an open task done at once; a
// refused one changes nothing.
func TestCompleteStatus(t *testing.T) {
	r := router()
	open := inBucket("Doing", nil, "claude-opus")
	open.Title = "T"
	d, _ := decideCmd(t, r, event.Command{Name: event.CommandComplete}, route.State{Task: open}, replay.Ledger{})
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "done", From: route.OpenStatuses, Seed: sillageSeed})
	done := inBucket("Done", nil, "claude-opus")
	done.Done = true
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandComplete}, route.State{Task: done}, replay.Ledger{})
	expectChange(t, d.StatusChange, nil)
}

func TestWordCommandComplete(t *testing.T) {
	if got, ok := route.WordCommand("<p>/gordon complete</p>", "/gordon"); !ok || got != event.CommandComplete {
		t.Fatalf("word command %q %v, want complete", got, ok)
	}
}

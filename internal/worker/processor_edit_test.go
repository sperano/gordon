package worker

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// TestAgentEditThroughTheProcessor: an agent's stored edit is decided
// from the fresh task into its edit-task action, its transcript entry
// naming the fields changed under the agent that changed them.
func TestAgentEditThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.State.TaskPRs = e.store
	high := event.PriorityHigh
	c := event.Command{Key: event.AgentKeyPrefix + "edit_task-r1", Task: implementTaskID, Name: event.CommandEdit,
		Edit: &event.CommandEditFields{Priority: &high}, Author: "workstation-claude"}
	key, _, err := e.store.AcceptAgentCommand(ctx, c, store.RunBudget)
	if err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	p, ok, err := e.store.CommandProgress(ctx, []string{key})
	if err != nil || !ok || p.State != store.InboxDone || p.Note != "" {
		t.Fatalf("progress %+v, %t, %v; want done", p, ok, err)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE kind = 'edit-task' AND family = 'task-command'
		AND detail = '{"priority":"high","by":"workstation-claude"}'`); n != 1 {
		t.Errorf("%d edit-task actions, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND kind = 'command'
		AND detail = 'edit priority high' AND author = 'workstation-claude'`, implementTaskID); n != 1 {
		t.Errorf("%d edit entries, want 1", n)
	}
}

package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandCreateTaskPriority: a create-task's priority is its task's;
// one naming none gives none.
func TestCommandCreateTaskPriority(t *testing.T) {
	for _, priority := range []string{event.PriorityUrgent, ""} {
		nt := event.CommandNewTask{Title: "T", Priority: priority}
		spec := createSpec(t, router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{}))
		if spec.Priority != priority {
			t.Errorf("priority %q: spec's %q", priority, spec.Priority)
		}
	}
}

// TestCreateSubtasksPriority: each subtask's priority is its task's, a
// subtask naming none none.
func TestCreateSubtasksPriority(t *testing.T) {
	c := createSubtasks(event.CommandNewSubtask{Title: "Look", Mode: event.SubtaskDo, Priority: event.PriorityHigh},
		event.CommandNewSubtask{Title: "Fix", Mode: event.SubtaskDo})
	_, fd := decideCmd(t, router(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 3 {
		t.Fatalf("actions %+v, want two creates and the notice", fd.Actions)
	}
	if look, fix := specOf(t, fd.Actions[0]), specOf(t, fd.Actions[1]); look.Priority != event.PriorityHigh || fix.Priority != "" {
		t.Errorf("priorities %q and %q, want high and none", look.Priority, fix.Priority)
	}
}

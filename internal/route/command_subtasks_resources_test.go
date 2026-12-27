package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCreateSubtasksResources: a subtask's cores and memory choices go
// on its proposal and its create-task's spec (the task row's), and one
// that asks none leaves both empty.
func TestCreateSubtasksResources(t *testing.T) {
	c := createSubtasks(event.CommandNewSubtask{Title: "Big", Mode: event.SubtaskDo, Cores: "cores-8", Memory: "16Gi"},
		event.CommandNewSubtask{Title: "Plain", Mode: event.SubtaskDo})
	d, fd := decideCmd(t, choicesRouter(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	big, plain := specOf(t, fd.Actions[0]), specOf(t, fd.Actions[1])
	if big.Cores != "cores-8" || big.Memory != "16Gi" {
		t.Errorf("first spec cores %q memory %q, want cores-8 16Gi", big.Cores, big.Memory)
	}
	if plain.Cores != "" || plain.Memory != "" {
		t.Errorf("second spec cores %q memory %q, want none", plain.Cores, plain.Memory)
	}
	p := d.Subtasks.Proposals
	if p[0].Cores != "cores-8" || p[0].Memory != "16Gi" || p[1].Cores != "" || p[1].Memory != "" {
		t.Errorf("proposals %+v", p)
	}
}

// TestCreateStandaloneTaskResources: a standalone item's cores and
// memory choices go on its proposal and its create-task's spec too.
func TestCreateStandaloneTaskResources(t *testing.T) {
	c := standaloneTasks(event.CommandNewSubtask{Title: "Big", Mode: event.SubtaskDo, Cores: "cores-2", Memory: "16Gi"})
	d, fd := decideCmd(t, choicesRouter(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if spec := specOf(t, fd.Actions[0]); spec.Cores != "cores-2" || spec.Memory != "16Gi" {
		t.Errorf("spec cores %q memory %q, want cores-2 16Gi", spec.Cores, spec.Memory)
	}
	if p := d.Subtasks.Proposals; len(p) != 1 || !p[0].Standalone || p[0].Cores != "cores-2" || p[0].Memory != "16Gi" {
		t.Errorf("proposals %+v", p)
	}
}

// TestCreateSubtasksUnknownResources: a choice the configuration does
// not list refuses the whole batch, subtasks or standalone tasks, with
// set-resources' reason.
func TestCreateSubtasksUnknownResources(t *testing.T) {
	ok := event.CommandNewSubtask{Title: "A", Mode: event.SubtaskDo, Cores: "cores-2"}
	cores := event.CommandNewSubtask{Title: "B", Mode: event.SubtaskDo, Cores: "cores-64"}
	memory := event.CommandNewSubtask{Title: "B", Mode: event.SubtaskDo, Memory: "1Ti"}
	for _, c := range []struct {
		name   string
		cmd    event.Command
		reason string
	}{
		{"cores", createSubtasks(ok, cores), route.ReasonUnknownCores},
		{"memory", createSubtasks(ok, memory), route.ReasonUnknownMemory},
		{"standalone cores", standaloneTasks(ok, cores), route.ReasonUnknownCores},
		{"standalone memory", standaloneTasks(ok, memory), route.ReasonUnknownMemory},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, choicesRouter(), c.cmd, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Reject, c.reason)
			if len(fd.Actions) != 0 || d.Subtasks != nil {
				t.Errorf("actions %+v, writes %+v, want none", fd.Actions, d.Subtasks)
			}
		})
	}
}

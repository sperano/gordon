package route_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandCreateTaskCopies: the command's copied attachments are the
// spec's, in order; a task without any carries none, and its action's
// detail does not name them.
func TestCommandCreateTaskCopies(t *testing.T) {
	nt := event.CommandNewTask{Title: "T", CopyAttachments: []int64{81, 80}}
	d := router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{})
	if spec := createSpec(t, d); !slices.Equal(spec.CopyAttachments, []int64{81, 80}) {
		t.Fatalf("spec %+v, want attachments 81 and 80 copied", spec)
	}
	if !strings.Contains(d.Families[0].Actions[0].Detail, `"copy_attachments":[81,80]`) {
		t.Fatalf("detail %s does not name the copies", d.Families[0].Actions[0].Detail)
	}
	d = router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), sillageDefaults(), replay.Ledger{})
	if spec := createSpec(t, d); spec.CopyAttachments != nil ||
		strings.Contains(d.Families[0].Actions[0].Detail, "copy_attachments") {
		t.Fatalf("spec %+v, detail %s; want no copies", spec, d.Families[0].Actions[0].Detail)
	}
}

// TestProposalCopies: a proposal's copied attachments, a subtask's and
// a standalone task's, are its spec's; an item without carries none.
func TestProposalCopies(t *testing.T) {
	for name, c := range map[string]event.Command{
		"subtask": createSubtasks(event.CommandNewSubtask{Title: "A", Mode: event.SubtaskDo, CopyAttachments: []int64{9, 3}},
			event.CommandNewSubtask{Title: "B", Mode: event.SubtaskDo}),
		"standalone": standaloneTasks(event.CommandNewSubtask{Title: "A", Mode: event.SubtaskDo,
			CopyAttachments: []int64{9, 3}}, event.CommandNewSubtask{Title: "B", Mode: event.SubtaskDo}),
	} {
		t.Run(name, func(t *testing.T) {
			_, fd := decideCmd(t, router(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if a, b := specOf(t, fd.Actions[0]), specOf(t, fd.Actions[1]); !slices.Equal(a.CopyAttachments, []int64{9, 3}) ||
				b.CopyAttachments != nil {
				t.Fatalf("specs %+v %+v, want the first copying 9 then 3", a, b)
			}
		})
	}
}

package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// archived is a ledger with task 5's row archived (by the Vikunja import)
// in status.
func archived(status string) replay.Ledger {
	return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: status}}, Archived: []int64{5}}
}

// TestCommandsRefuseAnArchivedTask: every command, the agents' included,
// is refused on an archived task, which changes no status and writes
// nothing, whatever the command would have done on a live one.
func TestCommandsRefuseAnArchivedTask(t *testing.T) {
	commands := []event.Command{
		{Name: event.CommandStart}, {Name: event.CommandCancel}, {Name: event.CommandClose},
		{Name: event.CommandReReview}, {Name: event.CommandMergeWhenGreen},
		{Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationRelated, Other: 7}},
		{Name: event.CommandRunSteps}, {Name: event.CommandRetract}, {Name: event.CommandAsk, Text: "why?"},
		{Name: event.CommandComment, Text: "done"}, {Name: event.CommandCreateSubtask, Subtask: &event.CommandSubtask{Title: "sub"}},
		{Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}},
	}
	for _, c := range commands {
		t.Run(string(c.Name), func(t *testing.T) {
			d, fd := decideCmd(t, router(), c, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
				archived(route.StatusDone))
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
			if len(fd.Actions) != 0 || d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Errorf("decision %+v writes on an archived task", d)
			}
		})
	}
}

// TestArchiveDoesNotReachALiveTask: the same start on the task unarchived
// (a row in the same status) dispatches, so the refusal is the archive's.
func TestArchiveDoesNotReachALiveTask(t *testing.T) {
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
		route.State{Task: inBucket("To-Do", nil, "claude-opus")}, rowStatus(route.StatusDone))
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
}

// TestOneWordCommentOnAnArchivedTaskIsUnanswered: the owner's
// `/gordon start` on an archived task gets 👀 and the unanswered notice
// naming the archive.
func TestOneWordCommentOnAnArchivedTaskIsUnanswered(t *testing.T) {
	st := route.State{Task: inBucket("To-Do", nil, "claude-opus")}
	d := router().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon start</p>", "eric"), st,
		archived(route.StatusWontDo))
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
	want := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + route.ReasonTaskArchived}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

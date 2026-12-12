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

// withArguments is command name with the arguments it needs, none for
// those that take none.
func withArguments(name event.CommandName) event.Command {
	c := event.Command{Name: name}
	switch name {
	case event.CommandSetRelation:
		c.Relation = &event.CommandRelation{Kind: event.RelationRelated, Other: 7}
	case event.CommandAsk, event.CommandFanOut, event.CommandComment, event.CommandDo, event.CommandPlan, event.CommandNote:
		c.Text = "why?"
	case event.CommandCreateSubtasks:
		c.Subtasks = &event.CommandSubtasks{Items: []event.CommandNewSubtask{{Title: "sub", Mode: event.SubtaskDo}}}
	case event.CommandApproveSubtasks, event.CommandRejectSubtasks:
		c.Proposals = []int64{1}
	case event.CommandWake:
		c.Wake = 1
	case event.CommandCreateSubtask:
		c.Subtask = &event.CommandSubtask{Title: "sub"}
	case event.CommandSetFlag:
		c.Flag = &event.CommandFlag{Name: event.FlagLocal, Set: true}
	case event.CommandSetFixSuggestions:
		off := false
		c.FixSuggestions = &off
	case event.CommandSetAgent:
		c.Agent = "claude-sonnet"
	case event.CommandMove:
		c.Project = "dummy"
	case event.CommandSetResources:
		c.Resources = &event.CommandResources{Memory: "16Gi"}
	}
	return c
}

// taskCommands are every command on a task (event.CommandNames but those
// on a project), each with its arguments; it fails on one Validate
// refuses, so a new command gets its arguments in withArguments.
func taskCommands(t *testing.T) []event.Command {
	t.Helper()
	var out []event.Command
	for _, name := range event.CommandNames {
		c := withArguments(name)
		if c.Kind() != event.CommandTask {
			continue
		}
		probe := c
		probe.Key, probe.Task = "k", 5
		if err := probe.Validate(); err != nil {
			t.Fatalf("command %s: %v; give it its arguments in withArguments", name, err)
		}
		out = append(out, c)
	}
	return out
}

// TestCommandsRefuseAnArchivedTask: every command on a task, the owner's,
// the web app's and the agents' alike, is refused on an archived task,
// which changes no status and writes nothing, whatever the command would
// have done on a live one.
func TestCommandsRefuseAnArchivedTask(t *testing.T) {
	commands := taskCommands(t)
	if len(commands) != len(event.CommandNames)-2 {
		t.Fatalf("%d task commands of %d, want every one but create-task and chat", len(commands), len(event.CommandNames))
	}
	for _, c := range commands {
		t.Run(string(c.Name), func(t *testing.T) {
			st := route.State{Task: inBucket("To-Do", nil, "claude-opus")}
			d, fd := decideCmd(t, router(), c, st, archived(route.StatusDone))
			if c.Name == event.CommandWake {
				// Gordon's own: only a synthetic command carries it.
				c.Key = "gordon-wake-1"
				d = router().DecideAuthenticated(gordonCmd(t, c), st, archived(route.StatusDone))
				fd = route.FamilyDecision{}
				if len(d.Families) == 1 {
					fd = d.Families[0]
				}
			}
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
			if len(fd.Actions) != 0 || d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Errorf("decision %+v writes on an archived task", d)
			}
		})
	}
}

// relatedEverywhere is task 5 related to task other by every kind.
func relatedEverywhere(other int64) *event.Task {
	t := inBucket("To-Do", nil, "claude-opus")
	r := []event.Related{{ID: other}}
	t.Relations.Parents, t.Relations.Subtasks, t.Relations.Related = r, r, r
	t.Relations.BlockedBy, t.Relations.Blocking = r, r
	return t
}

// TestSetRelationRefusesAnArchivedOtherTask: a live task can neither
// relate to an archived one nor drop a relation to it (Vikunja writes a
// relation on both tasks, and the archived one is read-only), so no new
// work hangs under an archived task.
func TestSetRelationRefusesAnArchivedOtherTask(t *testing.T) {
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusBacklog}}, Archived: []int64{7}}
	for _, kind := range event.RelationKinds {
		for _, remove := range []bool{false, true} {
			task := inBucket("To-Do", nil, "claude-opus")
			if remove {
				task = relatedEverywhere(7)
			}
			c := event.Command{Name: event.CommandSetRelation,
				Relation: &event.CommandRelation{Kind: kind, Other: 7, Remove: remove}}
			d, fd := decideCmd(t, router(), c, route.State{Task: task}, led)
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("%s remove=%v: decision %+v writes a relation to an archived task", kind, remove, d)
			}
		}
	}
}

// TestSetRelationToALiveTaskIsUnchanged: the same relation to a task
// that is not archived is written, so the refusal is the archive's.
func TestSetRelationToALiveTaskIsUnchanged(t *testing.T) {
	c := event.Command{Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: event.RelationParent, Other: 7}}
	_, fd := decideCmd(t, router(), c, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
		replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusBacklog}}, Archived: []int64{8}})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
}

// TestCreateTaskIgnoresTheArchiveButItsRelations: a create-task names a
// project, not a task, so an archived task elsewhere does not refuse it;
// a relation of the new task to an archived task does (Vikunja writes a
// relation on both tasks), and the command's own Relation never validates.
func TestCreateTaskIgnoresTheArchiveButItsRelations(t *testing.T) {
	led := replay.Ledger{Archived: []int64{5, 7}}
	d := router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), sillageDefaults(), led)
	if d.Outcome != route.Act || len(d.Families) != 1 || d.Families[0].Reason != "" {
		t.Fatalf("decision %+v, want the create-task acted", d)
	}
	for _, other := range []int64{5, 11} {
		nt := plainTask()
		nt.Relations = []event.CommandRelation{{Kind: event.RelationRelated, Other: 9}, {Kind: event.RelationParent, Other: other}}
		d = router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), led)
		want, reason := route.Act, ""
		if other == 5 {
			want, reason = route.Reject, route.ReasonTaskArchived
		}
		if len(d.Families) != 1 || d.Families[0].Outcome != want || d.Families[0].Reason != reason {
			t.Fatalf("parent %d: decision %+v, want %v %q", other, d, want, reason)
		}
		if want == route.Reject && len(d.Families[0].Actions) != 0 {
			t.Fatalf("parent %d: actions %+v, want none", other, d.Families[0].Actions)
		}
	}
	c := event.Command{Key: "web-k1", Name: event.CommandCreateTask, Project: "sillage",
		NewTask: &event.CommandNewTask{Title: "T"}, Relation: &event.CommandRelation{Kind: event.RelationParent, Other: 5}}
	if err := c.Validate(); err == nil {
		t.Fatal("a create-task with a relation validates")
	}
}

// TestCreateTaskRefusesAnArchivedTaskOfEveryRelationKind: whatever the
// kind, a relation to an archived task refuses the create-task, while
// the same kind to a live task is acted.
func TestCreateTaskRefusesAnArchivedTaskOfEveryRelationKind(t *testing.T) {
	const archivedTask, liveTask = 5, 11
	led := replay.Ledger{Archived: []int64{archivedTask}}
	for _, kind := range event.RelationKinds {
		for _, other := range []int64{archivedTask, liveTask} {
			nt := plainTask()
			nt.Relations = []event.CommandRelation{{Kind: kind, Other: other}}
			d := router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), led)
			want, reason := route.Act, ""
			if other == archivedTask {
				want, reason = route.Reject, route.ReasonTaskArchived
			}
			if len(d.Families) != 1 || d.Families[0].Outcome != want || d.Families[0].Reason != reason {
				t.Errorf("%s to %d: decision %+v, want %v %q", kind, other, d, want, reason)
			}
		}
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

// TestCancelStopsALiveRunOfAnArchivedTask: a run still live on an
// archived task (done or not) can be cancelled, writing only the stop;
// without a live run a cancel is refused as every command.
func TestCancelStopsALiveRunOfAnArchivedTask(t *testing.T) {
	for _, status := range []string{route.StatusDone, route.StatusRunning} {
		t.Run(status, func(t *testing.T) {
			led := archived(status)
			led.Runs = []route.RunRecord{liveRun}
			task := inBucket("To-Do", nil, "claude-opus")
			task.Done = status == route.StatusDone
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandCancel}, route.State{Task: task}, led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []string{"cancel-run:vikunja/task/5", "post-notice:vikunja/task/5:cancel-stop:" + liveRun.Name}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
		})
	}
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandCancel},
		route.State{Task: inBucket("To-Do", nil, "claude-opus")}, archived(route.StatusDone))
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
}

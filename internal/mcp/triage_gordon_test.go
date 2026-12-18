package mcp

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// gordonTriageID is the Gordon id of a triage task Gordon filed itself,
// its task key its Gordon id.
const gordonTriageID = 300

// withGordonTriage adds the Gordon-only triage task of triageFP, open, to
// a triage fixture.
func withGordonTriage(f *fixture) {
	f.store.rows[gordonTriageID] = gordonRow{gordonTriageID, store.TaskRow{Project: "gordon", Title: "again",
		Status: store.StatusBacklog}}
	f.store.labelled["cluster-triage"] = append(f.store.labelled["cluster-triage"], []store.LabelledTask{
		{ID: 299, Project: "gordon", Title: "other fingerprint", Status: store.StatusDone, Description: triageFP + "Again"},
		{ID: gordonTriageID, Project: "gordon", Title: "again", Status: store.StatusBacklog,
			Description: "Fingerprint: `" + triageFP + "`"},
	}...)
}

// TestFindTriageTasksListsImportedAndGordonsOwn: the triage task imported
// from Vikunja (Gordon 20) and the one Gordon filed itself are both listed,
// oldest first, a longer fingerprint holding it left out.
func TestFindTriageTasksListsImportedAndGordonsOwn(t *testing.T) {
	f, _ := triageFixture(t)
	withGordonTriage(f)
	var got TriageMatches
	if err := json.Unmarshal(f.call(ToolFindTriageTasks, `{"fingerprint":"`+triageFP+`"}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	want := []TriageTask{{TaskID: 20, Project: "hollingsworth", Title: "pr-ready fails", Done: true, Status: "done"},
		{TaskID: gordonTriageID, Project: "gordon", Title: "again", Status: "backlog"}}
	if !reflect.DeepEqual(got.Tasks, want) {
		t.Fatalf("matches %+v, want %+v", got.Tasks, want)
	}
}

// TestFindTriageTasksGordonReadFails: a failed read of Gordon's own
// triage tasks is unavailable.
func TestFindTriageTasksGordonReadFails(t *testing.T) {
	f, _ := triageFixture(t)
	f.store.err = errors.New("db down")
	if got := f.callError(ToolFindTriageTasks, `{"fingerprint":"a/B/c/D"}`); got != "triage tasks unavailable, retry later" {
		t.Fatalf("error %q", got)
	}
}

// TestTriageMovesAndRelatesGordonsOwnFiling: a task labelled
// cluster-triage is moved and related by its task key (its Gordon id for
// one Gordon filed); one without the label is refused.
func TestTriageMovesAndRelatesGordonsOwnFiling(t *testing.T) {
	f, cmds := triageFixture(t)
	withGordonTriage(f)
	accepted(t, f.call(ToolMoveTask, `{"project":"hollingsworth","task_id":300}`))
	r := f.call(ToolFileTriageTask, `{"project":"gordon","title":"T","fingerprint":"`+triageFP+`","related_task_ids":[300]}`)
	if r.IsError {
		t.Fatalf("file: %s", r.Content)
	}
	if len(cmds.accepted) != 2 || cmds.accepted[0].Task != gordonTriageID ||
		!reflect.DeepEqual(cmds.accepted[1].NewTask.Relations,
			[]event.CommandRelation{{Kind: event.RelationRelated, Other: gordonTriageID}}) {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
	f.store.labelErr = errors.New("db down")
	if got := f.callError(ToolMoveTask, `{"project":"gordon","task_id":300}`); got != "task labels unavailable, retry later" {
		t.Fatalf("label read: %q", got)
	}
	f.store.labelErr, f.store.labelled = nil, nil
	if got := f.callError(ToolMoveTask, `{"project":"gordon","task_id":300}`); got != "task 300 is no cluster triage task" {
		t.Fatalf("unlabelled: %q", got)
	}
}

// TestTriageMovesAnImportedTaskByItsTaskKey: an imported triage task
// (Gordon 20) is reached by its task key, its former Vikunja id 2500.
func TestTriageMovesAnImportedTaskByItsTaskKey(t *testing.T) {
	f, cmds := triageFixture(t)
	accepted(t, f.call(ToolMoveTask, `{"project":"gordon","task_id":20,"request_id":"m1"}`))
	want := []event.Command{{Key: "mcp-move_task-m1", Task: 2500, Name: event.CommandMove, Project: "gordon"}}
	if !reflect.DeepEqual(cmds.accepted, want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
}

// TestFindTriageTasksKeepsAnOlderExactMatch: Gordon's own triage tasks of
// a longer fingerprint holding this one, however many and however new,
// never crowd out an older task of the fingerprint itself; a won't-do
// one is done.
func TestFindTriageTasksKeepsAnOlderExactMatch(t *testing.T) {
	f, _ := triageFixture(t)
	exact := store.LabelledTask{ID: gordonTriageID, Project: "gordon", Title: "again", Status: store.StatusWontDo,
		Description: "Fingerprint: `" + triageFP + "`"}
	tasks := []store.LabelledTask{exact}
	for i := range MaxTriageMatches {
		tasks = append(tasks, store.LabelledTask{ID: int64(gordonTriageID + 1 + i), Project: "gordon",
			Title: "longer", Description: triageFP + "Again"})
	}
	f.store.labelled = map[string][]store.LabelledTask{"cluster-triage": tasks}
	var got TriageMatches
	if err := json.Unmarshal(f.call(ToolFindTriageTasks, `{"fingerprint":"`+triageFP+`"}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	want := []TriageTask{{TaskID: gordonTriageID, Project: "gordon", Title: "again", Done: true, Status: "wont_do"}}
	if !reflect.DeepEqual(got.Tasks, want) {
		t.Fatalf("matches %+v, want %+v", got.Tasks, want)
	}
}

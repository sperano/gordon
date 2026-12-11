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
// without a Vikunja task.
const gordonTriageID = 300

// withGordonTriage adds the Gordon-only triage task of triageFP, open, to
// a triage fixture.
func withGordonTriage(f *fixture) {
	f.store.rows[gordonTriageID] = gordonRow{gordonTriageID, store.TaskRow{Project: "gordon", Title: "again",
		Status: store.StatusBacklog}}
	f.store.labelled = map[string][]store.LabelledTask{"cluster-triage": {
		{ID: 299, Project: "gordon", Title: "other fingerprint", Status: store.StatusDone, Description: triageFP + "Again"},
		{ID: gordonTriageID, Project: "gordon", Title: "again", Status: store.StatusBacklog,
			Description: "Fingerprint: `" + triageFP + "`"},
	}}
}

// TestFindTriageTasksAddsGordonsOwn: the Gordon-only triage tasks of the
// fingerprint follow Vikunja's matches, a longer fingerprint holding it
// left out.
func TestFindTriageTasksAddsGordonsOwn(t *testing.T) {
	f, _ := triageFixture(t)
	withGordonTriage(f)
	f.vikunja.tasks = []event.Task{{ID: 2500, Title: "pr-ready fails", Description: triageFP, Done: true,
		Labels: []string{"cluster-triage"}}}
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

// TestTriageMovesAndRelatesGordonsOwnFiling: a Gordon-only task labelled
// cluster-triage is moved and related by its task key (its Gordon id)
// without asking Vikunja; one without the label is refused.
func TestTriageMovesAndRelatesGordonsOwnFiling(t *testing.T) {
	f, cmds := triageFixture(t)
	withGordonTriage(f)
	f.vikunja.err = errors.New("Vikunja must not be read")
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

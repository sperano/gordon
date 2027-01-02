package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// outboxRow is a task related to the own task whose title is long
// enough to read as a dependency when a description names it.
var outboxRow = store.TaskRow{ID: 20, Project: "gordon", Title: "Rework the outbox"}

// withRelatedOutbox relates outboxRow to the own task.
func withRelatedOutbox(f *fixture) {
	f.store.rows[outboxRow.ID] = outboxRow
	f.store.relations[ownTask] = append(f.store.relations[ownTask],
		store.RelatedTask{Kind: store.RelatedRelated, ID: outboxRow.ID, Row: outboxRow})
}

// warningOf is the create_task answer's warning for description and
// the extra arguments extra (each ",<key>":<value>).
func warningOf(t *testing.T, f *fixture, description, extra string) string {
	t.Helper()
	return createdTask(t, f.call(ToolCreateTask, `{"title":"T","description":"`+description+`"`+extra+`}`)).Warning
}

// TestCreateTaskWarnsOfAnUnrecordedDependency: a description that reads
// like a dependency, with no relation recording one, gets a warning
// naming each cue; the call is still queued.
func TestCreateTaskWarnsOfAnUnrecordedDependency(t *testing.T) {
	const head = "the description reads like a dependency ("
	const tail = ") but no relation records it: pass blocked_by or blocking (Gordon task ids, or the request_id " +
		"of an earlier create_task) or relation blocked_by, so Gordon holds the task until the other is done"
	cases := map[string]string{
		"This Depends on the migration.":                                            `"depends on"`,
		"Blocked by the schema change.":                                             `"blocked by"`,
		"Start after the receiver PR is merged.":                                    `"after … is merged"`,
		"Do it after both fixes have been merged.":                                  `"after … is merged"`,
		"Once rework the outbox lands, delete the flag.":                            `the title of task 20 ("Rework the outbox")`,
		"Depends on Rework the Outbox, blocked by review.":                          `"depends on", "blocked by", the title of task 20 ("Rework the outbox")`,
		"Follows M1.6 and M1: short titles do not count, but this depends on them.": `"depends on"`,
	}
	for description, cues := range cases {
		f, cmds := withCreateTask(t, false)
		withRelatedOutbox(f)
		if got, want := warningOf(t, f, description, ""), head+cues+tail; got != want {
			t.Errorf("%q: warning %q, want %q", description, got, want)
		}
		if len(cmds.accepted) != 1 {
			t.Errorf("%q: accepted %+v, want the task queued", description, cmds.accepted)
		}
	}
}

// TestCreateTaskWarnsOfNothingRecordedOrPlain: no warning when the
// description reads like no dependency (or is empty), or when a
// relation records one: relation blocked_by or blocking, or a blocked_by
// or blocking list. A related task's title only counts from
// minCueTitleLength characters, and "after" with no merge is no cue.
func TestCreateTaskWarnsOfNothingRecordedOrPlain(t *testing.T) {
	cases := []struct{ description, extra string }{
		{"Seen in CI.", ""},
		{"", ""},
		{"Seen after M1 shipped; the merged code is fine.", ""},
		{"Depends on the migration.", `,"relation":"blocked_by"`},
		{"Depends on the migration.", `,"relation":"blocking"`},
		{"Depends on the migration.", `,"blocked_by":[8]`},
		{"After Rework the outbox is merged.", `,"blocking":[11]`},
	}
	for _, c := range cases {
		f, _ := withCreateTask(t, false)
		withRelatedOutbox(f)
		if got := warningOf(t, f, c.description, c.extra); got != "" {
			t.Errorf("%q%s: warning %q, want none", c.description, c.extra, got)
		}
	}
}

// TestCreateTaskWarningWithoutRelations: a failed read of the own
// task's relations loses only the title cues: the call is queued, a
// phrase still warns, a related title alone does not.
func TestCreateTaskWarningWithoutRelations(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	withRelatedOutbox(f)
	f.store.relErr = errors.New("db down")
	if got := warningOf(t, f, "Once Rework the outbox lands.", ""); got != "" {
		t.Errorf("title cue without relations: %q, want none", got)
	}
	if got := warningOf(t, f, "Blocked by the fix.", ""); got == "" {
		t.Error("phrase without relations: no warning")
	}
	if len(cmds.accepted) != 2 {
		t.Fatalf("accepted %+v, want both queued", cmds.accepted)
	}
}

// TestWorkstationTasklessCreateTaskWarns: without task_id there are no
// related titles, but a phrase warns.
func TestWorkstationTasklessCreateTaskWarns(t *testing.T) {
	f, _ := workstationFixture(t)
	got := createdTask(t, f.call(ToolCreateTask, `{"project":"gordon","title":"T","description":"Depends on X."}`))
	want := `the description reads like a dependency ("depends on") but no relation records it: pass blocked_by ` +
		"or blocking (Gordon task ids, or the request_id of an earlier create_task) or relation blocked_by, so " +
		"Gordon holds the task until the other is done"
	if got.Warning != want {
		t.Errorf("warning %q, want %q", got.Warning, want)
	}
}

// TestCreateSubtasksWarnsOfAnUnrecordedDependency: each subtask without
// blocked_by whose description reads like a dependency (a phrase, a
// related task's title, another subtask's title) gets its warning,
// joined; a subtask with blocked_by, or with a plain description, none.
func TestCreateSubtasksWarnsOfAnUnrecordedDependency(t *testing.T) {
	f, cmds, _ := withSubtasks(t)
	withRelatedOutbox(f)
	got := accepted(t, f.call(ToolCreateSubtasks, `{"subtasks":[`+
		`{"title":"Add the schema column","description":"Plain."},`+
		`{"title":"Backfill","description":"Run once add the schema column is deployed."},`+
		`{"title":"Drop","description":"Blocked by Rework the outbox.","blocked_by":[1]},`+
		`{"title":"Clean","description":"After the data fix is merged."}]}`))
	want := `subtask 1's description reads like a dependency (the title of subtask 0 ("Add the schema column")) ` +
		"but it has no blocked_by: list the earlier subtasks it waits for, or relate it with set_relation once " +
		`created; subtask 3's description reads like a dependency ("after … is merged") but it has no ` +
		"blocked_by: list the earlier subtasks it waits for, or relate it with set_relation once created"
	if got.Warning != want {
		t.Errorf("warning %q, want %q", got.Warning, want)
	}
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the subtasks queued", cmds.accepted)
	}
	plain := accepted(t, f.call(ToolCreateSubtasks, `{"subtasks":[{"title":"One","description":"Plain."}]}`))
	if plain.Warning != "" {
		t.Errorf("plain subtasks: warning %q, want none", plain.Warning)
	}
}

// TestCreateTaskTitleCueBoundary: a related task's title is a cue from
// minCueTitleLength characters (multi-byte ones counted once), not one
// shorter.
func TestCreateTaskTitleCueBoundary(t *testing.T) {
	const head = "the description reads like a dependency ("
	const tail = ") but no relation records it: pass blocked_by or blocking (Gordon task ids, or the request_id " +
		"of an earlier create_task) or relation blocked_by, so Gordon holds the task until the other is done"
	cases := []struct{ title, want string }{
		{"Seven 7", ""},
		{"Eight 88", head + `the title of task 21 ("Eight 88")` + tail},
		{"Réseau7", ""},
	}
	for _, c := range cases {
		f, _ := withCreateTask(t, false)
		row := store.TaskRow{ID: 21, Project: "gordon", Title: c.title}
		f.store.rows[row.ID] = row
		f.store.relations[ownTask] = append(f.store.relations[ownTask],
			store.RelatedTask{Kind: store.RelatedRelated, ID: row.ID, Row: row})
		if got := warningOf(t, f, "Once "+c.title+" lands, go.", ""); got != c.want {
			t.Errorf("title %q: warning %q, want %q", c.title, got, c.want)
		}
	}
}

// TestCreateTaskAfterMergedBounds: "after … is merged" is a cue while at
// most afterMergedGap characters part the two, within one sentence and
// one line.
func TestCreateTaskAfterMergedBounds(t *testing.T) {
	const want = `the description reads like a dependency ("after … is merged") but no relation records it: pass ` +
		"blocked_by or blocking (Gordon task ids, or the request_id of an earlier create_task) or relation " +
		"blocked_by, so Gordon holds the task until the other is done"
	// The gap counts the spaces around the words between "after" and "is";
	// a description is sent as JSON, so \\n is a newline.
	cases := []struct{ description, want string }{
		{"after " + strings.Repeat("x", afterMergedGap-2) + " is merged", want},
		{"after " + strings.Repeat("x", afterMergedGap-1) + " is merged", ""},
		{"Seen after the fix. The other one is merged.", ""},
		{"Seen after the fix\\nThe other one is merged.", ""},
	}
	for _, c := range cases {
		f, _ := withCreateTask(t, false)
		if got := warningOf(t, f, c.description, ""); got != c.want {
			t.Errorf("%q: warning %q, want %q", c.description, got, c.want)
		}
	}
}

// TestCreateSubtasksOwnTitleIsNoCue: a subtask's description naming its
// own title reads like no dependency.
func TestCreateSubtasksOwnTitleIsNoCue(t *testing.T) {
	f, _, _ := withSubtasks(t)
	got := accepted(t, f.call(ToolCreateSubtasks, `{"subtasks":[`+
		`{"title":"Rename the column","description":"Rename the column in every query."},`+
		`{"title":"Other","description":"Plain."}]}`))
	if got.Warning != "" {
		t.Errorf("warning %q, want none", got.Warning)
	}
}

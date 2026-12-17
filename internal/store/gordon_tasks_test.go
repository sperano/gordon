package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestWorkerRoleCreatesAGordonOnlyTaskAndQueuesItsFirstMessage: the
// worker role may create a Gordon-only task with its labels and
// relations, write them later (a trusted label add taking over an
// untrusted one), and queue the created task's ask.
func TestWorkerRoleCreatesAGordonOnlyTaskAndQueuesItsFirstMessage(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(2309, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	id, created, err := ws.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/k", Row: store.TaskRow{
		Project: "gordon", Title: "T", Mode: store.ModeAsk}, Labels: []store.TaskLabel{{Title: "discuss"}},
		Relations: []store.KeyedRelation{{Kind: store.VikunjaParentTask, Other: 2309}}})
	if err != nil || !created {
		t.Fatalf("worker CreateGordonTask = %d, %v, %v", id, created, err)
	}
	if err := ws.SetTaskLabel(ctx, id, "local", "gordon-bot", true, false); err != nil {
		t.Fatalf("worker SetTaskLabel = %v", err)
	}
	if err := ws.SetTaskLabel(ctx, id, "local", "eric", true, true); err != nil {
		t.Fatalf("worker trusted SetTaskLabel = %v", err)
	}
	if g, _, err := owner.GordonTaskByKey(ctx, id); err != nil || !reflect.DeepEqual(g.Labels,
		[]store.TaskLabel{{Title: "discuss"}, {Title: "local", CreatedBy: "eric"}}) {
		t.Fatalf("labels after a trusted add = %+v, %v; want local taken over by eric", g.Labels, err)
	}
	if err := ws.SyncGordonAutoMerge(ctx, id, "local", "eric"); err != nil || !autoMergeOf(t, owner, id) {
		t.Fatalf("worker SyncGordonAutoMerge = %v", err)
	}
	if err := ws.SetTaskLabel(ctx, id, "discuss", "", false, false); err != nil {
		t.Fatalf("worker SetTaskLabel off = %v", err)
	}
	if err := ws.SetGordonAgent(ctx, id, "claude-opus"); err != nil {
		t.Fatalf("worker SetGordonAgent = %v", err)
	}
	if _, err := ws.SetKeyedRelation(ctx, id, store.VikunjaParentTask, 2309, true); err != nil {
		t.Fatalf("worker SetKeyedRelation remove = %v", err)
	}
	if err := ws.CloseGordonTask(ctx, id); err != nil {
		t.Fatalf("worker CloseGordonTask = %v", err)
	}
	d, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: id, Name: event.CommandAsk, Text: "why?"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{d}); n != 1 || err != nil {
		t.Fatalf("worker Enqueue of the ask = %d, %v; want 1", n, err)
	}
	if queued, err := ws.Queued(ctx, d.DeliveryKey); !queued || err != nil {
		t.Fatalf("Queued = %v, %v", queued, err)
	}
}

// newGordon creates a Gordon-only task of project gordon keyed key,
// failing the test on an error, and returns its Gordon id.
func newGordon(t *testing.T, s *store.Store, key string, rels ...store.KeyedRelation) int64 {
	t.Helper()
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: key, Row: store.TaskRow{Project: "gordon",
		Title: "G " + key}, Relations: rels})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// gordonIDFloor is migration 0043's floor of Gordon-only task ids.
const gordonIDFloor = 1000000

// TestGordonOnlyIDsAboveTheFloor: Gordon ids drawn one per synced
// Vikunja task run in Vikunja's range, yet a Gordon-only task created
// after them takes an id at or above the floor, clear of every Vikunja
// id, and no Gordon-only row can hold one below it.
func TestGordonOnlyIDsAboveTheFloor(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog),
		taskRow(3, store.StatusBacklog), taskRow(4, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if id := newGordon(t, s, "task:12/floor"); id < gordonIDFloor {
		t.Fatalf("Gordon-only id %d, want at least %d", id, gordonIDFloor)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `INSERT INTO tasks (id, project, title, status, mode) OVERRIDING SYSTEM VALUE
		VALUES (5, 'gordon', 'T', 'backlog', 'do')`)
	if pgErr := (*pgconn.PgError)(nil); !errors.As(err, &pgErr) || pgErr.ConstraintName != "tasks_gordon_only_id_floor" {
		t.Fatalf("a Gordon-only row below the floor: %v, want the floor's check violation", err)
	}
}

// TestTaskKeysStayApart: a task from Vikunja keeps its Vikunja id as its
// key, read back by it with its own Gordon id, and a Vikunja task synced
// with a Gordon-only task's id fails rather than share its key.
func TestTaskKeysStayApart(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:12/k")
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(2309, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 2309 AND task_key = 2309`); n != 1 {
		t.Fatal("a Vikunja task's key is not its Vikunja id")
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(id, store.StatusBacklog)}, nil); err == nil {
		t.Fatal("a Vikunja task with a Gordon-only task's id synced")
	}
	if g, ok, err := s.GordonTaskByKey(ctx, 2309); !ok || err != nil || g.ID != gordonID(t, s, 2309) || g.Row.Key != 2309 {
		t.Fatalf("GordonTaskByKey(Vikunja task) = %d (key %d), %v, %v; want Gordon id %d, key 2309", g.ID, g.Row.Key,
			ok, err, gordonID(t, s, 2309))
	}
	if g, ok, err := s.GordonTaskByKey(ctx, id); !ok || err != nil || g.ID != id || g.Row.Key != id {
		t.Fatalf("GordonTaskByKey(Gordon-only task) = %d (key %d), %v, %v; want %d", g.ID, g.Row.Key, ok, err, id)
	}
	if _, ok, err := s.GordonTaskByKey(ctx, 99999); ok || err != nil {
		t.Fatalf("GordonTaskByKey(none) = %v, %v; want not found", ok, err)
	}
	if got, err := s.TaskIDByKey(ctx, 2309); err != nil || got != gordonID(t, s, 2309) {
		t.Fatalf("TaskIDByKey = %d, %v", got, err)
	}
	if _, err := s.TaskIDByKey(ctx, 99999); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("TaskIDByKey(none) = %v", err)
	}
}

// TestSetTaskLabel: a Gordon-only task's label is put on as created by
// its creator, kept once (an untrusted add keeps its creator, a trusted
// one takes it over), and taken off; a flag's label sets its flag; a
// task imported from Vikunja takes it by its key; no task is ErrNoTask.
func TestSetTaskLabel(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:12/k")
	for _, l := range []store.TaskLabel{{"auto-merge", "eric"}, {"auto-merge", "other"}, {"manual steps after merge", "g"}} {
		if err := s.SetTaskLabel(ctx, id, l.Title, l.CreatedBy, true, false); err != nil {
			t.Fatal(err)
		}
	}
	g, _, _ := s.GordonTaskByKey(ctx, id)
	if want := []store.TaskLabel{{"auto-merge", "eric"}, {"manual steps after merge", "g"}}; !reflect.DeepEqual(g.Labels, want) || !g.Row.ManualSteps {
		t.Fatalf("labels %+v (manual steps %v), want %+v and the flag", g.Labels, g.Row.ManualSteps, want)
	}
	if err := s.SetTaskLabel(ctx, id, "manual steps after merge", "", false, false); err != nil {
		t.Fatal(err)
	}
	if g, _, _ = s.GordonTaskByKey(ctx, id); len(g.Labels) != 1 || g.Row.ManualSteps {
		t.Fatalf("labels %+v (manual steps %v), want only auto-merge, flag off", g.Labels, g.Row.ManualSteps)
	}
	if ok, err := s.HasTaskLabel(ctx, id, "auto-merge"); !ok || err != nil {
		t.Fatalf("HasTaskLabel = %v, %v", ok, err)
	}
	if err := s.SetTaskLabel(ctx, id, "auto-merge", "trusted", true, true); err != nil {
		t.Fatal(err)
	}
	if g, _, _ = s.GordonTaskByKey(ctx, id); !reflect.DeepEqual(g.Labels, []store.TaskLabel{{"auto-merge", "trusted"}}) {
		t.Fatalf("labels %+v after a trusted add, want the trusted creator's", g.Labels)
	}
	importTaskAs(t, s, dbURL, 2309, "eric")
	if err := s.SetTaskLabel(ctx, 2309, "local", "gordon-bot", true, false); err != nil {
		t.Fatalf("label on an imported task: %v", err)
	}
	if g, _, err := s.GordonTaskByKey(ctx, 2309); err != nil || !g.Row.Local ||
		!reflect.DeepEqual(g.Labels, []store.TaskLabel{{"local", "gordon-bot"}}) {
		t.Fatalf("imported task: labels %+v (local %v), %v; want local by gordon-bot and the flag", g.Labels,
			g.Row.Local, err)
	}
	if err := s.SetTaskLabel(ctx, 99999, "auto-merge", "", true, false); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("label on no task: %v, want ErrNoTask", err)
	}
}

// importTaskAs records Vikunja task id as the retired Vikunja import
// left it, created by creator (its snapshot's created_by), with a
// description holding triageText, and returns its Gordon id.
func importTaskAs(t *testing.T, s *store.Store, dbURL string, id int64, creator string) int64 {
	t.Helper()
	if _, err := s.SyncTasks(ctx, []store.TaskRow{withDescription(taskRow(id, store.StatusBacklog), triageText)}, nil); err != nil {
		t.Fatalf("SyncTasks %d: %v", id, err)
	}
	snapshot := fmt.Sprintf(`{"id":%d,"created_by":{"username":%q}}`, id, creator)
	storetest.Exec(t, dbURL, `INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot)
		SELECT $1, id, $2, $3::jsonb FROM tasks WHERE task_key = $1`, id, int64(importProject), snapshot)
	return gordonID(t, s, id)
}

// triageText is the description an imported task of these tests holds.
const triageText = "fp a/B/c/D"

// TestGordonTaskByKeyReadsAnImportedTask: a task imported from Vikunja
// reads by its Vikunja id with its Gordon id, its creator from its import
// snapshot, its auto-merge flag and its labels; a task only synced (no
// import snapshot) has no creator.
func TestGordonTaskByKeyReadsAnImportedTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	gid := importTaskAs(t, s, dbURL, 2309, "eric")
	storetest.Exec(t, dbURL, `UPDATE tasks SET flag_auto_merge = true WHERE id = $1`, gid)
	if err := s.SetTaskLabel(ctx, 2309, "auto-merge", "eric", true, true); err != nil {
		t.Fatal(err)
	}
	g, ok, err := s.GordonTaskByKey(ctx, 2309)
	if !ok || err != nil {
		t.Fatalf("GordonTaskByKey = %v, %v", ok, err)
	}
	if g.ID != gid || g.Row.Key != 2309 || g.Creator != "eric" || !g.Row.AutoMerge || g.Description != triageText ||
		!reflect.DeepEqual(g.Labels, []store.TaskLabel{{"auto-merge", "eric"}}) {
		t.Fatalf("task %+v; want Gordon id %d, key 2309, creator eric, auto-merge, its description and label", g, gid)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(2310, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if g, ok, err := s.GordonTaskByKey(ctx, 2310); !ok || err != nil || g.Creator != "" || g.Row.AutoMerge {
		t.Fatalf("synced task: creator %q, auto-merge %v, %v, %v; want none", g.Creator, g.Row.AutoMerge, ok, err)
	}
}

// TestSetKeyedRelation: each Vikunja relation kind is stored in Gordon's
// one direction, by task key, read back from both sides; a repeat changes
// nothing, a removal deletes it, an unknown kind fails.
func TestSetKeyedRelation(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(2309, store.StatusDone)}, nil); err != nil {
		t.Fatal(err)
	}
	a, b := newGordon(t, s, "task:12/a"), newGordon(t, s, "task:12/b")
	vik := gordonID(t, s, 2309)
	for _, c := range []struct {
		kind  string
		other int64
		want  []store.KeyedRelated
	}{
		{store.VikunjaParentTask, 2309, []store.KeyedRelated{{Kind: store.RelatedParent, Key: 2309, GordonID: vik, Project: "gordon", Title: "T", Done: true}}},
		{store.VikunjaSubtask, 2309, []store.KeyedRelated{{Kind: store.RelatedSubtask, Key: 2309, GordonID: vik, Project: "gordon", Title: "T", Done: true}}},
		{store.VikunjaBlocked, b, []store.KeyedRelated{{Kind: store.RelatedBlockedBy, Key: b, GordonID: b, Project: "gordon", Title: "G task:12/b"}}},
		{store.VikunjaBlocking, b, []store.KeyedRelated{{Kind: store.RelatedBlocking, Key: b, GordonID: b, Project: "gordon", Title: "G task:12/b"}}},
		{store.VikunjaRelated, b, []store.KeyedRelated{{Kind: store.RelatedRelated, Key: b, GordonID: b, Project: "gordon", Title: "G task:12/b"}}},
	} {
		for i, want := range []bool{true, false} {
			if changed, err := s.SetKeyedRelation(ctx, a, c.kind, c.other, false); err != nil || changed != want {
				t.Fatalf("%s #%d: changed %v, %v; want %v", c.kind, i, changed, err, want)
			}
		}
		if has, err := s.HasKeyedRelation(ctx, a, c.kind, c.other); !has || err != nil {
			t.Fatalf("%s: has = %v, %v", c.kind, has, err)
		}
		if g, _, _ := s.GordonTaskByKey(ctx, a); !reflect.DeepEqual(g.Relations, c.want) {
			t.Fatalf("%s: relations %+v, want %+v", c.kind, g.Relations, c.want)
		}
		if changed, err := s.SetKeyedRelation(ctx, a, c.kind, c.other, true); err != nil || !changed {
			t.Fatalf("%s: removal changed %v, %v", c.kind, changed, err)
		}
		if has, _ := s.HasKeyedRelation(ctx, a, c.kind, c.other); has {
			t.Fatalf("%s: still related", c.kind)
		}
	}
	if _, err := s.SetKeyedRelation(ctx, a, "sibling", b, false); err == nil {
		t.Fatal("unknown kind: no error")
	}
	if _, err := s.HasKeyedRelation(ctx, a, "sibling", b); err == nil {
		t.Fatal("unknown kind read: no error")
	}
	if _, err := s.SetKeyedRelation(ctx, a, store.VikunjaRelated, 77, false); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("relation to no task: %v", err)
	}
}

// TestRelatedPairInEitherOrder: a related pair set from its higher
// Gordon id is stored once, lower first, and read from either side.
func TestRelatedPairInEitherOrder(t *testing.T) {
	s, dbURL := storetest.Open(t)
	a, b := newGordon(t, s, "task:12/a"), newGordon(t, s, "task:12/b")
	if _, err := s.SetKeyedRelation(ctx, b, store.VikunjaRelated, a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetKeyedRelation(ctx, a, store.VikunjaRelated, b, false); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_relations WHERE task_id = $1 AND other_id = $2 AND kind = 'related'`,
		a, b); n != 1 {
		t.Fatalf("%d related rows, want 1 (lower id first)", n)
	}
	for _, from := range []int64{a, b} {
		if has, err := s.HasKeyedRelation(ctx, from, store.VikunjaRelated, a+b-from); !has || err != nil {
			t.Fatalf("from %d: has = %v, %v", from, has, err)
		}
	}
}

// TestSetGordonAgentAndClose: a Gordon-only task's agent is set and
// cleared; closing it makes it done, or won't do with the won't-do
// label, and a closed one keeps its status; a task imported from Vikunja
// is set and closed by its key; no task is ErrNoTask.
func TestSetGordonAgentAndClose(t *testing.T) {
	s, dbURL := storetest.Open(t)
	a, b := newGordon(t, s, "task:12/a"), newGordon(t, s, "task:12/b")
	if err := s.SetGordonAgent(ctx, a, "claude-opus"); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GordonTaskByKey(ctx, a); g.Row.Agent != "claude-opus" {
		t.Fatalf("agent %q", g.Row.Agent)
	}
	if err := s.SetGordonAgent(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GordonTaskByKey(ctx, a); g.Row.Agent != "" {
		t.Fatalf("agent %q, want none", g.Row.Agent)
	}
	if err := s.SetTaskLabel(ctx, b, "Won't Do", "", true, false); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]store.TaskStatus{a: store.StatusDone, b: store.StatusWontDo} {
		for range 2 {
			if err := s.CloseGordonTask(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if g, _, _ := s.GordonTaskByKey(ctx, id); g.Row.Status != want || !g.Done() {
			t.Fatalf("task %d: status %s, want %s", id, g.Row.Status, want)
		}
	}
	if err := s.SetTaskLabel(ctx, b, "Won't Do", "", false, false); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseGordonTask(ctx, b); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GordonTaskByKey(ctx, b); g.Row.Status != store.StatusWontDo {
		t.Fatalf("closed task: status %s, want won't do kept", g.Row.Status)
	}
	importTaskAs(t, s, dbURL, 2309, "eric")
	if err := s.SetGordonAgent(ctx, 2309, "claude-opus"); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseGordonTask(ctx, 2309); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GordonTaskByKey(ctx, 2309); g.Row.Agent != "claude-opus" || g.Row.Status != store.StatusDone {
		t.Fatalf("imported task: agent %q, status %s; want claude-opus, done", g.Row.Agent, g.Row.Status)
	}
	if err := s.SetGordonAgent(ctx, 9, "x"); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("agent of no task: %v, want ErrNoTask", err)
	}
	if err := s.CloseGordonTask(ctx, 9); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("close of no task: %v, want ErrNoTask", err)
	}
}

// TestGordonTasksLabelled: the newest tasks carrying the label whose
// description holds the text and that keep accepts, oldest first: newer
// refused ones never take the place of older kept ones; a task imported
// from Vikunja is listed as a Gordon-created one is.
func TestGordonTasksLabelled(t *testing.T) {
	s, dbURL := storetest.Open(t)
	var ids []int64
	for i, desc := range []string{"fp a/B/c/D", "fp a/B/c/D", "other", "fp a/B/c/D", "fp a/B/c/DE", "fp a/B/c/DE"} {
		id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: fmt.Sprintf("task:12/%d", i),
			Row: store.TaskRow{Project: "gordon", Title: "T", Description: &desc}, Labels: []store.TaskLabel{{Title: "cluster-triage"}}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	unlabelled := "fp a/B/c/D"
	newGordonDesc(t, s, "task:12/u", unlabelled)
	keep := func(d string) bool { return !strings.Contains(d, "a/B/c/DE") }
	got, err := s.GordonTasksLabelled(ctx, "cluster-triage", "a/B/c/D", keep, 2)
	if err != nil || len(got) != 2 || got[0].ID != ids[1] || got[1].ID != ids[3] || got[1].Status != store.StatusBacklog {
		t.Fatalf("labelled = %+v, %v; want tasks %d and %d", got, err, ids[1], ids[3])
	}
	imported := importTaskAs(t, s, dbURL, 2309, "eric")
	if err := s.SetTaskLabel(ctx, 2309, "cluster-triage", "", true, false); err != nil {
		t.Fatal(err)
	}
	got, err = s.GordonTasksLabelled(ctx, "cluster-triage", "a/B/c/D", keep, 3)
	if err != nil || len(got) != 3 || got[0].ID != ids[1] || got[1].ID != ids[3] || got[2].ID != imported ||
		got[2].Project != "gordon" || got[2].Description != triageText {
		t.Fatalf("labelled = %+v, %v; want tasks %d, %d and the imported %d", got, err, ids[1], ids[3], imported)
	}
}

// newGordonDesc creates a Gordon-only task with a description.
func newGordonDesc(t *testing.T, s *store.Store, key, desc string) int64 {
	t.Helper()
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: key, Row: store.TaskRow{Project: "gordon",
		Title: "T", Description: &desc}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestGordonOnlyTranscriptByKey: a Gordon-only task's transcript is keyed
// by its Gordon id: its description edit and a subtask's status change
// are recorded on it and read back by its Gordon id.
func TestGordonOnlyTranscriptByKey(t *testing.T) {
	s, _ := storetest.Open(t)
	parent := newGordon(t, s, "task:12/p")
	sub := newGordon(t, s, "subtask:p/1", store.KeyedRelation{Kind: store.VikunjaParentTask, Other: parent})
	if _, err := s.EditTaskDescription(ctx, parent, "new *text*", "eric"); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseGordonTask(ctx, sub); err != nil {
		t.Fatal(err)
	}
	vikunja, entries, err := s.TaskTranscript(ctx, parent, 0, 10)
	if err != nil || vikunja != store.NoVikunjaID {
		t.Fatalf("transcript: Vikunja id %d, %v", vikunja, err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, string(e.Kind)+"/"+e.Detail+"/"+e.Ref)
	}
	want := []string{"subtask_event/added/" + strconv.FormatInt(sub, 10), "command/edit-description/",
		"subtask_event/done/" + strconv.FormatInt(sub, 10)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
}

// TestStatusChangeOnAGordonOnlyTask: a decision's seeded status change
// naming a Gordon-only task's key changes its row and inserts none (no
// Vikunja task of that id is seeded).
func TestStatusChangeOnAGordonOnlyTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:12/k")
	accept(t, s, "k1")
	dec := ignored()
	dec.StatusChange = &route.StatusChange{TaskID: id, Status: route.StatusRunning,
		Seed: &route.TaskSeed{Project: "gordon", Title: "Seed", Mode: profile.ModeImplement}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GordonTaskByKey(ctx, id); g.Row.Status != store.StatusRunning || g.Row.Title != "G task:12/k" {
		t.Fatalf("row %+v, want the Gordon-only task running, its title kept", g.Row)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE `+notGlobalChat); n != 1 {
		t.Fatalf("%d task rows, want 1", n)
	}
}

// TestGordonOnlyAutoMerge: a Gordon-only task created with the flag
// carries it; SyncGordonAutoMerge sets it to whether the task carries the
// label as the creator made it, on a task imported from Vikunja too; no
// task is ErrNoTask.
func TestGordonOnlyAutoMerge(t *testing.T) {
	s, dbURL := storetest.Open(t)
	created, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/am",
		Row: store.TaskRow{Project: "gordon", Title: "T", AutoMerge: true}})
	if err != nil || !autoMergeOf(t, s, created) {
		t.Fatalf("created with the flag: %v, flag %v", err, autoMergeOf(t, s, created))
	}
	id := newGordon(t, s, "task:12/k")
	for _, c := range []struct {
		creator string
		on      bool
		want    bool
	}{{"mallory", true, false}, {"eric", true, true}, {"eric", false, false}} {
		if err := s.SetTaskLabel(ctx, id, "auto-merge", c.creator, c.on, c.creator == "eric"); err != nil {
			t.Fatal(err)
		}
		if err := s.SyncGordonAutoMerge(ctx, id, "auto-merge", "eric"); err != nil {
			t.Fatal(err)
		}
		if got := autoMergeOf(t, s, id); got != c.want {
			t.Fatalf("label by %s on %v: flag %v, want %v", c.creator, c.on, got, c.want)
		}
	}
	importTaskAs(t, s, dbURL, 2309, "eric")
	if err := s.SetTaskLabel(ctx, 2309, "auto-merge", "eric", true, true); err != nil {
		t.Fatal(err)
	}
	if autoMergeOf(t, s, 2309) {
		t.Fatal("imported task: flag set before the sync")
	}
	if err := s.SyncGordonAutoMerge(ctx, 2309, "auto-merge", "eric"); err != nil || !autoMergeOf(t, s, 2309) {
		t.Fatalf("imported task: %v, flag %v; want the flag set", err, autoMergeOf(t, s, 2309))
	}
	if err := s.SyncGordonAutoMerge(ctx, 99999, "auto-merge", "eric"); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
}

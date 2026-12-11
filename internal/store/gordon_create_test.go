package store_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestCreateGordonTask: a Gordon-only task is created once per create
// key, in the backlog, its empty agent and effort its project's
// defaults, its mode do when none is given, with its labels and
// relations; its task key is its Gordon id, and it has no Vikunja id.
func TestCreateGordonTask(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeDo, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(2309, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	desc := "<p>D</p>"
	nt := store.NewGordonTask{CreateKey: "task:12/k", Row: store.TaskRow{Project: "gordon", Title: "T", Local: true,
		Description: &desc}, Labels: []store.TaskLabel{{Title: "local", CreatedBy: "gordon-bot"}},
		Relations: []store.KeyedRelation{{Kind: store.VikunjaParentTask, Other: 2309}}}
	id, created, err := s.CreateGordonTask(ctx, nt)
	if err != nil || !created {
		t.Fatalf("create = %d, %v, %v", id, created, err)
	}
	nt.Row.Title = "changed"
	if again, created, err := s.CreateGordonTask(ctx, nt); again != id || created || err != nil {
		t.Fatalf("repeated create = %d, %v, %v; want %d, not created", again, created, err, id)
	}
	g, ok, err := s.GordonTaskByKey(ctx, id)
	if err != nil || !ok {
		t.Fatalf("read = %v, %v", ok, err)
	}
	want := store.GordonTask{ID: id, Row: store.TaskRow{Key: id, Project: "gordon", Title: "T", Status: store.StatusBacklog,
		Mode: store.ModeDo, Agent: "claude-fable", Effort: "low", Local: true},
		Description: desc, CreatedKey: "task:12/k", Labels: []store.TaskLabel{{Title: "local", CreatedBy: "gordon-bot"}},
		Relations: []store.KeyedRelated{{Kind: store.RelatedParent, Key: 2309, GordonID: gordonID(t, s, 2309),
			Project: "gordon", Title: "T"}}}
	if !reflect.DeepEqual(g, want) {
		t.Fatalf("task %+v\nwant %+v", g, want)
	}
	if row, err := s.TaskByID(ctx, id); err != nil || row.VikunjaID != store.NoVikunjaID || row.Key != id {
		t.Fatalf("row %+v, %v; want no Vikunja id, key %d", row, err, id)
	}
	if got, ok, err := s.GordonTaskByCreateKey(ctx, "task:12/k"); got != id || !ok || err != nil {
		t.Fatalf("by create key = %d, %v, %v", got, ok, err)
	}
	if _, ok, err := s.GordonTaskByCreateKey(ctx, "task:12/none"); ok || err != nil {
		t.Fatalf("unknown create key = %v, %v", ok, err)
	}
}

// TestCreateGordonTaskRefusals: a create without its key, or related to
// no task, creates nothing.
func TestCreateGordonTaskRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: " ", Row: store.TaskRow{Project: "gordon"}}); !errors.Is(err, store.ErrNoCreateKey) {
		t.Fatalf("no key: %v", err)
	}
	_, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/k", Row: store.TaskRow{Project: "gordon"},
		Relations: []store.KeyedRelation{{Kind: store.VikunjaBlocked, Other: 99}}})
	if !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("relation to no task: %v", err)
	}
	_, _, err = s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/j", Row: store.TaskRow{Project: "gordon"},
		Relations: []store.KeyedRelation{{Kind: "sibling", Other: 99}}})
	if err == nil || err.Error() != `relation kind "sibling"` {
		t.Fatalf("unknown kind: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks`); n != 0 {
		t.Fatalf("%d tasks, want none", n)
	}
}

// TestPushRuleTask: a rule's newest task open or closed is a Gordon-only
// push task carrying its mark, or a task Vikunja holds carrying it;
// another Gordon-only task carrying the mark counts for nothing.
func TestPushRuleTask(t *testing.T) {
	s, _ := storetest.Open(t)
	mark := "gordon:push-task=docs@"
	withMark := func(sha string) *string { d := "<p><code>" + mark + sha + "</code></p>"; return &d }
	if _, err := s.SyncTasks(ctx, []store.TaskRow{withDescriptionPtr(taskRow(2309, store.StatusDone), withMark("aaa"))}, nil); err != nil {
		t.Fatal(err)
	}
	pasted, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/x",
		Row: store.TaskRow{Project: "gordon", Title: "P", Description: withMark("ccc")}})
	if err != nil {
		t.Fatal(err)
	}
	if key, _, ok, err := s.PushRuleTask(ctx, "gordon", mark, false); ok || err != nil {
		t.Fatalf("open = %d, %v, %v; want none (task %d's mark was pasted)", key, ok, err, pasted)
	}
	open, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "push-task:docs/bbb",
		Row: store.TaskRow{Project: "gordon", Title: "Push", Description: withMark("bbb")}})
	if err != nil {
		t.Fatal(err)
	}
	if key, desc, ok, err := s.PushRuleTask(ctx, "gordon", mark, false); key != open || !ok || err != nil || desc != *withMark("bbb") {
		t.Fatalf("open = %d %q, %v, %v; want %d", key, desc, ok, err, open)
	}
	if key, _, ok, err := s.PushRuleTask(ctx, "gordon", mark, true); key != 2309 || !ok || err != nil {
		t.Fatalf("closed = %d, %v, %v; want the Vikunja one", key, ok, err)
	}
	if _, _, ok, _ := s.PushRuleTask(ctx, "other", mark, true); ok {
		t.Fatal("another project's: found")
	}
}

// TestMarkedTaskExists: the task of a purpose is its create key's, or a
// Vikunja-held task of the project carrying its mark.
func TestMarkedTaskExists(t *testing.T) {
	s, _ := storetest.Open(t)
	d := "<p>gordon:renovate=a/b@3</p>"
	if _, err := s.SyncTasks(ctx, []store.TaskRow{withDescriptionPtr(taskRow(2309, store.StatusDone), &d)}, nil); err != nil {
		t.Fatal(err)
	}
	newGordon(t, s, "major-task:a/x@2")
	for _, c := range []struct {
		key, project, mark string
		want               bool
	}{
		{"major-task:a/x@2", "gordon", "none", true},
		{"major-task:a/b@3", "gordon", "gordon:renovate=a/b@3", true},
		{"major-task:a/b@3", "other", "gordon:renovate=a/b@3", false},
		{"major-task:a/c@1", "gordon", "gordon:renovate=a/c@1", false},
		{"major-task:a/b@3", "gordon", "gordon:renovate=a/b@", false},
	} {
		exact := func(d string) bool { return strings.Contains(d, c.mark+"</p>") }
		if got, err := s.MarkedTaskExists(ctx, c.key, c.project, c.mark, exact); got != c.want || err != nil {
			t.Errorf("%+v: %v, %v", c, got, err)
		}
	}
}

// withDescriptionPtr is row filling its description with d.
func withDescriptionPtr(row store.TaskRow, d *string) store.TaskRow {
	row.Description = d
	return row
}

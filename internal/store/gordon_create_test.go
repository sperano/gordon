package store_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestCreateGordonTask: a Gordon-only task is created once per create
// key, in the backlog, its empty agent and effort its project's
// defaults, its mode do when none is given, with its labels and
// relations; its task key is its Gordon id.
func TestCreateGordonTask(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeDo, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{taskRow(2309, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	desc := "<p>D</p>"
	nt := store.NewGordonTask{CreateKey: "task:12/k", Row: store.TaskRow{Project: "gordon", Title: "T", Local: true,
		Cores: "cores:8", Memory: "memory:16", Account: "primary", Description: &desc},
		Labels:    []store.TaskLabel{{Title: "local", CreatedBy: "gordon-bot"}},
		Relations: []store.KeyedRelation{{Kind: store.RelationActionParentTask, Other: 2309}}}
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
		Mode: store.ModeDo, Agent: "claude-fable", Effort: "low", Cores: "cores:8", Memory: "memory:16", Account: "primary",
		Local: true},
		Description: desc, CreatedKey: "task:12/k", Labels: []store.TaskLabel{{Title: "local", CreatedBy: "gordon-bot"}},
		Relations: []store.KeyedRelated{{Kind: store.RelatedParent, Key: 2309, GordonID: gordonID(t, s, 2309),
			Project: "gordon", Title: "T"}}}
	if !reflect.DeepEqual(g, want) {
		t.Fatalf("task %+v\nwant %+v", g, want)
	}
	if row, err := s.TaskByID(ctx, id); err != nil || row.Key != id {
		t.Fatalf("row %+v, %v; want key %d", row, err, id)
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
		Relations: []store.KeyedRelation{{Kind: store.RelationActionBlocked, Other: 99}}})
	if !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("relation to no task: %v", err)
	}
	_, _, err = s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/j", Row: store.TaskRow{Project: "gordon"},
		Relations: []store.KeyedRelation{{Kind: "sibling", Other: 99}}})
	if err == nil || err.Error() != `relation kind "sibling"` {
		t.Fatalf("unknown kind: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE `+notGlobalChat); n != 0 {
		t.Fatalf("%d tasks, want none", n)
	}
}

// TestPushRuleTasks: a rule's tasks open or closed, newest first and at
// most the limit, are the Gordon-only push tasks carrying its mark and
// the imported tasks carrying it (Legacy); another Gordon-only task
// carrying the mark counts for nothing.
func TestPushRuleTasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	mark := "gordon:push-task=docs@"
	withMark := func(sha string) *string { d := "<p><code>" + mark + sha + "</code></p>"; return &d }
	if _, err := s.SeedTasks(ctx, []store.TaskRow{withDescriptionPtr(taskRow(2309, store.StatusDone), withMark("aaa"))}, nil); err != nil {
		t.Fatal(err)
	}
	pasted, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:12/x",
		Row: store.TaskRow{Project: "gordon", Title: "P", Description: withMark("ccc")}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.PushRuleTasks(ctx, "gordon", mark, false, 2); len(got) != 0 || err != nil {
		t.Fatalf("open = %+v, %v; want none (task %d's mark was pasted)", got, err, pasted)
	}
	var open []int64
	for _, sha := range []string{"bbb", "ddd", "eee"} {
		id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "push-task:docs/" + sha,
			Row: store.TaskRow{Project: "gordon", Title: "Push", Description: withMark(sha)}})
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, id)
	}
	got, err := s.PushRuleTasks(ctx, "gordon", mark, false, 2)
	want := []store.RuleTask{{Key: open[2], Description: *withMark("eee")}, {Key: open[1], Description: *withMark("ddd")}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("open = %+v, %v; want %+v", got, err, want)
	}
	// Without a recorded creator, a seeded task carrying the mark is not
	// an imported one: it counts for nothing.
	if got, err := s.PushRuleTasks(ctx, "gordon", mark, true, 2); len(got) != 0 || err != nil {
		t.Fatalf("closed without a creator = %+v, %v; want none", got, err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET created_by = 'eric' WHERE task_key = 2309`)
	got, err = s.PushRuleTasks(ctx, "gordon", mark, true, 2)
	if want := []store.RuleTask{{Key: 2309, Description: *withMark("aaa"), Legacy: true}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("closed = %+v, %v; want the imported one %+v", got, err, want)
	}
	if got, err := s.PushRuleTasks(ctx, "other", mark, true, 2); len(got) != 0 || err != nil {
		t.Fatalf("another project's = %+v, %v; want none", got, err)
	}
}

// TestMarkedTasks: the task of a purpose is its create key's (own), else
// the imported tasks of the project carrying its mark that the match
// accepts, newest first.
func TestMarkedTasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	d := "<p>gordon:renovate=a/b@3</p>"
	rows := []store.TaskRow{withDescriptionPtr(taskRow(2309, store.StatusDone), &d), withDescriptionPtr(taskRow(2310, store.StatusBacklog), &d)}
	if _, err := s.SeedTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	// Without a recorded creator, neither is an imported task.
	if own, legacy, err := s.MarkedTasks(ctx, "major-task:a/b@3", "gordon", "gordon:renovate=a/b@3",
		func(string) bool { return true }); own || len(legacy) != 0 || err != nil {
		t.Fatalf("without a creator: %v, %v, %v; want none", own, legacy, err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET created_by = 'eric' WHERE task_key IN (2309, 2310)`)
	newGordon(t, s, "major-task:a/x@2")
	for _, c := range []struct {
		key, project, mark string
		own                bool
		legacy             []int64
	}{
		{"major-task:a/x@2", "gordon", "none", true, nil},
		{"major-task:a/b@3", "gordon", "gordon:renovate=a/b@3", false, []int64{2310, 2309}},
		{"major-task:a/b@3", "other", "gordon:renovate=a/b@3", false, nil},
		{"major-task:a/c@1", "gordon", "gordon:renovate=a/c@1", false, nil},
		{"major-task:a/b@3", "gordon", "gordon:renovate=a/b@", false, nil},
	} {
		exact := func(d string) bool { return strings.Contains(d, c.mark+"</p>") }
		own, legacy, err := s.MarkedTasks(ctx, c.key, c.project, c.mark, exact)
		if own != c.own || !slices.Equal(legacy, c.legacy) || err != nil {
			t.Errorf("%+v: %v, %v, %v", c, own, legacy, err)
		}
	}
}

// withDescriptionPtr is row filling its description with d.
func withDescriptionPtr(row store.TaskRow, d *string) store.TaskRow {
	row.Description = d
	return row
}

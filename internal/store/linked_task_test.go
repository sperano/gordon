package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLinkedTaskReadsTheRowAndTheProjectDefault: a pull request's linked
// task is its row's Gordon id, agent and fix-suggestions flag with its project's
// default agent; a missing row, a row naming no agent, no task (0) or a
// project without settings read as empty, never as an error. A new row
// takes its project's fix-suggestions setting (off for gordon here), on
// without settings; with no row, the project's setting is the flag.
func TestLinkedTaskReadsTheRowAndTheProjectDefault(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	rows := []store.TaskRow{
		{VikunjaID: 10, Project: "gordon", Title: "a", Status: store.StatusReview, Mode: store.ModeDo, Agent: "gpt-sol"},
		{VikunjaID: 11, Project: "vigie", Title: "b", Status: store.StatusReview, Mode: store.ModeDo},
	}
	if _, err := s.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	ten, eleven := gordonIDOf(t, dbURL, 10), gordonIDOf(t, dbURL, 11)
	cases := []struct {
		name    string
		id      int64
		project string
		want    store.LinkedTask
	}{
		{"task and settings", 10, "gordon", store.LinkedTask{Project: "gordon", Agent: "gpt-sol", DefaultAgent: "claude-fable",
			GordonID: ten}},
		{"no task", 0, "gordon", store.LinkedTask{DefaultAgent: "claude-fable"}},
		{"no row yet", 99, "gordon", store.LinkedTask{DefaultAgent: "claude-fable"}},
		{"row naming no agent, no settings", 11, "vigie", store.LinkedTask{Project: "vigie", FixSuggestions: true, GordonID: eleven}},
		{"another project's row", 10, "vigie", store.LinkedTask{Project: "gordon", Agent: "gpt-sol", GordonID: ten}},
		{"no row, no settings", 99, "vigie", store.LinkedTask{FixSuggestions: true}},
	}
	for _, c := range cases {
		got, err := s.LinkedTask(ctx, c.id, c.project)
		if err != nil || got != c.want {
			t.Errorf("%s: LinkedTask = %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

// TestSetFixSuggestions: the owner's command turns a row's flag off and
// on, once or again; the task sync leaves it as set; a task without a row
// is refused (ErrNoTaskRow), for the write and the read.
func TestSetFixSuggestions(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{VikunjaID: 12, Project: "vigie", Title: "c", Status: store.StatusReview, Mode: store.ModeDo}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	if on, err := s.FixSuggestions(ctx, 12); err != nil || !on {
		t.Fatalf("new row's flag = %v, %v; want on", on, err)
	}
	for _, want := range []bool{false, false, true, false} {
		if err := s.SetFixSuggestions(ctx, 12, want); err != nil {
			t.Fatal(err)
		}
		row.Title += "!"
		if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
			t.Fatal(err)
		}
		if on, err := s.FixSuggestions(ctx, 12); err != nil || on != want {
			t.Fatalf("flag = %v, %v after setting it and a sync; want %v", on, err, want)
		}
		if lt, err := s.LinkedTask(ctx, 12, "vigie"); err != nil || lt.FixSuggestions != want {
			t.Fatalf("linked task %+v, %v; want the flag %v", lt, err, want)
		}
	}
	if err := s.SetFixSuggestions(ctx, 98, true); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("set without a row = %v, want ErrNoTaskRow", err)
	}
	if _, err := s.FixSuggestions(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("read without a row = %v, want ErrNoTaskRow", err)
	}
}

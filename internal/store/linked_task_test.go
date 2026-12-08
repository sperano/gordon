package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLinkedTaskReadsTheRowAndTheProjectDefault: a pull request's linked
// task is its row's agent and fix-suggestions flag with its project's
// default agent; a missing row, a row naming no agent, no task (0) or a
// project without settings read as empty, never as an error. A new row
// takes its project's fix-suggestions setting (off for gordon here), on
// without settings; with no row, the project's setting is the flag.
func TestLinkedTaskReadsTheRowAndTheProjectDefault(t *testing.T) {
	s, _ := storetest.Open(t)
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
	cases := []struct {
		name    string
		id      int64
		project string
		want    store.LinkedTask
	}{
		{"task and settings", 10, "gordon", store.LinkedTask{Agent: "gpt-sol", DefaultAgent: "claude-fable"}},
		{"no task", 0, "gordon", store.LinkedTask{DefaultAgent: "claude-fable"}},
		{"no row yet", 99, "gordon", store.LinkedTask{DefaultAgent: "claude-fable"}},
		{"row naming no agent, no settings", 11, "vigie", store.LinkedTask{FixSuggestions: true}},
		{"no row, no settings", 99, "vigie", store.LinkedTask{FixSuggestions: true}},
	}
	for _, c := range cases {
		got, err := s.LinkedTask(ctx, c.id, c.project)
		if err != nil || got != c.want {
			t.Errorf("%s: LinkedTask = %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

// TestClearFixSuggestions: the suggestions cap turns a row's flag off,
// once or again; the task sync leaves it off; a task without a row is
// refused (ErrNoTaskRow), and its flag reads as not cleared.
func TestClearFixSuggestions(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{VikunjaID: 12, Project: "vigie", Title: "c", Status: store.StatusReview, Mode: store.ModeDo}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	if cleared, err := s.FixSuggestionsCleared(ctx, 12); err != nil || cleared {
		t.Fatalf("new row cleared = %v, %v; want on", cleared, err)
	}
	for range 2 {
		if err := s.ClearFixSuggestions(ctx, 12); err != nil {
			t.Fatal(err)
		}
	}
	row.Title = "c, renamed"
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	if cleared, err := s.FixSuggestionsCleared(ctx, 12); err != nil || !cleared {
		t.Fatalf("cleared = %v, %v after the cap and a sync; want off", cleared, err)
	}
	_, got, err := s.TaskByVikunjaID(ctx, 12)
	if err != nil || got.FixSuggestions {
		t.Fatalf("row %+v, %v; want the flag off", got, err)
	}
	if err := s.ClearFixSuggestions(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("clear without a row = %v, want ErrNoTaskRow", err)
	}
	if _, err := s.FixSuggestionsCleared(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("read without a row = %v, want ErrNoTaskRow", err)
	}
}

package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLinkedTaskReadsTheRowAndTheProjectDefault: a pull request's linked
// task is its row's agent with its project's default agent; a missing
// row, a row naming no agent, no task (0) or a project without settings
// read as empty, never as an error.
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
		{"row naming no agent, no settings", 11, "vigie", store.LinkedTask{}},
	}
	for _, c := range cases {
		got, err := s.LinkedTask(ctx, c.id, c.project)
		if err != nil || got != c.want {
			t.Errorf("%s: LinkedTask = %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

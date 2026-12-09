package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestSetTaskAgent: the owner's set-agent writes a row's agent, once or
// again; a sync reading the same agent from Vikunja, or none, leaves it;
// a task without a row is refused (ErrNoTaskRow), for the write and the
// read.
func TestSetTaskAgent(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{VikunjaID: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog, Mode: store.ModeDo,
		Agent: "claude-opus"}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	for _, sync := range []string{"gpt-sol", ""} {
		if err := s.SetTaskAgent(ctx, 12, "gpt-sol"); err != nil {
			t.Fatal(err)
		}
		if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != "gpt-sol" {
			t.Fatalf("agent = %q, %v after the write; want gpt-sol", agent, err)
		}
		row.Agent, row.Title = sync, row.Title+"!"
		if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
			t.Fatal(err)
		}
		if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != "gpt-sol" {
			t.Fatalf("agent = %q, %v after a sync reading %q; want gpt-sol", agent, err, sync)
		}
	}
	if _, r, err := s.TaskByVikunjaID(ctx, 12); err != nil || r.Agent != "gpt-sol" {
		t.Errorf("row %+v, %v; want agent gpt-sol", r, err)
	}
	if err := s.SetTaskAgent(ctx, 98, "gpt-sol"); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("set without a row = %v, want ErrNoTaskRow", err)
	}
	if _, err := s.TaskAgent(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("read without a row = %v, want ErrNoTaskRow", err)
	}
}

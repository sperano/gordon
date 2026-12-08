package profile

import (
	"encoding/json"
	"maps"
	"testing"
)

// TestParallelProjects lists only the projects that opt in; the defaults
// opt none in.
func TestParallelProjects(t *testing.T) {
	c := Defaults()
	if got := c.ParallelProjects(); len(got) != 0 {
		t.Fatalf("defaults: %v, want none", got)
	}
	c.Projects[0].ParallelSubtasks = true
	want := map[int64]bool{c.Projects[0].VikunjaID: true}
	if got := c.ParallelProjects(); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestParallelSubtasksDecodes: the routing file's parallel_subtasks sets
// it, and a project without it (an older file) stays sequential.
func TestParallelSubtasksDecodes(t *testing.T) {
	var on, off Project
	if err := json.Unmarshal([]byte(`{"name":"a","parallel_subtasks":true}`), &on); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"name":"a"}`), &off); err != nil {
		t.Fatal(err)
	}
	if !on.ParallelSubtasks || off.ParallelSubtasks {
		t.Errorf("parallel_subtasks decoded %v and %v, want true and false", on.ParallelSubtasks, off.ParallelSubtasks)
	}
}

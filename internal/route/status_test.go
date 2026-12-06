package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func TestStatusLabel(t *testing.T) {
	if got := route.StatusLabel(route.StatusWaitingOnYou); got != "gordon:waiting_on_you" {
		t.Fatalf("StatusLabel = %q, want gordon:waiting_on_you", got)
	}
	for title, want := range map[string]bool{"gordon:running": true, "gordon:waiting_on_you": true,
		"gordon:wont_do": true, "gordon:": false, "gordon:urgent": false, "gordon": false,
		"in progress": false, "kelos:gordon:running": false} {
		if got := route.IsStatusLabel(title); got != want {
			t.Errorf("IsStatusLabel(%q) = %v, want %v", title, got, want)
		}
	}
}

func TestProjected(t *testing.T) {
	for _, c := range []struct {
		name   string
		labels []string
		want   bool
	}{
		{"alone", []string{"gordon:running"}, true},
		{"beside other labels", []string{"in progress", "gordon:running", "chain"}, true},
		{"missing", []string{"in progress"}, false},
		{"none", nil, false},
		{"another status", []string{"gordon:backlog"}, false},
		{"beside another status", []string{"gordon:running", "gordon:backlog"}, false},
		{"beside a gordon: label of no status", []string{"gordon:running", "gordon:urgent"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := route.Projected(event.Task{Labels: c.labels}, route.StatusRunning); got != c.want {
				t.Fatalf("Projected = %v, want %v", got, c.want)
			}
		})
	}
}

// TestTaskStatusIgnoresItsProjection: the status label is written, never
// read; a stale one changes no status.
func TestTaskStatusIgnoresItsProjection(t *testing.T) {
	p := profile.Defaults().Policy
	for label, want := range map[string]string{"gordon:done": route.StatusBacklog,
		"gordon:wont_do": route.StatusBacklog, "gordon:running": route.StatusBacklog} {
		if got := route.TaskStatus(p, event.Task{Labels: []string{label}}); got != want {
			t.Errorf("TaskStatus with %s = %q, want %q", label, got, want)
		}
	}
}

func projectStatus(id int64, status string) *route.FamilyDecision {
	return &route.FamilyDecision{Family: run.VikunjaProjection, Project: "sillage", Outcome: route.Act,
		Actions: []action.Action{{Key: "project-status:vikunja/task/5:" + status, Kind: action.ProjectStatus,
			Target: action.VikunjaTask(id), Value: status}}}
}

func expectProjection(t *testing.T, got, want *route.FamilyDecision) {
	t.Helper()
	switch {
	case want == nil && got == nil:
	case want == nil || got == nil:
		t.Fatalf("projection %+v, want %+v", got, want)
	case got.Family != want.Family || got.Project != want.Project || got.Outcome != want.Outcome ||
		len(got.Actions) != 1 || got.Actions[0] != want.Actions[0]:
		t.Fatalf("projection %+v, want %+v", *got, *want)
	}
}

// TestTaskUpdatedProjectsTheStatus: each task.updated decision projects
// the fresh status unless the card shows it alone, without changing the
// families' outcomes.
func TestTaskUpdatedProjectsTheStatus(t *testing.T) {
	r := router()
	for _, c := range []struct {
		name  string
		fresh *event.Task
		want  *route.FamilyDecision
	}{
		{"unshown", fresh(5, 136, []string{"in progress"}, "claude-opus"), projectStatus(5, "running")},
		{"shown", fresh(5, 136, []string{"in progress", "gordon:running"}, "claude-opus"), nil},
		{"stale", fresh(5, 136, []string{"in progress", "gordon:backlog"}, "claude-opus"), projectStatus(5, "running")},
		{"done", &event.Task{ID: 5, ProjectID: 136, Done: true, Labels: []string{"gordon:running"}}, projectStatus(5, "done")},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: c.fresh}, replay.Ledger{})
			expectProjection(t, d.Projection, c.want)
			for _, fd := range d.Families {
				if fd.Family == run.VikunjaProjection {
					t.Fatalf("projection decided as a family: %+v", d.Families)
				}
			}
		})
	}
	running := r.Decide(updated(t, task(5, 136, []string{"in progress"}, "claude-opus")),
		route.State{Task: fresh(5, 136, []string{"in progress"}, "claude-opus")}, replay.Ledger{})
	expect(t, running, route.Ignore, "")
}

// TestUnconfiguredTaskIsNotProjected: a task of no configured project
// gets no status label, nor does a task the state could not read.
func TestUnconfiguredTaskIsNotProjected(t *testing.T) {
	r := router()
	other := r.Decide(updated(t, task(5, 999, nil)), route.State{Task: &event.Task{ID: 5, ProjectID: 999}}, replay.Ledger{})
	unread := r.Decide(updated(t, task(5, 136, nil)), route.State{}, replay.Ledger{})
	for name, d := range map[string]route.Decision{"unconfigured": other, "unread": unread} {
		if d.Projection != nil {
			t.Errorf("%s: projection %+v, want none", name, *d.Projection)
		}
	}
}

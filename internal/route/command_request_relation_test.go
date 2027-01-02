package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// TestNewTaskRequestRelations: a create-task's request relations reach
// its action's detail with their relation kinds and their projects by
// configured id; one naming a project that is not configured refuses
// the create-task.
func TestNewTaskRequestRelations(t *testing.T) {
	r := router()
	gordon, _ := r.Config.ProjectNamed("gordon")
	vigie, _ := r.Config.ProjectNamed("vigie")
	n := event.CommandNewTask{Title: "T", RequestRelations: []event.CommandRequestRelation{
		{Kind: event.RelationBlockedBy, Project: "gordon", Key: "mcp-create_task-7-a"},
		{Kind: event.RelationBlocking, Project: "vigie", Key: "mcp-create_task-7-b"}}}
	spec, reason := r.NewTask(gordon, route.ProjectDefaults{}, n)
	want := []route.NewTaskRequestRelation{{Kind: "blocked", Project: gordon.ID, Key: "mcp-create_task-7-a"},
		{Kind: "blocking", Project: vigie.ID, Key: "mcp-create_task-7-b"}}
	if reason != "" || !reflect.DeepEqual(spec.RequestRelations, want) {
		t.Fatalf("spec %+v (%q), want request relations %+v", spec.RequestRelations, reason, want)
	}
	n.RequestRelations[1].Project = "wiki"
	if _, reason := r.NewTask(gordon, route.ProjectDefaults{}, n); reason != route.ReasonProjectNotConfigured {
		t.Errorf("unconfigured project: reason %q, want %q", reason, route.ReasonProjectNotConfigured)
	}
}

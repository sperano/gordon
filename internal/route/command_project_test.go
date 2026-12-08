package route_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// createCmd is a stored create-task delivery in project.
func createCmd(t *testing.T, project string) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "web-k1", Name: event.CommandCreateTask, Project: project,
		NewTask: &event.CommandSubtask{Title: "Fix <it>", Description: "Do *this* <script>x</script>"}})
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Body: raw}
}

func TestCommandCreateTask(t *testing.T) {
	d := router().DecideAuthenticated(createCmd(t, "sillage"), route.State{}, replay.Ledger{})
	if d.Outcome != route.Act || d.DeliveryKey != "command/project/sillage/web-k1" || len(d.Families) != 1 {
		t.Fatalf("decision %+v, want one act on command/project/sillage/web-k1", d)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if fd.Project != "sillage" || len(fd.Actions) != 1 {
		t.Fatalf("family %+v, want sillage's one action", fd)
	}
	a := fd.Actions[0]
	if a.Key != "create-task:vikunja/project/136:web-k1" || a.Kind != action.CreateTask ||
		a.Target != "vikunja/project/136" || a.Value != "web-k1" {
		t.Errorf("action %+v, want create-task of web-k1 in project 136", a)
	}
	var spec route.SubtaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		t.Fatal(err)
	}
	want := route.SubtaskSpec{Title: "Fix <it>",
		Description: "<p>Do <em>this</em> <!-- raw HTML omitted -->x<!-- raw HTML omitted --></p>"}
	if spec != want {
		t.Errorf("spec %+v, want %+v (the description rendered, raw HTML dropped)", spec, want)
	}
	if d.StatusChange != nil || len(d.Requeue) != 0 {
		t.Errorf("decision %+v, want no status change and no requeue: the task does not exist yet", d)
	}
}

func TestCommandCreateTaskRefusesAnUnconfiguredProject(t *testing.T) {
	d := router().DecideAuthenticated(createCmd(t, "nowhere"), route.State{}, replay.Ledger{})
	if d.Outcome != route.Ignore || d.Reason != route.ReasonProjectNotConfigured || len(d.Families) != 0 {
		t.Errorf("decision %+v, want ignored: no such project", d)
	}
}

func TestCommandCreateTaskOnceByRequest(t *testing.T) {
	led := replay.Ledger{Requests: []string{"command/project/sillage/web-k1"}}
	d := router().DecideAuthenticated(createCmd(t, "sillage"), route.State{}, led)
	if d.Outcome != route.Duplicate || d.Reason != route.ReasonRequestHandled {
		t.Errorf("decision %s/%s, want a handled request's duplicate", d.Outcome, d.Reason)
	}
}

func TestCommandCreateTaskReadsNothing(t *testing.T) {
	ev, err := event.Parse(createCmd(t, "sillage"))
	if err != nil {
		t.Fatal(err)
	}
	if reads := router().Reads(ev); !reflect.DeepEqual(reads, route.Reads{}) {
		t.Errorf("reads %+v, want none", reads)
	}
}

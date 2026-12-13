package upstream

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestVikunjaTaskRelations(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":4,"project_id":3,"index":12,"related_tasks":{
			"blocked":[{"id":9,"project_id":136,"title":"B","done":false}],
			"blocking":[{"id":10,"project_id":3,"done":true}],
			"subtask":[{"id":11,"project_id":3,"index":1,"done":false}],
			"parenttask":[{"id":12,"project_id":3,"done":false}],
			"related":[{"id":13}]}}`)
	})
	it, err := Vikunja{c}.ImportTask(ctx, 4)
	got := it.Task
	want := event.Relations{
		BlockedBy: []event.Related{{ID: 9, ProjectID: 136, Title: "B"}},
		Blocking:  []event.Related{{ID: 10, ProjectID: 3, Done: true}},
		Subtasks:  []event.Related{{ID: 11, ProjectID: 3, Index: 1}},
		Parents:   []event.Related{{ID: 12, ProjectID: 3}},
		Related:   []event.Related{{ID: 13}},
	}
	if err != nil || got.Index != 12 || !reflect.DeepEqual(got.Relations, want) {
		t.Fatalf("Task = %+v, %v; want relations %+v", got, err, want)
	}
	if open := got.OpenBlockers(); len(open) != 1 || open[0].ID != 9 {
		t.Fatalf("open blockers %+v", open)
	}
}

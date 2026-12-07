package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

func TestSiblingsAreTheParentsOtherSubtasks(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusRunning, 0),
		view(3, store.StatusBacklog, 0), view(4, store.StatusDone, 0), view(5, store.StatusQueued, 0),
		view(6, store.StatusBacklog, 0), view(7, store.StatusBacklog, 0)},
		Relations: []store.TaskRelation{
			// 1 has parents 2 and 6; 3 and 4 are 2's other subtasks, 4 is 6's too.
			{Task: 1, Kind: store.RelationParent, Other: 2}, {Task: 4, Kind: store.RelationParent, Other: 2},
			{Task: 3, Kind: store.RelationParent, Other: 2}, {Task: 1, Kind: store.RelationParent, Other: 6},
			{Task: 4, Kind: store.RelationParent, Other: 6},
			// Not siblings: 1's own subtask, a task blocked by 2, a task related to 1.
			{Task: 5, Kind: store.RelationParent, Other: 1}, {Task: 7, Kind: store.RelationBlockedBy, Other: 2},
			{Task: 7, Kind: store.RelationRelated, Other: 1}}}
	wantData(t, run(t, s, `{ task(id: 1) { siblings { id status } } }`),
		`{"task":{"siblings":[{"id":"3","status":"BACKLOG"},{"id":"4","status":"DONE"}]}}`)
}

func TestSiblingsOfATaskWithoutParentIsEmpty(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusRunning, 0)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1}}}
	wantData(t, run(t, s, `{ task(id: 1) { siblings { id } } }`), `{"task":{"siblings":[]}}`)
}

func TestSiblingsFailWithTheParentsRead(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), {ID: 2, Row: store.TaskRow{
		VikunjaID: 1002, Status: "archived", Mode: store.ModeDo}}, view(3, store.StatusRunning, 0)},
		Relations: []store.TaskRelation{{Task: 1, Kind: store.RelationParent, Other: 3},
			{Task: 2, Kind: store.RelationParent, Other: 3}}}
	wantError(t, run(t, s, `{ task(id: 1) { siblings { id } } }`), `task 2: unknown status "archived"`,
		`{"task":null}`)
}

func streamsStore() *graphtest.Store {
	run := json.RawMessage(`{"taskName":"vik-1001-impl","phase":"running"}`)
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Streams: map[int64][]store.RunStreamView{1001: {
			{TaskUID: "aa", RunName: "vik-1001-impl", VikunjaID: 1001, Ended: store.StreamRunFinished, Events: 3,
				Dropped: 2, SourceDropped: 1, CreatedAt: created, UpdatedAt: updated},
			{TaskUID: "bb", RunName: "vik-1001-impl", VikunjaID: 1001, Run: run, Events: 1, CreatedAt: updated,
				UpdatedAt: updated, Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{"id":"a1"}`)},
					{ID: "a2", Body: json.RawMessage(`{"id":"a2"}`)}}}}},
		Events: map[string][]store.StoredRunEvent{"bb": {
			{Pos: 4, RunEvent: store.RunEvent{ID: "e1", Body: json.RawMessage(`{"id":"e1","kind":"message"}`)}},
			{Pos: 9, RunEvent: store.RunEvent{ID: "e2", Body: json.RawMessage(`{"id":"e2"}`)}},
			{Pos: 11, RunEvent: store.RunEvent{ID: "e3", Body: json.RawMessage(`{"id":"e3"}`)}}}}}
}

func TestTaskRunStreamsAnswerEveryField(t *testing.T) {
	a := run(t, streamsStore(), `{ task(id: 1) { runStreams { taskUid runName run attempts events dropped
		sourceDropped ended createdAt updatedAt } } }`)
	wantData(t, a, `{"task":{"runStreams":[
		{"taskUid":"aa","runName":"vik-1001-impl","run":null,"attempts":[],"events":3,"dropped":2,
		"sourceDropped":1,"ended":"run_finished","createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-02T11:30:00Z"},
		{"taskUid":"bb","runName":"vik-1001-impl","run":"{\"taskName\":\"vik-1001-impl\",\"phase\":\"running\"}",
		"attempts":["{\"id\":\"a1\"}","{\"id\":\"a2\"}"],"events":1,"dropped":0,"sourceDropped":0,"ended":"",
		"createdAt":"2026-12-02T11:30:00Z","updatedAt":"2026-12-02T11:30:00Z"}]}}`)
}

func TestTaskRunStreamsAreTheMostRecent(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Streams: map[int64][]store.RunStreamView{}}
	for i := range graph.MaxTaskRunStreams + 1 {
		s.Streams[1001] = append(s.Streams[1001], store.RunStreamView{TaskUID: fmt.Sprintf("%x", i+1)})
	}
	var got struct {
		Task struct{ RunStreams []struct{ TaskUID string } }
	}
	a := run(t, s, `{ task(id: 1) { runStreams { taskUid } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	streams := got.Task.RunStreams
	if len(streams) != 100 || streams[0].TaskUID != "2" || streams[99].TaskUID != "65" {
		t.Fatalf("%d streams from %+v; want the 100 last, 2 to 65", len(streams), streams[0])
	}
}

func TestRunEventsPageAndNext(t *testing.T) {
	s := streamsStore()
	wantData(t, run(t, s, `{ runEvents(taskUid: "bb", limit: 2) { events { pos event } next } }`),
		`{"runEvents":{"events":[{"pos":"4","event":"{\"id\":\"e1\",\"kind\":\"message\"}"},
		{"pos":"9","event":"{\"id\":\"e2\"}"}],"next":"9"}}`)
	wantData(t, run(t, s, `{ runEvents(taskUid: "bb", after: "9", limit: 2) { events { pos } next } }`),
		`{"runEvents":{"events":[{"pos":"11"}],"next":null}}`)
	wantData(t, run(t, s, `{ runEvents(taskUid: "bb") { events { pos } next } }`),
		`{"runEvents":{"events":[{"pos":"4"},{"pos":"9"},{"pos":"11"}],"next":null}}`)
	wantData(t, run(t, s, `{ runEvents(taskUid: "zz") { events { pos } next } }`),
		`{"runEvents":{"events":[],"next":null}}`)
}

func TestRunEventsDefaultLimit(t *testing.T) {
	s := &graphtest.Store{Events: map[string][]store.StoredRunEvent{}}
	for i := range graph.DefaultRunEventLimit + 1 {
		s.Events["aa"] = append(s.Events["aa"], store.StoredRunEvent{Pos: int64(i + 1),
			RunEvent: store.RunEvent{Body: json.RawMessage(`{}`)}})
	}
	var got struct {
		RunEvents struct {
			Events []struct{ Pos string }
			Next   *string
		}
	}
	for _, q := range []string{`{ runEvents(taskUid: "aa") { events { pos } next } }`,
		`{ runEvents(taskUid: "aa", limit: null) { events { pos } next } }`} {
		a := run(t, s, q)
		if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
			t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
		}
		page := got.RunEvents
		if len(page.Events) != 500 || page.Events[499].Pos != "500" || page.Next == nil || *page.Next != "500" {
			t.Fatalf("%s: page of %d events, next %v; want 500 ending with 500, next 500", q, len(page.Events), page.Next)
		}
	}
}

func TestRunEventsLimitOutOfRangeIsRefused(t *testing.T) {
	s := streamsStore()
	for _, limit := range []int{0, graph.MaxRunEventLimit + 1} {
		a := run(t, s, fmt.Sprintf(`{ runEvents(taskUid: "bb", limit: %d) { next } }`, limit))
		wantError(t, a, graph.ErrBadLimit.Error(), `null`)
	}
	if s.Reads["RunEvents"] != 0 {
		t.Errorf("RunEvents read %d times, want 0", s.Reads["RunEvents"])
	}
	wantData(t, run(t, s, `{ runEvents(taskUid: "bb", limit: 1000) { next } }`), `{"runEvents":{"next":null}}`)
}

func TestRunReadsFailWithTheStore(t *testing.T) {
	cases := []struct{ method, query, data string }{
		{"TaskRunStreams", `{ task(id: 1) { runStreams { taskUid } } }`, `{"task":null}`},
		{"RunEvents", `{ runEvents(taskUid: "bb") { next } }`, `null`},
		{"RelatedViews", `{ task(id: 1) { siblings { id } } }`, `{"task":null}`},
	}
	for _, c := range cases {
		s := streamsStore()
		s.Fail = map[string]error{c.method: errors.New("connection refused")}
		t.Run(c.method, func(t *testing.T) {
			wantError(t, run(t, s, c.query), "connection refused", c.data)
		})
	}
}

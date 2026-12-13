package graph_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// awaiting is view, an agent's subtask awaiting the owner's go.
func awaiting(id int64, status store.TaskStatus, minutes int) store.TaskView {
	v := view(id, status, minutes)
	v.AwaitingApproval = true
	return v
}

func TestBoardHasALaneOfTasksNeedingApproval(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 0), awaiting(2, store.StatusBacklog, 3),
		awaiting(3, store.StatusQueued, 5), view(4, store.StatusBacklog, 1), awaiting(5, store.StatusBacklog, 1)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1}}}
	wantData(t, run(t, s, `{ board(project: "gordon") {
		columns { status total tasks { id awaitingApproval } }
		needsApproval { total tasks { id status awaitingApproval } }
		parents { task parent { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","total":1,"tasks":[{"id":"4","awaitingApproval":false}]},
		{"status":"QUEUED","total":0,"tasks":[]},{"status":"RUNNING","total":0,"tasks":[]},
		{"status":"WAITING_ON_YOU","total":1,"tasks":[{"id":"1","awaitingApproval":false}]},
		{"status":"REVIEW","total":0,"tasks":[]},{"status":"READY_TO_MERGE","total":0,"tasks":[]},
		{"status":"DONE","total":0,"tasks":[]},{"status":"WONT_DO","total":0,"tasks":[]}],
		"needsApproval":{"total":3,"tasks":[{"id":"3","status":"QUEUED","awaitingApproval":true},
		{"id":"2","status":"BACKLOG","awaitingApproval":true},{"id":"5","status":"BACKLOG","awaitingApproval":true}]},
		"parents":[{"task":"2","parent":{"id":"1"}}]}}`)
}

func TestBoardWithoutTasksNeedingApprovalHasAnEmptyLane(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ board { needsApproval { total tasks { id } } } }`),
		`{"board":{"needsApproval":{"total":0,"tasks":[]}}}`)
}

func TestBoardLaneNeedingApprovalHoldsTheMostRecent(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.BoardColumnLimit {
		s.Views = append(s.Views, awaiting(int64(i+1), store.StatusBacklog, 2*i))
	}
	s.Views = append(s.Views, awaiting(graph.BoardColumnLimit+1, store.StatusQueued, 1))
	var got struct {
		Board struct {
			NeedsApproval struct {
				Total int
				Tasks []struct{ ID string }
			}
		}
	}
	a := run(t, s, `{ board { needsApproval { total tasks { id } } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	lane := got.Board.NeedsApproval
	last := len(lane.Tasks) - 1
	if lane.Total != graph.BoardColumnLimit+1 || len(lane.Tasks) != graph.BoardColumnLimit ||
		lane.Tasks[0].ID != "200" || lane.Tasks[last-1].ID != "2" || lane.Tasks[last].ID != "201" {
		t.Fatalf("lane total %d, %d tasks %v; want total 201, 200 tasks from 200 down to 2, then 201 (queued, minute 1)",
			lane.Total, len(lane.Tasks), lane.Tasks)
	}
}

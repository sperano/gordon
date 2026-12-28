package graph_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// subtaskStore holds task 1 whose agent created a done
// do subtask (task 2, approved), a do subtask waiting for the owner's go
// (task 3, behind the first) and a do proposal not created yet, and
// waits for the first two.
func subtaskStore() *graphtest.Store {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusDone, 0),
		view(3, store.StatusBacklog, 0)}}
	for id := int64(2); id <= 3; id++ {
		s.Relations = append(s.Relations, store.TaskRelation{Task: id, Kind: store.RelationParent, Other: 1})
	}
	s.Subtasks = map[int64]route.AgentSubtasks{1: {
		Items: []route.AgentSubtask{
			{ID: 7, Title: "Ask", Mode: "do", State: route.ProposalApproved, Subtask: 2, TaskID: 2,
				Status: route.StatusDone, Ran: true},
			{ID: 8, Title: "Do", Mode: "do", State: route.ProposalProposed, Subtask: 3, TaskID: 3,
				Status: route.StatusBacklog, BlockedBy: []int64{7}},
			{ID: 9, Title: "Later", Mode: "do", State: route.ProposalProposed},
		},
		Wake: &route.PendingWake{ID: 4, Members: []int64{7, 8}},
	}}
	return s
}

// TestAgentSubtasksOnTheParent: the parent's page reads its agent's
// subtasks, their state and outcome, and the pending wake.
func TestAgentSubtasksOnTheParent(t *testing.T) {
	wantData(t, run(t, subtaskStore(), `{ task(id: 1) { agentSubtasks {
		proposals { id title mode state task blockedBy outcome } wake { id members } } proposalState } }`),
		`{"task":{"agentSubtasks":{"proposals":[
		{"id":"7","title":"Ask","mode":"DO","state":"APPROVED","task":"2","blockedBy":[],"outcome":"done"},
		{"id":"8","title":"Do","mode":"DO","state":"PROPOSED","task":"3","blockedBy":["7"],"outcome":null},
		{"id":"9","title":"Later","mode":"DO","state":"PROPOSED","task":null,"blockedBy":[],"outcome":null}],
		"wake":{"id":"4","members":["7","8"]}},"proposalState":null}}`)
}

// TestFailedSubtaskOnTheParent: a subtask that could not be created
// shows FAILED, its outcome not_created and why.
func TestFailedSubtaskOnTheParent(t *testing.T) {
	s := subtaskStore()
	have := s.Subtasks[1]
	have.Items = []route.AgentSubtask{{ID: 9, Title: "Later", Mode: "do", State: route.ProposalFailed,
		Failure: "database unavailable"}}
	s.Subtasks[1] = have
	wantData(t, run(t, s, `{ task(id: 1) { agentSubtasks { proposals { id state task outcome failure } } } }`),
		`{"task":{"agentSubtasks":{"proposals":[
		{"id":"9","state":"FAILED","task":null,"outcome":"not_created","failure":"database unavailable"}]}}}`)
}

// TestSubtaskResourcesOnTheParent: a proposal's cores and memory read as
// the store has them, null for none.
func TestSubtaskResourcesOnTheParent(t *testing.T) {
	s := subtaskStore()
	have := s.Subtasks[1]
	have.Items = []route.AgentSubtask{{ID: 8, Title: "Do", Mode: "do", State: route.ProposalProposed, Subtask: 3,
		TaskID: 3, Cores: "cores-8", Memory: "16Gi"}, {ID: 9, Title: "Later", Mode: "do", State: route.ProposalProposed}}
	s.Subtasks[1] = have
	wantData(t, run(t, s, `{ task(id: 1) { agentSubtasks { proposals { id cores memory } } } }`),
		`{"task":{"agentSubtasks":{"proposals":[
		{"id":"8","cores":"cores-8","memory":"16Gi"},{"id":"9","cores":null,"memory":null}]}}}`)
}

// TestSubtaskAgentOnTheParent: a proposal's agent reads as the store has
// it, null for none.
func TestSubtaskAgentOnTheParent(t *testing.T) {
	s := subtaskStore()
	have := s.Subtasks[1]
	have.Items = []route.AgentSubtask{{ID: 8, Title: "Do", Mode: "do", State: route.ProposalProposed, Subtask: 3,
		TaskID: 3, Agent: "claude-opus"}, {ID: 9, Title: "Later", Mode: "do", State: route.ProposalProposed}}
	s.Subtasks[1] = have
	wantData(t, run(t, s, `{ task(id: 1) { agentSubtasks { proposals { id agent } } } }`),
		`{"task":{"agentSubtasks":{"proposals":[{"id":"8","agent":"claude-opus"},{"id":"9","agent":null}]}}}`)
}

// TestProposedChildCard: a child shows its proposal's state, on its own
// page and as its node on the parent's graph.
func TestProposedChildCard(t *testing.T) {
	s := subtaskStore()
	wantData(t, run(t, s, `{ task(id: 3) { proposalState } }`), `{"task":{"proposalState":"PROPOSED"}}`)
	wantData(t, run(t, s, `{ taskGraph(id: 1) { schedule { nodes { task state } } } }`),
		`{"taskGraph":{"schedule":{"nodes":[{"task":"2","state":"FINISHED"},{"task":"3","state":"PROPOSED"}]}}}`)
}

// TestDecideSubtasksStoresTheOwnersCommand: approveSubtasks and
// rejectSubtasks store the owner's web command on the proposals it names,
// a go with start (false by default) one that also starts the chain.
func TestDecideSubtasksStoresTheOwnersCommand(t *testing.T) {
	s := subtaskStore()
	wantData(t, run(t, s, `mutation { a: approveSubtasks(id: 1, key: "go", proposals: [7]) { command duplicate }
		r: rejectSubtasks(id: 1, key: "no", proposals: [8, "9"]) { command }
		g: approveSubtasks(id: 1, key: "go-start", proposals: [7], start: true) { command }
		f: approveSubtasks(id: 1, key: "go-not", proposals: [7], start: false) { command } }`),
		`{"a":{"command":"approve-subtasks","duplicate":false},"r":{"command":"reject-subtasks"},
		"g":{"command":"approve-subtasks"},"f":{"command":"approve-subtasks"}}`)
	want := []event.Command{{Key: "web-go", Task: 1, Name: event.CommandApproveSubtasks, Proposals: []int64{7}},
		{Key: "web-no", Task: 1, Name: event.CommandRejectSubtasks, Proposals: []int64{8, 9}},
		{Key: "web-go-start", Task: 1, Name: event.CommandApproveSubtasks, Proposals: []int64{7}, Start: true},
		{Key: "web-go-not", Task: 1, Name: event.CommandApproveSubtasks, Proposals: []int64{7}}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

// TestDecideSubtasksRefusesBadProposals: a proposal id the command
// refuses, an empty list or none at all (the web app names the
// proposals the owner saw: only the one-word comment decides them all)
// stores nothing.
func TestDecideSubtasksRefusesBadProposals(t *testing.T) {
	for _, c := range []struct{ query, want string }{
		{`mutation { approveSubtasks(id: 1, key: "go", proposals: [0]) { command } }`, "an id must be a positive integer"},
		{`mutation { approveSubtasks(id: 1, key: "go", proposals: []) { command } }`,
			"bad command: approve-subtasks names the proposals it decides"},
		{`mutation { rejectSubtasks(id: 1, key: "no", proposals: []) { command } }`,
			"bad command: reject-subtasks names the proposals it decides"},
		{`mutation { approveSubtasks(id: 1, key: "go") { command } }`,
			`Field "approveSubtasks" argument "proposals" of type "[ID!]!" is required, but it was not provided.`},
	} {
		s := subtaskStore()
		a := run(t, s, c.query)
		if got := a.messages(); len(got) != 1 || got[0] != c.want || len(s.Commands) != 0 {
			t.Errorf("%s: errors %q, commands %+v; want [%q], nothing stored", c.query, got, s.Commands, c.want)
		}
	}
}

// TestOwnProposalNamesItsParent: a subtask waiting for the owner's go
// names its proposal and the parent approveSubtasks takes; a task that
// is no agent's subtask has none.
func TestOwnProposalNamesItsParent(t *testing.T) {
	s := subtaskStore()
	wantData(t, run(t, s, `{ task(id: 3) { ownProposal { id state parent { id title } } } }`),
		`{"task":{"ownProposal":{"id":"8","state":"PROPOSED","parent":{"id":"1","title":"Task A"}}}}`)
	wantData(t, run(t, s, `{ task(id: 1) { ownProposal { id } } }`), `{"task":{"ownProposal":null}}`)
}

// TestOwnProposalOfAParentGordonLacks: a proposal whose parent Gordon
// holds no row for names no parent.
func TestOwnProposalOfAParentGordonLacks(t *testing.T) {
	s := subtaskStore()
	s.Views = s.Views[1:]
	wantData(t, run(t, s, `{ task(id: 3) { ownProposal { id state parent { id } } } }`),
		`{"task":{"ownProposal":{"id":"8","state":"PROPOSED","parent":null}}}`)
}

// TestOwnProposalReadErrors: a failed read, or a state the schema
// lacks, is an error on the field, not a proposal.
func TestOwnProposalReadErrors(t *testing.T) {
	for _, method := range []string{"ProposalOf"} {
		s := subtaskStore()
		s.Fail = map[string]error{method: errors.New("connection refused")}
		wantError(t, run(t, s, `{ task(id: 3) { ownProposal { id } } }`), "connection refused",
			`{"task":{"ownProposal":null}}`)
	}
	s := subtaskStore()
	have := s.Subtasks[1]
	have.Items[1].State = "pending"
	wantError(t, run(t, s, `{ task(id: 3) { ownProposal { id } } }`), `unknown proposal state "pending"`,
		`{"task":{"ownProposal":null}}`)
}

// TestStandaloneTasksOnTheParent: the standalone tasks an ask filed
// from the task follow its subtasks, marked standalone, each settled
// apart from them; the filed task's own proposal says it is standalone.
func TestStandaloneTasksOnTheParent(t *testing.T) {
	s := subtaskStore()
	s.Views = append(s.Views, view(5, store.StatusDone, 0))
	have := s.Subtasks[1]
	have.Tasks = []route.AgentSubtask{
		{ID: 10, Title: "Filed", Mode: "do", State: route.ProposalProposed, Subtask: 5, TaskID: 5,
			Status: route.StatusDone},
		{ID: 11, Title: "Refused", Mode: "do", State: route.ProposalRejected},
	}
	s.Subtasks[1] = have
	wantData(t, run(t, s, `{ task(id: 1) { agentSubtasks { proposals { id standalone state task outcome } } } }`),
		`{"task":{"agentSubtasks":{"proposals":[
		{"id":"7","standalone":false,"state":"APPROVED","task":"2","outcome":"done"},
		{"id":"8","standalone":false,"state":"PROPOSED","task":"3","outcome":null},
		{"id":"9","standalone":false,"state":"PROPOSED","task":null,"outcome":null},
		{"id":"10","standalone":true,"state":"PROPOSED","task":"5","outcome":"done"},
		{"id":"11","standalone":true,"state":"REJECTED","task":null,"outcome":"rejected"}]}}}`)
	wantData(t, run(t, s, `{ task(id: 5) { ownProposal { id standalone parent { id } } } }`),
		`{"task":{"ownProposal":{"id":"10","standalone":true,"parent":{"id":"1"}}}}`)
	wantData(t, run(t, s, `{ task(id: 3) { ownProposal { standalone } } }`),
		`{"task":{"ownProposal":{"standalone":false}}}`)
}

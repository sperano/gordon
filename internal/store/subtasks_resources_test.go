package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestProposalResources: a proposal keeps the cores and memory the agent
// asked for ("" stored as none) and reads them until its task row
// exists; from then on it reads the row's, which set-resources changes.
func TestProposalResources(t *testing.T) {
	s, dbURL := storetest.Open(t)
	dec := proposals("k1", subtaskParent, false, proposed, proposed)
	dec.Subtasks.Proposals[0].Cores, dec.Subtasks.Proposals[0].Memory = "cores-8", "16Gi"
	complete(t, s, "k1", dec)
	var stored []*string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(memory ORDER BY position) FROM agent_subtasks`, nil, &stored)
	if len(stored) != 2 || stored[0] == nil || *stored[0] != "16Gi" || stored[1] != nil {
		t.Fatalf("stored memory %v, want 16Gi then NULL", stored)
	}
	read := func() []route.AgentSubtask {
		t.Helper()
		have, err := s.AgentSubtasksOf(ctx, subtaskParent)
		if err != nil || len(have.Items) != 2 {
			t.Fatalf("subtasks %+v, %v", have, err)
		}
		return have.Items
	}
	if got := read(); got[0].Cores != "cores-8" || got[0].Memory != "16Gi" || got[1].Cores != "" || got[1].Memory != "" {
		t.Fatalf("before the rows %+v, want the agent's choices", got)
	}
	sub := link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	if got := read(); got[0].Cores != "" || got[0].Memory != "" {
		t.Fatalf("linked to a row without choices %+v, want the row's (none)", got[0])
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET cores = 'cores-2', memory = '8Gi' WHERE id = $1`, sub)
	if got := read(); got[0].Cores != "cores-2" || got[0].Memory != "8Gi" {
		t.Fatalf("after set-resources %+v, want the row's cores-2 8Gi", got[0])
	}
}

// TestProposalAgent: a proposal reads no agent until its task row
// exists, then the row's, which set-agent changes.
func TestProposalAgent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed, proposed))
	read := func() []route.AgentSubtask {
		t.Helper()
		have, err := s.AgentSubtasksOf(ctx, subtaskParent)
		if err != nil || len(have.Items) != 2 {
			t.Fatalf("subtasks %+v, %v", have, err)
		}
		return have.Items
	}
	if got := read(); got[0].Agent != "" || got[1].Agent != "" {
		t.Fatalf("before the rows %+v, want no agent", got)
	}
	sub := link(t, s, dbURL, "k1", 0, route.StatusBacklog)
	storetest.Exec(t, dbURL, `UPDATE tasks SET agent = NULL WHERE id = $1`, sub)
	if got := read(); got[0].Agent != "" {
		t.Fatalf("linked to a row without an agent %+v, want none", got[0])
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET agent = 'claude-opus' WHERE id = $1`, sub)
	if got := read(); got[0].Agent != "claude-opus" || got[1].Agent != "" {
		t.Fatalf("after set-agent %+v, want the row's claude-opus", got)
	}
}

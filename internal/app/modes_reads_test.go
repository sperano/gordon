package app

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// TestWorkerReadsWiresEveryReader pins that the worker's MCP server reads
// every tool's state from its store: a reader left nil answers
// unavailable (get_request_status did, before Requests was wired).
func TestWorkerReadsWiresEveryReader(t *testing.T) {
	s := &store.Store{}
	var cfg config.Worker
	cfg.Routing.Projects = []profile.Project{{Name: "gordon"}}
	r := workerReads(cfg, s, true)
	readers := map[string]any{"Store": r.Store, "Steps": r.Steps, "Commands": r.Commands,
		"Descriptions": r.Descriptions, "Subtasks": r.Subtasks, "RateLimits": r.RateLimits, "Requests": r.Requests}
	for name, got := range readers {
		if got != any(s) {
			t.Errorf("%s = %#v, want the worker's store", name, got)
		}
	}
	if !r.StepRules.ArgoCD {
		t.Error("StepRules.ArgoCD = false, want true with ArgoCD syncs")
	}
	if workerReads(cfg, s, false).StepRules.ArgoCD {
		t.Error("StepRules.ArgoCD = true, want false without ArgoCD syncs")
	}
	if !r.Projects("gordon") || r.Projects("wiki") {
		t.Errorf("Projects(gordon), Projects(wiki) = %v, %v, want true, false", r.Projects("gordon"), r.Projects("wiki"))
	}
	if n := reflect.TypeOf(mcp.Reads{}).NumField(); n != len(readers)+2 {
		t.Errorf("mcp.Reads has %d fields, the test checks %d: check the new one here", n, len(readers)+2)
	}
}

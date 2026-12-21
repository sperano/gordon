package app

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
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
	cfg.Routing.PostMergeSteps = profile.PostMergeSteps{
		Runner:  profile.StepRunner{Type: "just-runner", Image: "example/steps:1", CredentialType: "none"},
		Recipes: []profile.Recipe{{Name: "dns", Profile: "steps", Projects: []string{"gordon"}}},
	}
	r := workerReads(cfg, s, true)
	readers := map[string]any{"Store": r.Store, "Steps": r.Steps, "Commands": r.Commands,
		"Descriptions": r.Descriptions, "Subtasks": r.Subtasks, "RateLimits": r.RateLimits, "Requests": r.Requests,
		"Usage": r.Usage}
	for name, got := range readers {
		if got != any(s) {
			t.Errorf("%s = %#v, want the worker's store", name, got)
		}
	}
	if !reflect.DeepEqual(r.StepRules.Allowlist, cfg.Routing.PostMergeSteps) {
		t.Errorf("StepRules.Allowlist = %#v, want the routing's post_merge_steps %#v", r.StepRules.Allowlist, cfg.Routing.PostMergeSteps)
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
	if r.ImageBuilds != nil {
		t.Errorf("ImageBuilds = %#v without a catalogue, want nil (image builds off)", r.ImageBuilds)
	}
	if n := reflect.TypeOf(mcp.Reads{}).NumField(); n != len(readers)+3 {
		t.Errorf("mcp.Reads has %d fields, the test checks %d: check the new one here", n, len(readers)+3)
	}
}

// TestWorkerReadsWiresAskImageBuilds: with a catalogue, an ask's image
// builds read it, the worker's store and each configured project's
// repository; a project without one, or not configured, has none.
func TestWorkerReadsWiresAskImageBuilds(t *testing.T) {
	s := &store.Store{}
	cat, err := buildcatalog.Load([]byte(testBuildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.Worker
	cfg.ImageBuilds.Catalog = cat
	cfg.Routing.Projects = []profile.Project{{Name: "gordon", Repository: "sperano/gordon"}, {Name: "notes"}}
	ib := workerReads(cfg, s, false).ImageBuilds
	if ib == nil || ib.Catalog != buildrequest.Catalog(cat) || ib.Store != mcp.ImageBuildStore(s) {
		t.Fatalf("ImageBuilds = %#v, want the catalogue and the worker's store", ib)
	}
	for _, c := range []struct {
		project, repo string
		ok            bool
	}{{"gordon", "sperano/gordon", true}, {"notes", "", false}, {"wiki", "", false}} {
		if repo, ok := ib.Repository(c.project); repo != c.repo || ok != c.ok {
			t.Errorf("Repository(%s) = %q, %v; want %q, %v", c.project, repo, ok, c.repo, c.ok)
		}
	}
}

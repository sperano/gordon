package app

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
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
	cfg.Routing.Projects = []profile.Project{{Name: "gordon"}, {Name: "hollingsworth"}}
	cfg.Routing.PostMergeSteps = profile.PostMergeSteps{
		Runner:  profile.StepRunner{Type: "just-runner", Image: "example/steps:1", CredentialType: "none"},
		Recipes: []profile.Recipe{{Name: "dns", Profile: "steps", Projects: []string{"gordon"}}},
	}
	r := workerReads(cfg, s, true)
	readers := map[string]any{"Store": r.Store, "Steps": r.Steps, "Commands": r.Commands,
		"Descriptions": r.Descriptions, "Plans": r.Plans, "Subtasks": r.Subtasks, "RateLimits": r.RateLimits, "Requests": r.Requests,
		"Usage": r.Usage, "Images": r.Images, "Asks": r.Asks}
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
	if !reflect.DeepEqual(r.ProjectNames, []string{"gordon", "hollingsworth"}) {
		t.Errorf("ProjectNames = %#v, want the configured projects' names in order", r.ProjectNames)
	}
	if r.ImageBuilds != nil {
		t.Errorf("ImageBuilds = %#v without a catalogue, want nil (image builds off)", r.ImageBuilds)
	}
	if r.Roster == nil || r.Roster.Settings != mcp.RosterSettings(s) || r.Roster.Purposes != nil ||
		r.Roster.Cores != nil || r.Roster.Memory != nil || !reflect.DeepEqual(r.Roster.Routing, cfg.Routing) {
		t.Errorf("Roster = %#v, want the routing, the worker's store and no dispatch configuration without Kelos", r.Roster)
	}
	if n := reflect.TypeOf(mcp.Reads{}).NumField(); n != len(readers)+5 {
		t.Errorf("mcp.Reads has %d fields, the test checks %d: check the new one here", n, len(readers)+5)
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

// TestWorkerReadsWiresTheRosterDispatch: with Kelos, list_agents reads
// the worker's dispatch configuration: each variant's purpose (none for
// one without), the cores and memory choices and their defaults.
func TestWorkerReadsWiresTheRosterDispatch(t *testing.T) {
	var cfg config.Worker
	cfg.Kelos = &config.Kelos{Dispatch: dispatch.Config{
		Variants:      map[string]dispatch.VariantSpec{"claude-opus": {Purpose: "Hard work"}, "codex": {}},
		CoreChoices:   map[string]int{"2": 2},
		MemoryChoices: map[string]string{"8": "8Gi"},
		DefaultCores:  "2", DefaultMemory: "8",
	}}
	r := workerReads(cfg, &store.Store{}, false).Roster
	want := &mcp.Roster{Purposes: map[string]string{"claude-opus": "Hard work"}, Cores: map[string]int{"2": 2},
		Memory: map[string]string{"8": "8Gi"}, DefaultCores: "2", DefaultMemory: "8", Settings: r.Settings}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("Roster = %#v, want %#v", r, want)
	}
}

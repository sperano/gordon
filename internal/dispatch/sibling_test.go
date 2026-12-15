package dispatch_test

import (
	"context"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// siblingHead is the head of the sample PR's earlier sibling, PR 5.
const siblingHead = "fedcba9876543210fedcba9876543210fedcba98"

// siblingPrompt quotes every field a speculative resolution's template
// may name.
const siblingPrompt = "Resolve #{{.number}} ({{.url}}) at {{.head_sha}} against #{{.sibling}} ({{.sibling_url}}) " +
	"at {{.sibling_head}} on {{.side_branch}}, base {{.base_ref}}, episode {{.id}}."

// siblingConfig is the fixture with a speculative resolution's template:
// the conflict template with siblingPrompt.
func siblingConfig(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	f := cfg.Families[run.PRConflict]
	f.Prompt = siblingPrompt
	cfg.Families[dispatch.SiblingConflictFamily] = f
	return cfg
}

// resolution is the executor's delivery of the sample PR's speculative
// resolution against PR 5, with its fresh state.
func resolution() sample {
	pr := freshPR()
	d := github("pull_request", map[string]any{"action": event.ActionSiblingResolve, "sender": map[string]string{"login": pr.Author},
		"gordon": map[string]any{"workspace": "", "sibling": 5, "sibling_head": siblingHead},
		"pull_request": map[string]any{"number": prNumber, "state": "open", "user": map[string]string{"login": pr.Author},
			"head": map[string]any{"ref": pr.HeadRef, "sha": headSHA}, "base": map[string]any{"ref": "main"}}})
	d.Headers[event.SyntheticHeader] = "reconcile"
	return sample{d, route.State{PullRequest: &pr, PRTask: linkedTask()}, run.TaskKey{}}
}

// prepareResolution routes the resolution sample with speculative
// resolutions on and builds its Task with b.
func prepareResolution(t *testing.T, b dispatch.Builder) route.Decision {
	t.Helper()
	s := resolution()
	dec := route.Router{Config: b.Routing, SiblingResolve: true}.DecideAuthenticated(s.delivery, s.state, ledger{key: s.key})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	p := dispatch.Preparer{Builder: b, Transcripts: &fakeTranscripts{t: sampleTranscript()}}
	p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// TestSiblingResolutionTask pins a speculative resolution's Task: built
// from its own template with the sibling's fields, on the side branch,
// named resolve, with the conflict template's labels.
func TestSiblingResolutionTask(t *testing.T) {
	dec := prepareResolution(t, dispatch.Builder{Routing: profile.Defaults(), Config: siblingConfig(t)})
	if len(dec.Families) != 1 || len(dec.Families[0].Runs) != 1 || dec.Families[0].Runs[0].Task == nil {
		t.Fatalf("decision %+v", dec)
	}
	task := dec.Families[0].Runs[0].Task
	side := "gordon-resolve-7-01234567-5-fedcba98"
	episode := route.Episode("sperano/gordon", "gordon", "claude-opus", prNumber, siblingHead, headSHA)
	want := "Resolve #7 (https://github.com/sperano/gordon/pull/7) at " + headSHA + " against #5 " +
		"(https://github.com/sperano/gordon/pull/5) at " + siblingHead + " on " + side + ", base main, episode " + episode + "."
	if task.Spec.Prompt != want {
		t.Errorf("prompt %q, want %q", task.Spec.Prompt, want)
	}
	if task.Spec.Branch != side || task.Metadata.Name != "grdn-2051-gordon-resolve-7-fedcba98-01234567" {
		t.Errorf("Task %s on %q", task.Metadata.Name, task.Spec.Branch)
	}
	if task.Metadata.Labels["vikunja.spe.quebec/role"] != "pr-conflict" {
		t.Errorf("labels %v, want the conflict template's", task.Metadata.Labels)
	}
}

// TestSiblingResolutionWithoutTemplate: without its template, a
// speculative resolution is refused rather than built from the conflict
// template, whose run would push to the pull request's branch.
func TestSiblingResolutionWithoutTemplate(t *testing.T) {
	dec := prepareResolution(t, dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)})
	if len(dec.Families) != 1 {
		t.Fatalf("decision %+v", dec)
	}
	fd := dec.Families[0]
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoTemplate || len(fd.Runs) != 0 {
		t.Errorf("family %s/%q runs %d, want refused for its template", fd.Outcome, fd.Reason, len(fd.Runs))
	}
}

// TestSiblingTemplateValidates: a dispatch configuration may key a
// template by the speculative resolution's family, which names no
// run.Family; an empty prompt there is refused as any other's.
func TestSiblingTemplateValidates(t *testing.T) {
	if err := siblingConfig(t).Validate(); err != nil {
		t.Fatalf("Validate = %v", err)
	}
	c := siblingConfig(t)
	c.Families[dispatch.SiblingConflictFamily] = dispatch.Family{Prompt: " "}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "family pr-conflict-sibling: prompt is required") {
		t.Errorf("Validate = %v, want the empty prompt refused", err)
	}
}

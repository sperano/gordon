package dispatch_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	amd64Image = "registry.example/kelos-claude-code-amd64:1"
	archExpr   = `{"key":"kubernetes.io/arch","operator":"In","values":["amd64"]}`
)

func archFixture(t *testing.T, images map[string]string) (dispatch.Config, profile.Config) {
	t.Helper()
	cfg := fixture(t)
	cfg.ArchLabels = map[string]string{"amd64": "amd64", "x86": "amd64", "arm": "arm64"}
	routing := profiletest.Defaults()
	runner := routing.Runners["claude-code"]
	runner.ArchImages = images
	routing.Runners["claude-code"] = runner
	return cfg, routing
}

func setVariantAffinity(cfg *dispatch.Config, affinity string) {
	variant := cfg.Variants["claude-opus"]
	variant.Pod.Affinity = json.RawMessage(affinity)
	cfg.Variants["claude-opus"] = variant
}

// clearAffinity leaves the config's composed pod without an affinity.
func clearAffinity(cfg *dispatch.Config) {
	for k, v := range cfg.Families {
		v.Pod.Affinity = nil
		cfg.Families[k] = v
	}
	for k, v := range cfg.Workspaces {
		v.Affinity = nil
		cfg.Workspaces[k] = v
	}
	for k, v := range cfg.Variants {
		v.Pod.Affinity = nil
		cfg.Variants[k] = v
	}
	for k, v := range cfg.Profiles {
		v.Pod.Affinity = nil
		cfg.Profiles[k] = v
	}
}

func archRun(t *testing.T, cfg dispatch.Config, routing profile.Config, labels ...string) route.Run {
	t.Helper()
	rn, _ := preparedWith(t, routing, cfg, taskUpdated(blockedTask(gordonID, labels...), "claude-opus"), run.TaskImplement)
	return rn
}

func assertJSONEqual(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("affinity %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gj, _ := json.Marshal(g)
	wj, _ := json.Marshal(w)
	if string(gj) != string(wj) {
		t.Fatalf("affinity = %s, want %s", gj, wj)
	}
}

func TestArchLabelSwapsImageWhenRunnerDeclaresOne(t *testing.T) {
	cfg, routing := archFixture(t, map[string]string{"amd64": amd64Image})
	clearAffinity(&cfg)
	rn := archRun(t, cfg, routing, "amd64")
	if got := rn.Task.Spec.Worker.Image; got != amd64Image {
		t.Fatalf("image = %q, want %q", got, amd64Image)
	}
	assertJSONEqual(t, rn.Task.Spec.Worker.PodOverrides.Affinity,
		`{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":[`+archExpr+`]}]}}}`)
}

func TestArchLabelKeepsImageWithoutArchImage(t *testing.T) {
	cfg, routing := archFixture(t, map[string]string{"arm64": "registry.example/arm:1"})
	plain := archRun(t, cfg, routing)
	rn := archRun(t, cfg, routing, "amd64")
	if got, want := rn.Task.Spec.Worker.Image, plain.Task.Spec.Worker.Image; got != want {
		t.Fatalf("image = %q, want unchanged %q", got, want)
	}
	if rn.Task.Spec.Worker.PodOverrides.Affinity == nil {
		t.Fatal("affinity not pinned")
	}
}

func TestArchLabelAppendsToEveryTermAndKeepsTheRest(t *testing.T) {
	cfg, routing := archFixture(t, nil)
	setVariantAffinity(&cfg, `{
		"podAntiAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":[{"topologyKey":"h"}]},
		"nodeAffinity":{
			"preferredDuringSchedulingIgnoredDuringExecution":[{"weight":1,"preference":{"matchExpressions":[{"key":"a","operator":"Exists"}]}}],
			"requiredDuringSchedulingIgnoredDuringExecution":{"extra":true,"nodeSelectorTerms":[
				{"matchExpressions":[{"key":"disk","operator":"In","values":["ssd"]}],"matchFields":[{"key":"metadata.name","operator":"In","values":["n1"]}]},
				{"matchFields":[{"key":"metadata.name","operator":"In","values":["n2"]}]}
			]}
		},
		"unknown":{"x":1}}`)
	rn := archRun(t, cfg, routing, "amd64")
	assertJSONEqual(t, rn.Task.Spec.Worker.PodOverrides.Affinity, `{
		"podAntiAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":[{"topologyKey":"h"}]},
		"nodeAffinity":{
			"preferredDuringSchedulingIgnoredDuringExecution":[{"weight":1,"preference":{"matchExpressions":[{"key":"a","operator":"Exists"}]}}],
			"requiredDuringSchedulingIgnoredDuringExecution":{"extra":true,"nodeSelectorTerms":[
				{"matchExpressions":[{"key":"disk","operator":"In","values":["ssd"]},`+archExpr+`],"matchFields":[{"key":"metadata.name","operator":"In","values":["n1"]}]},
				{"matchFields":[{"key":"metadata.name","operator":"In","values":["n2"]}],"matchExpressions":[`+archExpr+`]}
			]}
		},
		"unknown":{"x":1}}`)
}

func TestArchLabelAddsTermToAffinityWithoutRequiredTerms(t *testing.T) {
	cfg, routing := archFixture(t, nil)
	setVariantAffinity(&cfg, `{"podAntiAffinity":{"a":1},"nodeAffinity":{"preferredDuringSchedulingIgnoredDuringExecution":[]}}`)
	rn := archRun(t, cfg, routing, "amd64")
	assertJSONEqual(t, rn.Task.Spec.Worker.PodOverrides.Affinity, `{"podAntiAffinity":{"a":1},"nodeAffinity":{
		"preferredDuringSchedulingIgnoredDuringExecution":[],
		"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":[`+archExpr+`]}]}}}`)
}

func TestArchLabelTreatsNullAffinityLevelsAsAbsent(t *testing.T) {
	want := `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":[` + archExpr + `]}]}}}`
	for name, affinity := range map[string]string{
		"affinity":     `null`,
		"nodeAffinity": `{"nodeAffinity":null}`,
		"required":     `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, routing := archFixture(t, nil)
			setVariantAffinity(&cfg, affinity)
			rn := archRun(t, cfg, routing, "amd64")
			assertJSONEqual(t, rn.Task.Spec.Worker.PodOverrides.Affinity, want)
		})
	}
}

func TestArchLabelRefusesMalformedAffinity(t *testing.T) {
	for name, affinity := range map[string]string{
		"nodeAffinity":     `{"nodeAffinity":[]}`,
		"required":         `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":"x"}}`,
		"terms":            `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":{}}}}`,
		"term":             `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[null]}}}`,
		"matchExpressions": `{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":{}}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, routing := archFixture(t, nil)
			setVariantAffinity(&cfg, affinity)
			s := taskUpdated(blockedTask(gordonID, "amd64"), "claude-opus")
			fd := preparedArchDecision(t, cfg, routing, s)
			if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodePod {
				t.Fatalf("decision = %s %s, want pod rejection", fd.Outcome, fd.Reason)
			}
		})
	}
}

func TestArchLabelsOfOneArchitectureAndUnknownLabelsAreFine(t *testing.T) {
	cfg, routing := archFixture(t, map[string]string{"amd64": amd64Image})
	rn := archRun(t, cfg, routing, "amd64", "x86", "bug")
	if got := rn.Task.Spec.Worker.Image; got != amd64Image {
		t.Fatalf("image = %q, want %q", got, amd64Image)
	}
	plain := archRun(t, fixture(t), profiletest.Defaults())
	inert := archRun(t, cfg, routing, "bug", "unconfigured")
	if got, want := inert.Task.Spec.Worker.Image, plain.Task.Spec.Worker.Image; got != want {
		t.Fatalf("image = %q, want %q", got, want)
	}
	if got, want := string(inert.Task.Spec.Worker.PodOverrides.Affinity), string(plain.Task.Spec.Worker.PodOverrides.Affinity); got != want {
		t.Fatalf("affinity = %s, want unchanged %s", got, want)
	}
}

func TestConflictingArchLabelsRefuseTask(t *testing.T) {
	cfg, routing := archFixture(t, nil)
	s := taskUpdated(blockedTask(gordonID, "amd64", "arm"), "claude-opus")
	fd := preparedArchDecision(t, cfg, routing, s)
	if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodeArchLabelConflict || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
		t.Fatalf("decision = %s %s, %d runs, %d actions", fd.Outcome, fd.Reason, len(fd.Runs), len(fd.Actions))
	}
}

func TestArchLabelPRRunTakesLinkedTaskLabels(t *testing.T) {
	cfg, routing := archFixture(t, map[string]string{"amd64": amd64Image})
	clearAffinity(&cfg)
	s := prComment()
	pr := *s.state.PullRequest
	pr.Labels = append(pr.Labels, "arm")
	s.state.PullRequest, s.state.PRTask = &pr, linkedTask("amd64")
	rn, _ := preparedWith(t, routing, cfg, s, run.PRFollowUp)
	if got := rn.Task.Spec.Worker.Image; got != amd64Image {
		t.Fatalf("image = %q, want %q", got, amd64Image)
	}
	assertJSONEqual(t, rn.Task.Spec.Worker.PodOverrides.Affinity,
		`{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":[`+archExpr+`]}]}}}`)

	own := prComment()
	opr := *own.state.PullRequest
	opr.Labels = append(opr.Labels, "amd64")
	own.state.PullRequest, own.state.PRTask = &opr, linkedTask("bug")
	cfg, routing = archFixture(t, map[string]string{"amd64": amd64Image})
	plain, _ := preparedWith(t, routing, fixture(t), own, run.PRFollowUp)
	got, _ := preparedWith(t, routing, cfg, own, run.PRFollowUp)
	if got.Task.Spec.Worker.Image != plain.Task.Spec.Worker.Image ||
		string(got.Task.Spec.Worker.PodOverrides.Affinity) != string(plain.Task.Spec.Worker.PodOverrides.Affinity) {
		t.Fatal("a pull request's own label pinned the run")
	}
}

func TestResolvedCarriesArchImages(t *testing.T) {
	_, routing := archFixture(t, map[string]string{"amd64": amd64Image})
	got, err := routing.Resolve(profile.Request{Variant: "claude-opus", Mode: profile.ModeImplement, Project: "gordon"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ArchImages["amd64"] != amd64Image {
		t.Fatalf("ArchImages = %v", got.ArchImages)
	}
}

func preparedArchDecision(t *testing.T, cfg dispatch.Config, routing profile.Config, s sample) route.FamilyDecision {
	t.Helper()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.
		Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec.Families[0]
}

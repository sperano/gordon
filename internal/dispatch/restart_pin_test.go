package dispatch_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The pins of the variant gpt-sol under the stopped Task's configuration
// (N) and the current one (N+1).
const (
	pinVariant     = "gpt-sol"
	pinRunner      = "codex"
	oldPinModel    = "gpt-5.6-sol"
	newPinModel    = "gpt-6.2-sol"
	oldPinImage    = "ericsperano/kelos-codex:old"
	newPinImage    = "ericsperano/kelos-codex:new"
	oldPinArmImage = "ericsperano/kelos-codex:old-arm64"
	newPinArmImage = "ericsperano/kelos-codex:new-arm64"
	newPinAmdImage = "ericsperano/kelos-codex:new-amd64"
	oldPinVersion  = "routing-n"
	newPinVersion  = "routing-n1"
	pinDispatchVer = "dispatch-d"
	pinSecret      = "codex-oauth"
	pinArch        = "arm64"
	pinOtherArch   = "amd64"
	archKey        = "kubernetes.io/arch"
	zoneKey        = "topology.kubernetes.io/zone"
	newPinCredType = "api-key"
	pinEffort      = "high"
	otherEnv       = `{"name":"A","value":"1"}`
	oldModelEnv    = `{"name":"AGENT_MODEL","value":"gpt-5.6-sol"}`
	otherInit      = `{"name":"other","env":[{"name":"B","value":"2"}]}`
	oldModelInit   = `{"name":"init","image":"x","env":[{"name":"AGENT_MODEL","value":"gpt-5.6-sol"},{"name":"B","value":"2"}]}`
)

// pinRouting is the current routing (N+1): gpt-sol on newPinModel, its
// runner on newPinImage (newPinArmImage on arm64).
func pinRouting() profile.Config {
	cfg := profiletest.Defaults()
	cfg.Version = newPinVersion
	v := cfg.Variants[pinVariant]
	v.Model = newPinModel
	cfg.Variants[pinVariant] = v
	r := cfg.Runners[pinRunner]
	r.Image, r.ArchImages = newPinImage, map[string]string{pinArch: newPinArmImage}
	r.CredentialType = newPinCredType
	cfg.Runners[pinRunner] = r
	return cfg
}

// pinnedTask is a gpt-sol run's Task built under N, on image.
func pinnedTask(image string) kelos.Task {
	return kelos.Task{
		Metadata: kelos.Metadata{Name: "grdn-7-cocovm-impl-sol",
			Labels:      map[string]string{dispatch.VariantLabel: pinVariant},
			Annotations: map[string]string{dispatch.VersionAnnotation: oldPinVersion + "/" + pinDispatchVer}},
		Spec: kelos.Spec{Prompt: "the same prompt", Branch: "kelos/task-7",
			Worker: &kelos.Worker{Type: pinRunner, Image: image, Model: oldPinModel, Effort: pinEffort,
				Credentials:     &kelos.Credentials{Type: "oauth", SecretRef: &kelos.Ref{Name: "old-secret"}},
				AgentConfigRefs: []kelos.Ref{{Name: "mcp"}},
				PodOverrides: &kelos.PodOverrides{ServiceAccountName: "agent",
					Env:                 []json.RawMessage{json.RawMessage(otherEnv), json.RawMessage(oldModelEnv)},
					ExtraInitContainers: []json.RawMessage{json.RawMessage(otherInit), json.RawMessage(oldModelInit)}}}},
	}
}

// pinnedProf is the stopped run's profile under N.
func pinnedProf() profile.Resolved {
	return profile.Resolved{ConfigVersion: oldPinVersion, Variant: pinVariant, Agent: pinRunner, Model: oldPinModel,
		Effort: pinEffort, Image: oldPinImage, ArchImages: map[string]string{pinArch: oldPinArmImage},
		CredentialType: "oauth", CredentialSecret: "old-secret"}
}

// TestRepinnedTakesTheCurrentPins: a Task stopped under N, restarted
// under N+1 whose variant's model and image differ, comes out with N+1's
// model, image, AGENT_MODEL entries, credentials and routing version;
// its prompt, branch, effort, other env entries, agent configs and
// dispatch version stay, and the stopped Task is left as it was.
func TestRepinnedTakesTheCurrentPins(t *testing.T) {
	src := pinnedTask(oldPinImage)
	got, p := dispatch.Repinned(src, pinnedProf(), pinRouting())
	w := got.Spec.Worker
	if w.Model != newPinModel || w.Image != newPinImage || w.Effort != pinEffort || w.Type != pinRunner {
		t.Errorf("worker %s %s %s %s", w.Type, w.Model, w.Image, w.Effort)
	}
	if got.Spec.Prompt != "the same prompt" || got.Spec.Branch != "kelos/task-7" ||
		!reflect.DeepEqual(w.AgentConfigRefs, []kelos.Ref{{Name: "mcp"}}) {
		t.Errorf("spec %+v", got.Spec)
	}
	wantCred := kelos.Credentials{Type: newPinCredType, SecretRef: &kelos.Ref{Name: pinSecret}}
	if !reflect.DeepEqual(*w.Credentials, wantCred) {
		t.Errorf("credentials %+v, want %+v", *w.Credentials, wantCred)
	}
	wantEnv := []string{otherEnv, `{"name":"AGENT_MODEL","value":"gpt-6.2-sol"}`}
	wantInit := []string{otherInit,
		`{"env":[{"name":"AGENT_MODEL","value":"gpt-6.2-sol"},{"name":"B","value":"2"}],"image":"x","name":"init"}`}
	if env := raws(w.PodOverrides.Env); !reflect.DeepEqual(env, wantEnv) {
		t.Errorf("env %v, want %v", env, wantEnv)
	}
	if init := raws(w.PodOverrides.ExtraInitContainers); !reflect.DeepEqual(init, wantInit) {
		t.Errorf("init containers %v, want %v", init, wantInit)
	}
	if v := got.Metadata.Annotations[dispatch.VersionAnnotation]; v != newPinVersion+"/"+pinDispatchVer {
		t.Errorf("config version %q", v)
	}
	want := profile.Resolved{ConfigVersion: newPinVersion, Variant: pinVariant, Agent: pinRunner, Model: newPinModel,
		Effort: pinEffort, Image: newPinImage, ArchImages: map[string]string{pinArch: newPinArmImage},
		CredentialType: newPinCredType, CredentialSecret: pinSecret}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("profile %+v, want %+v", p, want)
	}
	if !reflect.DeepEqual(src, pinnedTask(oldPinImage)) {
		t.Errorf("the stopped Task changed: %+v", src)
	}
}

// raws is each message as a string.
func raws(in []json.RawMessage) []string {
	out := make([]string, len(in))
	for i, r := range in {
		out[i] = string(r)
	}
	return out
}

// archAffinity is a required node affinity whose terms each require
// kubernetes.io/arch In the term's values.
func archAffinity(terms ...[]string) json.RawMessage {
	out := []map[string]any{}
	for _, values := range terms {
		out = append(out, requirementTerm(archKey, "In", values))
	}
	return nodeAffinity(out)
}

// requirementAffinity is a required node affinity of one term with one
// requirement: key, operator and values.
func requirementAffinity(key, operator string, values []string) json.RawMessage {
	return nodeAffinity([]map[string]any{requirementTerm(key, operator, values)})
}

func requirementTerm(key, operator string, values []string) map[string]any {
	return map[string]any{"matchExpressions": []map[string]any{
		{"key": key, "operator": operator, "values": values}}}
}

func nodeAffinity(out []map[string]any) json.RawMessage {
	b, err := json.Marshal(map[string]any{"nodeAffinity": map[string]any{
		"requiredDuringSchedulingIgnoredDuringExecution": map[string]any{"nodeSelectorTerms": out}}})
	if err != nil {
		panic(err)
	}
	return b
}

// TestRepinnedImage: a Task on its runner's arch image takes the current
// arch image, found by the stopped run's arch images or the runner's;
// a pod pinned to one arch is matched on that arch alone, an unpinned
// one (no, several or conflicting arch values, only other keys or
// operators, or an unreadable affinity), of arches sharing the image,
// on the first by name; any other, and one on an arch routing dropped, takes the runner's image.
func TestRepinnedImage(t *testing.T) {
	noArch := pinnedProf()
	noArch.ArchImages = nil
	shared := pinnedProf()
	shared.ArchImages = map[string]string{pinArch: oldPinArmImage, pinOtherArch: oldPinArmImage}
	bothArches := pinRouting()
	r := bothArches.Runners[pinRunner]
	r.ArchImages = map[string]string{pinArch: newPinArmImage, pinOtherArch: newPinAmdImage}
	bothArches.Runners[pinRunner] = r
	armDropped := pinRouting()
	r = armDropped.Runners[pinRunner]
	r.ArchImages = map[string]string{pinOtherArch: newPinAmdImage}
	armDropped.Runners[pinRunner] = r
	cases := []struct {
		name, image string
		affinity    json.RawMessage
		prof        profile.Resolved
		routing     profile.Config
		want        string
	}{
		{"old arch image", oldPinArmImage, nil, pinnedProf(), pinRouting(), newPinArmImage},
		{"current arch image", newPinArmImage, nil, noArch, pinRouting(), newPinArmImage},
		{"old arch image, unrecorded", oldPinArmImage, nil, noArch, pinRouting(), newPinImage},
		{"default image", oldPinImage, nil, pinnedProf(), pinRouting(), newPinImage},
		{"arch dropped from routing", oldPinArmImage, nil, pinnedProf(), armDropped, newPinImage},
		{"arches sharing the image", oldPinArmImage, nil, shared, bothArches, newPinAmdImage},
		{"shared image, pinned arch", oldPinArmImage, archAffinity([]string{pinArch}, []string{pinArch}),
			shared, bothArches, newPinArmImage},
		{"shared image, other pinned arch", oldPinArmImage, archAffinity([]string{pinOtherArch}),
			shared, bothArches, newPinAmdImage},
		{"pinned arch not the image's", oldPinArmImage, archAffinity([]string{pinOtherArch}),
			pinnedProf(), bothArches, newPinImage},
		{"several arch values", oldPinArmImage, archAffinity([]string{pinArch, pinOtherArch}),
			shared, bothArches, newPinAmdImage},
		{"conflicting arch terms", oldPinArmImage, archAffinity([]string{pinArch}, []string{pinOtherArch}),
			shared, bothArches, newPinAmdImage},
		{"unreadable affinity", oldPinArmImage, json.RawMessage(`[]`), shared, bothArches, newPinAmdImage},
		{"single-valued other requirement", oldPinArmImage, requirementAffinity(zoneKey, "In", []string{pinArch}),
			shared, bothArches, newPinAmdImage},
		{"arch NotIn requirement", oldPinArmImage, requirementAffinity(archKey, "NotIn", []string{pinArch}),
			shared, bothArches, newPinAmdImage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := pinnedTask(tc.image)
			task.Spec.Worker.PodOverrides.Affinity = tc.affinity
			got, p := dispatch.Repinned(task, tc.prof, tc.routing)
			if got.Spec.Worker.Image != tc.want || p.Image != tc.want {
				t.Errorf("image %q, profile %q, want %q", got.Spec.Worker.Image, p.Image, tc.want)
			}
		})
	}
}

// TestRepinnedLeavesWhatItCannotRepin: a Task with no worker, of a
// variant or runner routing does not know, or whose runner's agent type
// changed, is returned as it is, with its profile.
func TestRepinnedLeavesWhatItCannotRepin(t *testing.T) {
	unknownVariant := pinnedProf()
	unknownVariant.Variant = "nope"
	noWorker := pinnedTask(oldPinImage)
	noWorker.Spec.Worker = nil
	noRunner := pinRouting()
	delete(noRunner.Runners, pinRunner)
	otherType := pinRouting()
	r := otherType.Runners[pinRunner]
	r.Type = "claude-code"
	otherType.Runners[pinRunner] = r
	cases := []struct {
		name    string
		task    kelos.Task
		prof    profile.Resolved
		routing profile.Config
	}{
		{"unknown variant", pinnedTask(oldPinImage), unknownVariant, pinRouting()},
		{"no worker", noWorker, pinnedProf(), pinRouting()},
		{"unknown runner", pinnedTask(oldPinImage), pinnedProf(), noRunner},
		{"agent type changed", pinnedTask(oldPinImage), pinnedProf(), otherType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, p := dispatch.Repinned(tc.task, tc.prof, tc.routing)
			if !reflect.DeepEqual(got, tc.task) || !reflect.DeepEqual(p, tc.prof) {
				t.Errorf("repinned to %+v, profile %+v", got, p)
			}
		})
	}
}

// TestRepinnedVariantFromLabel: a profile naming no variant re-pins by
// the Task's variant label.
func TestRepinnedVariantFromLabel(t *testing.T) {
	prof := pinnedProf()
	prof.Variant = ""
	got, p := dispatch.Repinned(pinnedTask(oldPinImage), prof, pinRouting())
	if got.Spec.Worker.Model != newPinModel || p.Model != newPinModel {
		t.Errorf("model %q, profile %q, want %q", got.Spec.Worker.Model, p.Model, newPinModel)
	}
}

// TestRepinnedSameModelKeepsThePod: a variant whose model did not change
// leaves the pod overrides as they were, byte for byte.
func TestRepinnedSameModelKeepsThePod(t *testing.T) {
	routing := pinRouting()
	v := routing.Variants[pinVariant]
	v.Model = oldPinModel
	routing.Variants[pinVariant] = v
	src := pinnedTask(oldPinImage)
	got, _ := dispatch.Repinned(src, pinnedProf(), routing)
	if got.Spec.Worker.PodOverrides != src.Spec.Worker.PodOverrides {
		t.Errorf("pod overrides replaced: %+v", got.Spec.Worker.PodOverrides)
	}
	if got.Spec.Worker.Image != newPinImage {
		t.Errorf("image %q, want %q", got.Spec.Worker.Image, newPinImage)
	}
}

// TestRepinnedKeepsInitContainersWithoutEnv: an init container with no
// env list, or one that is not a JSON object, is kept byte for byte when
// the model changes.
func TestRepinnedKeepsInitContainersWithoutEnv(t *testing.T) {
	inits := []string{`{"name":"noenv", "image":"x"}`, `"not an object"`}
	src := pinnedTask(oldPinImage)
	src.Spec.Worker.PodOverrides.ExtraInitContainers = []json.RawMessage{
		json.RawMessage(inits[0]), json.RawMessage(inits[1])}
	got, _ := dispatch.Repinned(src, pinnedProf(), pinRouting())
	if got.Spec.Worker.Model != newPinModel {
		t.Fatalf("model %q, want %q", got.Spec.Worker.Model, newPinModel)
	}
	if init := raws(got.Spec.Worker.PodOverrides.ExtraInitContainers); !reflect.DeepEqual(init, inits) {
		t.Errorf("init containers %v, want %v", init, inits)
	}
}

// TestRepinnedModelEnvFromValueFrom: an AGENT_MODEL entry read from a
// reference takes the model as its value instead.
func TestRepinnedModelEnvFromValueFrom(t *testing.T) {
	src := pinnedTask(oldPinImage)
	src.Spec.Worker.PodOverrides.Env = []json.RawMessage{
		json.RawMessage(`{"name":"AGENT_MODEL","valueFrom":{"configMapKeyRef":{"name":"m","key":"k"}}}`)}
	got, _ := dispatch.Repinned(src, pinnedProf(), pinRouting())
	want := []string{`{"name":"AGENT_MODEL","value":"gpt-6.2-sol"}`}
	if env := raws(got.Spec.Worker.PodOverrides.Env); !reflect.DeepEqual(env, want) {
		t.Errorf("env %v, want %v", env, want)
	}
}

// TestRepinnedCredentials: the account label's Secret replaces the
// stopped Task's; a runner without accounts gives its credential_secret,
// a runner without one no Secret, and an account the runner no longer
// lists gives none, never the stopped Task's Secret.
func TestRepinnedCredentials(t *testing.T) {
	cases := []struct {
		name, account string
		accounts      map[string]string
		secret        string
		want          *kelos.Ref
	}{
		{"account", "spare", map[string]string{"spare": "codex-spare"}, pinSecret, &kelos.Ref{Name: "codex-spare"}},
		{"no accounts", "", nil, pinSecret, &kelos.Ref{Name: pinSecret}},
		{"no secret", "", nil, "", nil},
		{"unlisted account", "gone", map[string]string{"spare": "codex-spare"}, pinSecret, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routing := pinRouting()
			r := routing.Runners[pinRunner]
			r.Accounts, r.CredentialSecret = tc.accounts, tc.secret
			routing.Runners[pinRunner] = r
			src := pinnedTask(oldPinImage)
			if tc.account != "" {
				src.Metadata.Labels[dispatch.AccountLabel] = tc.account
			}
			got, p := dispatch.Repinned(src, pinnedProf(), routing)
			if ref := got.Spec.Worker.Credentials.SecretRef; !reflect.DeepEqual(ref, tc.want) {
				t.Errorf("secretRef %+v, want %+v", ref, tc.want)
			}
			wantSecret := ""
			if tc.want != nil {
				wantSecret = tc.want.Name
			}
			if p.CredentialSecret != wantSecret {
				t.Errorf("profile secret %q, want %q", p.CredentialSecret, wantSecret)
			}
		})
	}
}

// TestRepinnedVersionAnnotation: an annotation with no separator is
// replaced whole, and a Task without one gets none.
func TestRepinnedVersionAnnotation(t *testing.T) {
	bare := pinnedTask(oldPinImage)
	bare.Metadata.Annotations[dispatch.VersionAnnotation] = oldPinVersion
	got, _ := dispatch.Repinned(bare, pinnedProf(), pinRouting())
	if v := got.Metadata.Annotations[dispatch.VersionAnnotation]; v != newPinVersion {
		t.Errorf("config version %q, want %q", v, newPinVersion)
	}
	none := pinnedTask(oldPinImage)
	none.Metadata.Annotations = nil
	got, _ = dispatch.Repinned(none, pinnedProf(), pinRouting())
	if v, ok := got.Metadata.Annotations[dispatch.VersionAnnotation]; ok {
		t.Errorf("config version %q set", v)
	}
}

// TestPrepareRepinsARestart: a restart command's copy of a run stopped
// under N, prepared under N+1, runs N+1's model and image.
func TestPrepareRepinsARestart(t *testing.T) {
	src := pinnedTask(oldPinImage)
	id := run.Identity{Family: run.TaskImplement, Project: "sillage", Variant: pinVariant, TaskID: 7,
		GordonTaskID: 7, Retry: 1}
	dec := route.Decision{Outcome: route.Dispatch, Families: []route.FamilyDecision{{Family: run.TaskCommand,
		Outcome: route.Dispatch, Runs: []route.Run{{Name: id.Name(), Identity: id, RestartOf: &src,
			Profile: pinnedProf()}}}}}
	p := dispatch.Preparer{Builder: dispatch.Builder{Routing: pinRouting()}}
	p.Prepare(context.Background(), restartInbox, event.Event{}, route.State{}, &dec)
	rn := dec.Families[0].Runs[0]
	if w := rn.Task.Spec.Worker; w.Model != newPinModel || w.Image != newPinImage {
		t.Errorf("worker model %q image %q", w.Model, w.Image)
	}
	if rn.Profile.Model != newPinModel || rn.Profile.ConfigVersion != newPinVersion {
		t.Errorf("profile model %q version %q", rn.Profile.Model, rn.Profile.ConfigVersion)
	}
}

package dispatch

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
)

// modelEnv is the pod's (and its init containers') env entry naming the
// run's model, rendered from the family's "{{.model}}".
const modelEnv = "AGENT_MODEL"

// versionSeparator joins the routing and dispatch versions of
// VersionAnnotation.
const versionSeparator = "/"

// Repinned is t, a restart's copy of a stopped run's Task, and prof, its
// run's profile, re-pinned to the routing configuration's current values
// for the run's variant (prof.Variant, else its VariantLabel): the
// variant's model (spec.worker.model and every AGENT_MODEL env entry),
// its runner's image (its arch image when the stopped Task ran one) and
// credential type, and the credential Secret of the Task's account
// label (none for an account the runner no longer lists).
// VersionAnnotation records routing's version before its separator; the
// dispatch version, of the pod and prompt the copy keeps, stays. The prompt, branch, effort, pod pieces and agent configs stay
// the stopped Task's. A Task with no worker, of a variant or runner
// routing does not know, or whose runner's agent type changed (its pod
// and agent configs were rendered for the old agent), is returned as it
// is. The annotations and the worker are copied, never shared with t.
func Repinned(t kelos.Task, prof profile.Resolved, routing profile.Config) (kelos.Task, profile.Resolved) {
	variant := cmp.Or(prof.Variant, t.Metadata.Labels[VariantLabel])
	v, ok := routing.Variants[variant]
	if !ok || t.Spec.Worker == nil {
		return t, prof
	}
	runner, ok := routing.Runners[v.Runner]
	if !ok || runner.Type != t.Spec.Worker.Type {
		return t, prof
	}
	w := *t.Spec.Worker
	w.Image = repinnedImage(w.Image, prof.ArchImages, runner)
	if w.Model != v.Model {
		w.PodOverrides = withModelEnv(w.PodOverrides, v.Model)
		w.Model = v.Model
	}
	c := kelos.Credentials{}
	if w.Credentials != nil {
		c = *w.Credentials
	}
	c.Type = runner.CredentialType
	// An account the runner no longer lists gives no Secret: the copy
	// never reuses a credential routing dropped.
	secret, _, _ := runner.Credential(t.Metadata.Labels[AccountLabel])
	c.SecretRef = nil
	if secret != "" {
		c.SecretRef = &kelos.Ref{Name: secret}
	}
	prof.CredentialSecret = secret
	w.Credentials, t.Spec.Worker = &c, &w
	t.Metadata.Annotations = repinnedVersion(t.Metadata.Annotations, routing.Version)
	prof.ConfigVersion, prof.Agent, prof.Model, prof.Image = routing.Version, runner.Type, v.Model, w.Image
	prof.ArchImages, prof.CredentialType = maps.Clone(runner.ArchImages), runner.CredentialType
	return t, prof
}

// repinnedImage is the runner's image for the architecture whose image
// the stopped Task ran (by the stopped run's arch images or the runner's
// current ones; of arches sharing that image, the first by name), else
// the runner's image.
func repinnedImage(old string, stopped map[string]string, runner profile.Runner) string {
	for _, images := range []map[string]string{stopped, runner.ArchImages} {
		for _, arch := range slices.Sorted(maps.Keys(images)) {
			if images[arch] == old && runner.ArchImages[arch] != "" {
				return runner.ArchImages[arch]
			}
		}
	}
	return runner.Image
}

// repinnedVersion is ann with VersionAnnotation's routing version
// replaced by version (a copy; ann is left as it is). An annotation
// with no separator is replaced whole.
func repinnedVersion(ann map[string]string, version string) map[string]string {
	out := maps.Clone(ann)
	if out == nil {
		out = map[string]string{}
	}
	old, ok := out[VersionAnnotation]
	if !ok {
		return out
	}
	if _, dispatchVersion, found := strings.Cut(old, versionSeparator); found {
		out[VersionAnnotation] = version + versionSeparator + dispatchVersion
	} else {
		out[VersionAnnotation] = version
	}
	return out
}

// withModelEnv is a copy of pod whose AGENT_MODEL env entries, its own
// and its init containers', name model; every other entry is kept byte
// for byte. A nil pod stays nil.
func withModelEnv(pod *kelos.PodOverrides, model string) *kelos.PodOverrides {
	if pod == nil {
		return nil
	}
	p := *pod
	p.Env, _ = modelEntries(pod.Env, model)
	p.ExtraInitContainers = make([]json.RawMessage, len(pod.ExtraInitContainers))
	for i, raw := range pod.ExtraInitContainers {
		p.ExtraInitContainers[i] = containerWithModel(raw, model)
	}
	if pod.ExtraInitContainers == nil {
		p.ExtraInitContainers = nil
	}
	return &p
}

// containerWithModel is the init container raw with its AGENT_MODEL env
// entries naming model; raw itself when it has none or is not an object
// with an env list.
func containerWithModel(raw json.RawMessage, model string) json.RawMessage {
	var c map[string]json.RawMessage
	if err := json.Unmarshal(raw, &c); err != nil || c["env"] == nil {
		return raw
	}
	var env []json.RawMessage
	if err := json.Unmarshal(c["env"], &env); err != nil {
		return raw
	}
	env, changed := modelEntries(env, model)
	if !changed {
		return raw
	}
	out, err := json.Marshal(env)
	if err != nil {
		return raw
	}
	c["env"] = out
	repinned, err := json.Marshal(c)
	if err != nil {
		return raw
	}
	return repinned
}

// modelEntries is a copy of env whose AGENT_MODEL entries take model as
// their value (a valueFrom dropped), and whether it has one; a nil env
// stays nil.
func modelEntries(env []json.RawMessage, model string) ([]json.RawMessage, bool) {
	if env == nil {
		return nil, false
	}
	changed := false
	out := make([]json.RawMessage, len(env))
	for i, raw := range env {
		out[i] = raw
		var e map[string]json.RawMessage
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		var name string
		if json.Unmarshal(e["name"], &name) != nil || name != modelEnv {
			continue
		}
		value, err := json.Marshal(model)
		if err != nil {
			continue
		}
		delete(e, "valueFrom")
		e["value"] = value
		if b, err := json.Marshal(e); err == nil {
			out[i], changed = b, true
		}
	}
	return out, changed
}

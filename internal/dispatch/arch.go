package dispatch

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
)

const (
	// archNodeLabel is the node label naming a node's CPU architecture.
	archNodeLabel = "kubernetes.io/arch"
	// archOperator matches a node whose label is one of the values.
	archOperator = "In"

	nodeAffinityKey = "nodeAffinity"
	requiredKey     = "requiredDuringSchedulingIgnoredDuringExecution"
	termsKey        = "nodeSelectorTerms"
	expressionsKey  = "matchExpressions"
)

func (c Config) validateArchLabels() error {
	for _, label := range slices.Sorted(maps.Keys(c.ArchLabels)) {
		trimmed := strings.TrimSpace(label)
		if trimmed == "" {
			return fmt.Errorf("dispatch config: arch_labels contains an empty label")
		}
		if trimmed != label {
			return fmt.Errorf("dispatch config: arch label %q has leading or trailing whitespace", label)
		}
		arch := c.ArchLabels[label]
		if strings.TrimSpace(arch) == "" {
			return fmt.Errorf("dispatch config: arch label %q has an empty architecture", label)
		}
		if strings.TrimSpace(arch) != arch {
			return fmt.Errorf("dispatch config: arch label %q has architecture %q with leading or trailing whitespace", label, arch)
		}
	}
	return nil
}

// applyArchLabel returns the worker image and pod of a run whose labels
// select an architecture: the runner's image for it when it declares one,
// and the pod pinned to nodes of that architecture. An unconfigured label
// stays inert and leaves the image and pod as composed.
func (b Builder) applyArchLabel(in Input, prof profile.Resolved, pod *kelos.PodOverrides) (string, *kelos.PodOverrides, error) {
	arch, ok, err := b.selectedArch(in)
	if err != nil || !ok {
		return prof.Image, pod, err
	}
	if pod == nil {
		pod = &kelos.PodOverrides{}
	}
	pod.Affinity, err = affinityWithArch(pod.Affinity, arch)
	if err != nil {
		return "", nil, err
	}
	if image := prof.ArchImages[arch]; image != "" {
		return image, pod, nil
	}
	return prof.Image, pod, nil
}

func (b Builder) selectedArch(in Input) (string, bool, error) {
	selected := ""
	for _, label := range sourceLabels(in) {
		arch, ok := b.Config.ArchLabels[label]
		if !ok {
			continue
		}
		if selected != "" && selected != arch {
			return "", false, refuse(CodeArchLabelConflict, "labels select both %s and %s", selected, arch)
		}
		selected = arch
	}
	return selected, selected != "", nil
}

// affinityWithArch adds the architecture requirement to every required
// node selector term (Kubernetes ORs the terms), or creates the one term
// when the affinity requires none. Everything else in it stays as is.
func affinityWithArch(raw json.RawMessage, arch string) (json.RawMessage, error) {
	affinity, err := objectOf(raw, "affinity")
	if err != nil {
		return nil, err
	}
	nodeAffinity, err := objectOf(affinity[nodeAffinityKey], nodeAffinityKey)
	if err != nil {
		return nil, err
	}
	required, err := objectOf(nodeAffinity[requiredKey], requiredKey)
	if err != nil {
		return nil, err
	}
	terms, err := termsWithArch(required[termsKey], arch)
	if err != nil {
		return nil, err
	}
	for _, level := range []struct {
		object map[string]json.RawMessage
		key    string
		value  any
	}{{required, termsKey, terms}, {nodeAffinity, requiredKey, required}, {affinity, nodeAffinityKey, nodeAffinity}} {
		if level.object[level.key], err = json.Marshal(level.value); err != nil {
			return nil, refuse(CodePod, "affinity: %v", err)
		}
	}
	out, err := json.Marshal(affinity)
	if err != nil {
		return nil, refuse(CodePod, "affinity: %v", err)
	}
	return out, nil
}

func termsWithArch(raw json.RawMessage, arch string) ([]map[string]json.RawMessage, error) {
	var terms []map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &terms); err != nil {
			return nil, refuse(CodePod, "affinity %s: want a list of objects", termsKey)
		}
	}
	if len(terms) == 0 {
		terms = []map[string]json.RawMessage{{}}
	}
	requirement := map[string]any{"key": archNodeLabel, "operator": archOperator, "values": []string{arch}}
	for i, term := range terms {
		if term == nil {
			return nil, refuse(CodePod, "affinity %s: want a list of objects", termsKey)
		}
		var expressions []json.RawMessage
		if raw, ok := term[expressionsKey]; ok {
			if err := json.Unmarshal(raw, &expressions); err != nil {
				return nil, refuse(CodePod, "affinity %s: want a list", expressionsKey)
			}
		}
		added, err := json.Marshal(requirement)
		if err != nil {
			return nil, refuse(CodePod, "affinity: %v", err)
		}
		if term[expressionsKey], err = json.Marshal(append(expressions, added)); err != nil {
			return nil, refuse(CodePod, "affinity: %v", err)
		}
		terms[i] = term
	}
	return terms, nil
}

// objectOf decodes raw as an object: an absent value or a JSON null, which
// Kubernetes reads as absent, is an empty one.
func objectOf(raw json.RawMessage, name string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &object); err != nil {
			return nil, refuse(CodePod, "%s: want an object", name)
		}
	}
	if object == nil {
		object = map[string]json.RawMessage{}
	}
	return object, nil
}

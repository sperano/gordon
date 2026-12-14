package globalsession

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// TestHash: whitespace in the spec does not change it; each field does.
func TestHash(t *testing.T) {
	base := Hash(claude())
	if len(base) != hashLength {
		t.Fatalf("hash %q", base)
	}
	spaced := claude()
	spaced.Spec = json.RawMessage("{ \"worker\" : { \"type\" : \"claude-code\" } }")
	if Hash(spaced) != base {
		t.Error("whitespace changed the hash")
	}
	variant, spec, refresh, label := claude(), claude(), claude(), claude()
	variant.Variant = "claude-sonnet"
	spec.Spec = json.RawMessage(`{"worker":{"type":"claude-code","x":1}}`)
	refresh.RefreshCommand = []string{"other"}
	label.Labels = map[string]string{"app": "other"}
	for name, h := range map[string]string{"variant": Hash(variant), "spec": Hash(spec), "refresh": Hash(refresh),
		"label": Hash(label)} {
		if h == base {
			t.Errorf("a changed %s kept the hash", name)
		}
	}
}

func TestRenderKeepsTheTemplate(t *testing.T) {
	obj, err := Render(global(), claude(), 5)
	if err != nil {
		t.Fatal(err)
	}
	meta := obj["metadata"].(map[string]any)
	labels, annotations := meta["labels"].(map[string]string), meta["annotations"].(map[string]string)
	if meta["name"] != "global-chat" || labels["app"] != "chat" || labels[ManagedLabel] != "true" ||
		annotations["note"] != "x" || annotations[TemplateAnnotation] != "claude" || annotations[RevisionAnnotation] != "5" {
		t.Fatalf("rendered %v", obj)
	}
	if claude().Labels[ManagedLabel] != "" {
		t.Fatal("Render changed the template's labels")
	}
	bad := claude()
	bad.Spec = json.RawMessage(`[`)
	if _, err := Render(global(), bad, 0); err == nil {
		t.Fatal("a bad spec rendered")
	}
}

func TestSwitchingAndRunningTemplate(t *testing.T) {
	g := global()
	for _, tc := range []struct {
		name  string
		state store.GlobalSession
		want  bool
	}{
		{"none seen", store.GlobalSession{}, true},
		{"running the choice", store.GlobalSession{Template: "codex", Revision: 2, Running: true,
			RunningTemplate: "codex", RunningRevision: 2}, false},
		{"default running", store.GlobalSession{Running: true, RunningTemplate: "claude"}, false},
		{"older choice", store.GlobalSession{Template: "codex", Revision: 2, Running: true,
			RunningTemplate: "codex", RunningRevision: 1}, true},
		{"other template", store.GlobalSession{Template: "codex", Revision: 2, Running: true,
			RunningTemplate: "claude", RunningRevision: 2}, true},
	} {
		if got := Switching(g, tc.state); got != tc.want {
			t.Errorf("%s: Switching = %v", tc.name, got)
		}
	}
	var s kelos.Session
	s.Metadata.Annotations = map[string]string{TemplateAnnotation: "codex"}
	if tmpl, ok := RunningTemplate(g, s); !ok || tmpl.Name != "codex" {
		t.Errorf("RunningTemplate = %v, %v", tmpl.Name, ok)
	}
	s.Metadata.Annotations = nil
	if _, ok := RunningTemplate(g, s); ok {
		t.Error("an unannotated Session has a template")
	}
}

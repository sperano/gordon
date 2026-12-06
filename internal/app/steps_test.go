package app

import (
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/upstream"
)

// TestArgoCDSyncs: ArgoCD is read through the Kelos API settings in its
// own namespace, and only when that namespace is configured.
func TestArgoCDSyncs(t *testing.T) {
	gh := upstream.GitHub{}
	for name, cfg := range map[string]config.Worker{"no Kelos": {}, "no namespace": {Kelos: &config.Kelos{}}} {
		if s, err := argoCDSyncs(cfg, gh); s != nil || err != nil {
			t.Errorf("%s: %+v, %v; want none", name, s, err)
		}
	}
	cfg := config.Worker{Kelos: &config.Kelos{APIURL: "https://api", TokenFile: "/token", ArgoCDNamespace: "argocd"}}
	s, err := argoCDSyncs(cfg, gh)
	if err != nil || s == nil {
		t.Fatalf("argoCDSyncs = %+v, %v", s, err)
	}
	if a := s.Apps; a.BaseURL != "https://api" || a.Namespace != "argocd" || a.TokenFile != "/token" || a.HTTP == nil ||
		s.Commits != gh {
		t.Errorf("syncs %+v, apps %+v", s, a)
	}
	cfg.Kelos.CAFile = "/missing/ca.crt"
	if _, err := argoCDSyncs(cfg, gh); err == nil {
		t.Error("an unreadable CA file read")
	}
}

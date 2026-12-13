package buildtask

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
)

// runnerProfile is the routing configuration's image-build-runner
// profile (Hollingsworth's helm/gordon routing-config.json).
const runnerProfile = "image-build-runner"

func routingProfiles() map[string]profile.Profile {
	return map[string]profile.Profile{runnerProfile: {ServiceAccount: "image-build-runner",
		Capabilities: []profile.Capability{"image-build-run"}}}
}

// dispatchFixture is the dispatch configuration the dispatch goldens
// are built from.
func dispatchFixture(t *testing.T) dispatch.Config {
	t.Helper()
	raw, err := os.ReadFile("../dispatch/testdata/hollingsworth.json")
	if err != nil {
		t.Fatal(err)
	}
	var c dispatch.Config
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestTheGoldenTemplateIsAdmitted: the image-build-runner Task passes
// the admission check against the dispatch fixture.
func TestTheGoldenTemplateIsAdmitted(t *testing.T) {
	if err := loadTestTemplate(t).Admit(dispatchFixture(t), routingProfiles()); err != nil {
		t.Fatal(err)
	}
}

// templateWith is the golden template with old replaced by new.
func templateWith(t *testing.T, old, new string) *Template {
	t.Helper()
	raw, err := os.ReadFile(templateFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("template lacks %q", old)
	}
	tmpl, err := ParseTemplate([]byte(strings.Replace(string(raw), old, new, 1)), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func TestAdmitRefuses(t *testing.T) {
	cases := map[string]struct {
		old, new, want string
	}{
		"unknown profile": {`"kelos.spe.quebec/profile": "image-build-runner"`, `"kelos.spe.quebec/profile": "gordon"`,
			`label kelos.spe.quebec/profile "gordon" names no routing profile`},
		"no profile": {`"kelos.spe.quebec/profile": "image-build-runner",`, ``,
			`label kelos.spe.quebec/profile "" names no routing profile`},
		"another account": {`"serviceAccountName": "image-build-runner"`, `"serviceAccountName": "kelos-reader"`,
			`it runs as ServiceAccount "kelos-reader", profile image-build-runner's is "image-build-runner"`},
		"secret not granted": {`"secretName": "image-build-registry"`, `"secretName": "kelos-github-token"`,
			`profile "image-build-runner" does not grant [kelos-github-token]`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := templateWith(t, c.old, c.new).Admit(dispatchFixture(t), routingProfiles())
			if !errors.Is(err, ErrNotAdmitted) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Admit = %v, want ErrNotAdmitted with %q", err, c.want)
			}
		})
	}
}

// TestAdmitRefusesAProfileTheDispatchConfigurationLacks: the routing
// profile alone is not enough, the dispatch configuration must list it.
func TestAdmitRefusesAProfileTheDispatchConfigurationLacks(t *testing.T) {
	d := dispatchFixture(t)
	delete(d.Profiles, runnerProfile)
	err := loadTestTemplate(t).Admit(d, routingProfiles())
	if !errors.Is(err, ErrNotAdmitted) || !errors.Is(err, dispatch.ErrUnknownProfile) {
		t.Fatalf("Admit = %v, want ErrNotAdmitted and dispatch.ErrUnknownProfile", err)
	}
}

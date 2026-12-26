package profile

import (
	"strings"
	"testing"
)

// TestConfiguredCapabilitiesClassifyAlone: a capabilities map classifies
// the installation's names, and only those: a name the fixture's map
// classifies is unknown once the map is replaced; the built-in ones keep
// their class.
func TestConfiguredCapabilitiesClassifyAlone(t *testing.T) {
	c := Defaults()
	c.Capabilities = map[Capability]CapabilityClass{"aws-step-dns": {Writes: true}, "vault-read": {}}
	cases := map[Capability][2]bool{
		"aws-step-dns": {true, true}, "vault-read": {false, true},
		"github-write": {false, false}, "mactest": {false, false},
		PostMergeStep: {true, true}, ClusterWrite: {true, true}, AWSApply: {true, true}, AnsibleApply: {true, true},
	}
	for name, want := range cases {
		if writing, known := c.Writes(name); writing != want[0] || known != want[1] {
			t.Errorf("Writes(%s) = %v, %v; want %v, %v", name, writing, known, want[0], want[1])
		}
	}
}

// TestStepProfileGrantsAConfiguredCapability: a recipe profile may grant
// the installation's own credential capability once the map classifies
// it, and is refused while nothing does.
func TestStepProfileGrantsAConfiguredCapability(t *testing.T) {
	c := stepConfig()
	c.Profiles[stepProfile] = Profile{ServiceAccount: stepSA, Capabilities: []Capability{PostMergeStep, "aws-step-dns"}}
	checkErr(t, c.ValidatePostMergeSteps(),
		`post_merge_steps: recipe "onboard": unknown-capability: profile "steps-onboard" grants unclassified aws-step-dns`)
	c.Capabilities = map[Capability]CapabilityClass{"aws-step-dns": {Writes: true}}
	checkErr(t, c.ValidatePostMergeSteps(), "")
	if _, err := c.ResolveStep(Step{Recipe: stepRecipe}, stepProject); err != nil {
		t.Errorf("ResolveStep: %v", err)
	}
}

func TestValidateCapabilities(t *testing.T) {
	cases := []struct {
		name string
		caps map[Capability]CapabilityClass
		want string
	}{
		{"none", nil, ""},
		{"valid", map[Capability]CapabilityClass{"aws-step-dns": {Writes: true}, "a": {}}, ""},
		{"built in", map[Capability]CapabilityClass{"ok": {}, PostMergeStep: {Writes: true}},
			`capabilities: "post-merge-step" is built in: Gordon classifies it`},
		{"uppercase", map[Capability]CapabilityClass{"Vault": {}},
			`capabilities: "Vault" must be 1 to 63 characters of [a-z0-9-], starting and ending with [a-z0-9]`},
		{"trailing dash", map[Capability]CapabilityClass{"vault-": {}},
			`capabilities: "vault-" must be 1 to 63 characters of [a-z0-9-], starting and ending with [a-z0-9]`},
		{"empty", map[Capability]CapabilityClass{"": {}},
			`capabilities: "" must be 1 to 63 characters of [a-z0-9-], starting and ending with [a-z0-9]`},
		{"64 chars", map[Capability]CapabilityClass{Capability(strings.Repeat("a", 64)): {}},
			`capabilities: "` + strings.Repeat("a", 64) + `" must be 1 to 63 characters of [a-z0-9-], starting and ending with [a-z0-9]`},
		{"63 chars", map[Capability]CapabilityClass{Capability(strings.Repeat("a", 63)): {}}, ""},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			c := Defaults()
			c.Capabilities = x.caps
			checkErr(t, c.ValidateCapabilities(), x.want)
		})
	}
}

// TestFixtureClassifiesItsCapabilities: Hollingsworth's routing file
// sets the capabilities map, valid, and every project's runs resolve.
func TestFixtureClassifiesItsCapabilities(t *testing.T) {
	c := Defaults()
	if writing, known := c.Writes("image-build-run"); !writing || !known {
		t.Errorf("Writes(image-build-run) = %v, %v; want true, true", writing, known)
	}
	if err := c.ValidateCapabilities(); err != nil {
		t.Fatal(err)
	}
	for _, p := range c.Projects {
		if _, err := c.Resolve(Request{Project: p.Name, Variant: defaultVariant, Mode: ModeImplement}); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
}

// TestNoCapabilitiesMapClassifiesOnlyTheBuiltins: a routing file without
// the capabilities map classifies no installation capability, so a
// profile granting one is refused as unknown-capability, while the
// built-in capabilities keep their class.
func TestNoCapabilitiesMapClassifiesOnlyTheBuiltins(t *testing.T) {
	c := Defaults()
	c.Capabilities = nil
	checkErr(t, c.ValidateCapabilities(), "")
	if writing, known := c.Writes("github-write"); writing || known {
		t.Errorf("Writes(github-write) = %v, %v; want false, false", writing, known)
	}
	if writing, known := c.Writes(ClusterWrite); !writing || !known {
		t.Errorf("Writes(cluster-write) = %v, %v; want true, true", writing, known)
	}
	_, err := c.Resolve(Request{Project: triageProject, Variant: defaultVariant, Mode: ModeImplement})
	checkErr(t, err, `unknown-capability: profile "`+ProfileImageBuild+`" grants unclassified github-write`)
}

package profile

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"
)

// Legacy runner images and credentials (values-hollingsworth.yaml at
// LegacyVersion), written out so the test pins them rather than reading
// them from the fixture.
const (
	legacyClaudeImage   = "ericsperano/kelos-claude-code:0.64.0-20261120-031945-6f37b61"
	legacyCodexImage    = "ericsperano/kelos-codex:0.64.0-20261120-031945-6f37b61"
	legacyOpenCodeImage = "ericsperano/kelos-opencode:0.64.0-20261120-031945-6f37b61"
)

// legacyRunner is what a variant resolves to: agent, model, effort, and
// the image and credentials that select its container.
type legacyRunner struct {
	agent, model, effort, image, credType, credSecret string
}

// TestDefaultsPreserveLegacyVariants pins each variant to the agent,
// model, effort, image and credentials values-hollingsworth.yaml gives it
// at LegacyVersion.
func TestDefaultsPreserveLegacyVariants(t *testing.T) {
	claude := func(model string) legacyRunner {
		return legacyRunner{"claude-code", model, "medium", legacyClaudeImage, "oauth", "claude-oauth"}
	}
	codex := func(model string) legacyRunner {
		return legacyRunner{"codex", model, "medium", legacyCodexImage, "oauth", "codex-oauth"}
	}
	opencode := func(model string) legacyRunner {
		return legacyRunner{"opencode", model, "", legacyOpenCodeImage, "none", ""}
	}
	want := map[string]legacyRunner{
		"claude-opus": claude("claude-opus-5-5[1m]"), "claude-sonnet": claude("claude-sonnet-5"),
		"claude-fable": claude("claude-fable-5-1"), "claude-haiku": claude("claude-haiku-5"),
		"gpt-sol": codex("gpt-5.6-sol"), "gpt-astra": codex("gpt-6-astra"),
		"deepseek": opencode("deepseek/deepseek-v4-pro"), "qwen-coder": opencode("llamacpp/qwen3-coder"),
	}
	c := Defaults()
	if c.DefaultVariant != "claude-opus" || len(c.Variants) != len(want) {
		t.Fatalf("default %q, %d variants", c.DefaultVariant, len(c.Variants))
	}
	for name, w := range want {
		got, err := c.Resolve(Request{Project: "vigie", Variant: name, Mode: ModeImplement})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		g := legacyRunner{got.Agent, got.Model, got.Effort, got.Image, got.CredentialType, got.CredentialSecret}
		if g != w {
			t.Errorf("%s: %+v, want %+v", name, g, w)
		}
	}
}

func TestDefaultsProjects(t *testing.T) {
	c := Defaults()
	const legacyProjects = 20
	if len(c.Projects) != legacyProjects {
		t.Errorf("%d projects, want %d", len(c.Projects), legacyProjects)
	}
	cases := map[string]string{"sperano/cocovm": "cocovm", "sperano/hollingsworth": "hollingsworth", "sperano/BRIQ": "briq"}
	for repo, want := range cases {
		if p, ok := c.PRProject(repo); !ok || p.Workspace != want {
			t.Errorf("PRProject(%s) = %+v", repo, p)
		}
	}
	if p, ok := c.Project(48); !ok || p.Name != "portal" || p.Title != "Portal" || p.Workspace != "hollingsworth" {
		t.Errorf("Project(48) = %+v", p)
	}
	if p, ok := c.Project(141); !ok || p.Name != "cocovm-3d" || p.Title != "CoCoVM 3D" {
		t.Errorf("Project(141) = %+v", p)
	}
	if _, ok := c.Project(85); ok {
		t.Error("project 85 has no spawner")
	}
}

func TestResolveServiceAccountsByProjectAndMode(t *testing.T) {
	c := Defaults()
	cases := []struct {
		project string
		mode    Mode
		sa      string
		ws      string
		ro      bool
	}{
		{"hollingsworth", ModeImplement, "image-build-submitter", "hollingsworth", false},
		{"portal", ModeFollowUp, "image-build-submitter", "hollingsworth", false},
		{"vigie", ModeFollowUp, "", "vigie", false},
		{"vigie", ModeReview, "pr-review", "vigie", false},
		{"puckdb", ModeReview, "pr-review", "puckdb", false},
		{"solitaire", ModeImplement, "", "solitaire", false},
	}
	for _, x := range cases {
		got, err := c.Resolve(Request{Project: x.project, Variant: "claude-opus", Mode: x.mode})
		if err != nil {
			t.Errorf("%s/%s: %v", x.project, x.mode, err)
			continue
		}
		if got.ServiceAccount != x.sa || got.Workspace != x.ws || got.ReadOnly != x.ro || got.ConfigVersion != LegacyVersion {
			t.Errorf("%s/%s: %+v", x.project, x.mode, got)
		}
	}
	profiles := map[string]string{}
	for _, x := range []struct {
		project string
		mode    Mode
	}{{"puckdb", ModeReview}, {"solitaire", ModeImplement}, {"solitaire", ModeFollowUp}, {"vigie", ModeFollowUp}} {
		got, err := c.Resolve(Request{Project: x.project, Variant: "claude-opus", Mode: x.mode})
		if err != nil {
			t.Fatalf("%s/%s: %v", x.project, x.mode, err)
		}
		profiles[x.project+"/"+string(x.mode)] = got.Profile
	}
	wantProfiles := map[string]string{"puckdb/review": ProfilePuckDBReview, "solitaire/implement": ProfileMactest,
		"solitaire/followup": ProfileMactest, "vigie/followup": ProfileDefault}
	if !maps.Equal(profiles, wantProfiles) {
		t.Errorf("profiles %v, want %v", profiles, wantProfiles)
	}
}

// TestResolveCapabilities pins the capability sets of Hollingsworth's
// Gordon 02 admission table.
func TestResolveCapabilities(t *testing.T) {
	c := Defaults()
	cases := []struct {
		project string
		mode    Mode
		want    []Capability
	}{
		{"puckdb", ModeImplement, []Capability{"github-write", "github-readonly", "image-build-submit", "cluster-read", "postgres-test", "puckdb-prod-readonly"}},
		{"puckdb", ModeReview, []Capability{"github-write", "github-readonly", "postgres-test", "puckdb-prod-readonly"}},
		{"vigie", ModeImplement, []Capability{"github-write", "github-readonly"}},
		{"vigie", ModeReview, []Capability{"github-write", "github-readonly"}},
		{"solitaire", ModeImplement, []Capability{"github-write", "github-readonly", "mactest"}},
	}
	for _, x := range cases {
		got, err := c.Resolve(Request{Project: x.project, Variant: "claude-opus", Mode: x.mode})
		if err != nil || !slices.Equal(got.Capabilities, x.want) {
			t.Errorf("%s/%s capabilities %v (%v), want %v", x.project, x.mode, got.Capabilities, err, x.want)
		}
	}
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestResolveRefusals(t *testing.T) {
	c := Defaults()
	c.ReviewProfile = ""
	c.Variants["broken"] = Variant{Runner: "missing"}
	c.Profiles["leaky"] = Profile{ReadOnly: true, Capabilities: []Capability{"github-readonly", "image-build-submit"}}
	c.Profiles["unclassified"] = Profile{ReadOnly: true, Capabilities: []Capability{"github-readonly", "vault-admin"}}
	c.Profiles["no-write"] = Profile{Capabilities: []Capability{"github-readonly", "cluster-read"}}
	c.Profiles["read-only"] = Profile{ReadOnly: true, Capabilities: []Capability{"github-readonly"}}
	c.Projects = append(c.Projects, Project{Name: "odd", Workspace: "odd",
		Profiles: map[Mode]string{ModeImplement: ProfileDefault},
		Allowed:  map[Mode][]string{ModeImplement: {"leaky", "ghost", "read-only", "no-write", "unclassified"}}})
	cases := map[string]struct {
		req  Request
		want string
	}{
		"unknown project":   {Request{Project: "nope", Variant: "claude-opus", Mode: ModeImplement}, CodeUnknownProject},
		"unknown variant":   {Request{Project: "vigie", Variant: "gpt-9", Mode: ModeImplement}, CodeUnknownVariant},
		"unknown mode":      {Request{Project: "vigie", Variant: "claude-opus", Mode: "admin"}, CodeUnknownMode},
		"discuss mode":      {Request{Project: "vigie", Variant: "claude-opus", Mode: "discuss"}, CodeUnknownMode},
		"answer mode":       {Request{Project: "vigie", Variant: "claude-opus", Mode: "answer"}, CodeUnknownMode},
		"no runner":         {Request{Project: "vigie", Variant: "broken", Mode: ModeImplement}, CodeIncompleteVariant},
		"bad effort":        {Request{Project: "vigie", Variant: "claude-opus", Mode: ModeImplement, Effort: "turbo"}, CodeUnsupportedEffort},
		"opencode effort":   {Request{Project: "vigie", Variant: "deepseek", Mode: ModeImplement, Effort: "high"}, CodeUnsupportedEffort},
		"codex max":         {Request{Project: "vigie", Variant: "gpt-sol", Mode: ModeImplement, Effort: "max"}, CodeUnsupportedEffort},
		"payload profile":   {Request{Project: "vigie", Variant: "claude-opus", Mode: ModeImplement, Profile: ProfilePuckDB}, CodeProfileNotAllowed},
		"write read-only":   {Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement, Profile: "read-only"}, CodeReadOnlyViolation},
		"write no grant":    {Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement, Profile: "no-write"}, CodeReadOnlyViolation},
		"leaky read-only":   {Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement, Profile: "leaky"}, CodeConflictingProfile},
		"unknown grant":     {Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement, Profile: "unclassified"}, CodeUnknownCapability},
		"ghost profile":     {Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement, Profile: "ghost"}, CodeUnknownProfile},
		"no review profile": {Request{Project: "odd", Variant: "claude-opus", Mode: ModeReview}, CodeNoProfileForMode},
	}
	for name, x := range cases {
		_, err := c.Resolve(x.req)
		if got := code(err); got != x.want {
			t.Errorf("%s: code %q (%v), want %q", name, got, err, x.want)
		}
	}
}

func TestResolveEffortOverrideAndAllowedProfile(t *testing.T) {
	c := Defaults()
	got, err := c.Resolve(Request{Project: "vigie", Variant: "claude-opus", Mode: ModeImplement, Effort: "high"})
	if err != nil || got.Effort != "high" {
		t.Errorf("effort override: %+v %v", got, err)
	}
	for i := range c.Projects {
		if c.Projects[i].Name == "vigie" {
			c.Projects[i].Allowed = map[Mode][]string{ModeImplement: {ProfileImageBuild}}
		}
	}
	got, err = c.Resolve(Request{Project: "vigie", Variant: "claude-opus", Mode: ModeImplement, Profile: ProfileImageBuild})
	if err != nil || got.Profile != ProfileImageBuild || got.ServiceAccount != "image-build-submitter" {
		t.Errorf("allowed profile: %+v %v", got, err)
	}
	if (&Error{Code: "c", Detail: "d"}).Error() != "c: d" {
		t.Error("Error format")
	}
}

func TestCapabilityWrites(t *testing.T) {
	cases := map[Capability][2]bool{
		"github-write": {true, true}, "image-build-submit": {true, true},
		"github-readonly": {false, true}, "cluster-read": {false, true}, "postgres-test": {false, true}, PostMergeStep: {true, true},
		"puckdb-prod-readonly": {false, true}, "mactest": {false, true}, ClusterWrite: {true, true}, AWSApply: {true, true}, AnsibleApply: {true, true}, "namespace-read": {false, true}, "vault-admin": {false, false},
	}
	cfg := Defaults()
	for c, want := range cases {
		if writing, known := cfg.Writes(c); writing != want[0] || known != want[1] {
			t.Errorf("%s: writes %v known %v, want %v %v", c, writing, known, want[0], want[1])
		}
	}
}

func TestProjectsDoNotShareProfileMaps(t *testing.T) {
	c := Defaults()
	vigie, _ := c.projectByName("vigie")
	vigie.Profiles[ModeImplement] = ProfilePuckDB
	sillage, _ := c.projectByName("sillage")
	if got := sillage.Profiles[ModeImplement]; got != ProfileDefault {
		t.Errorf("sillage implement profile %q after editing vigie's, want %q", got, ProfileDefault)
	}
	again, _ := Defaults().projectByName("vigie")
	if got := again.Profiles[ModeImplement]; got != ProfileDefault {
		t.Errorf("a later Defaults() vigie implement profile %q, want %q", got, ProfileDefault)
	}
}

func TestWorkspaceProjectAndBase(t *testing.T) {
	c := Defaults()
	p, ok := c.WorkspaceProject("sperano/cocovm", "cocovm-3d")
	if !ok || p.Name != "cocovm-3d" || p.Base() != "feature/3d" {
		t.Errorf("cocovm-3d: %+v, %v, base %q", p, ok, p.Base())
	}
	// A shared Workspace's first project is its conflicts' project.
	if p, ok := c.WorkspaceProject("sperano/hollingsworth", "hollingsworth"); !ok || p.Name != "hollingsworth" || p.Base() != DefaultBaseRef {
		t.Errorf("hollingsworth: %+v, %v", p, ok)
	}
	for _, miss := range [][2]string{{"sperano/cocovm", "vigie"}, {"sperano/vigie", "cocovm"}, {"", ""}} {
		if p, ok := c.WorkspaceProject(miss[0], miss[1]); ok {
			t.Errorf("%v: %+v", miss, p)
		}
	}
}

func TestProjectNamed(t *testing.T) {
	c := Defaults()
	want, ok := c.Project(c.Projects[0].ID)
	if !ok {
		t.Fatal("no first project")
	}
	if p, ok := c.ProjectNamed(want.Name); !ok || p.ID != want.ID {
		t.Errorf("ProjectNamed(%q) = %+v, %v; want %+v", want.Name, p, ok, want)
	}
	for _, miss := range []string{"", "no-such-project"} {
		if p, ok := c.ProjectNamed(miss); ok {
			t.Errorf("ProjectNamed(%q) = %+v, want none", miss, p)
		}
	}
}

// TestDefaultsHaveNoDiscussProfiles: the removed discuss (plan) mode's
// profiles are gone from the defaults, and no project maps a mode to
// one; only triage is a read-only mode.
func TestDefaultsHaveNoDiscussProfiles(t *testing.T) {
	c := Defaults()
	for _, name := range []string{"discuss", "discuss-default", "puckdb-discuss", "mactest-discuss"} {
		if _, ok := c.Profiles[name]; ok {
			t.Errorf("profile %q is still a default", name)
		}
	}
	for _, p := range c.Projects {
		if name, ok := p.Profiles["discuss"]; ok {
			t.Errorf("project %s maps discuss to %q", p.Name, name)
		}
	}
	if !slices.Equal(readOnlyModes, []Mode{ModeTriage, ModePlan}) {
		t.Errorf("read-only modes %v, want [triage plan]", readOnlyModes)
	}
	if slices.Contains(modes, "discuss") || slices.Contains(modes, "answer") {
		t.Errorf("modes %v still name discuss or answer", modes)
	}
}

// TestDecodedDiscussKeysAreIgnored: a routing file written for the
// removed mode (a discuss profile, a project's discuss mode entry, the
// policy's discuss_label) still decodes, the label landing in the
// removed field, and its implement run resolves as before.
func TestDecodedDiscussKeysAreIgnored(t *testing.T) {
	raw := `{"profiles": {"discuss": {"read_only": true, "capabilities": ["github-read-only"]}},
		"projects": [{"name": "odd", "workspace": "odd", "repository": "o/odd",
			"profiles": {"implement": "default", "discuss": "discuss"}}],
		"policy": {"discuss_label": "discuss"}}`
	var c Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	if c.Policy.RemovedDiscussLabel != "discuss" {
		t.Errorf("removed discuss_label %q, want \"discuss\"", c.Policy.RemovedDiscussLabel)
	}
	if _, ok := c.Projects[0].Profiles["discuss"]; !ok {
		t.Fatalf("the project's discuss entry was not decoded: %v", c.Projects[0].Profiles)
	}
	d := Defaults()
	d.Profiles["discuss"] = c.Profiles["discuss"]
	d.Projects = append(d.Projects, c.Projects[0])
	got, err := d.Resolve(Request{Project: "odd", Variant: "claude-opus", Mode: ModeImplement})
	if err != nil || got.Profile != ProfileDefault || got.ReadOnly {
		t.Errorf("implement in odd: %+v, %v; want profile default, writing", got, err)
	}
	if _, err := d.Resolve(Request{Project: "odd", Variant: "claude-opus", Mode: "discuss"}); code(err) != CodeUnknownMode {
		t.Errorf("discuss in odd: %v, want %s", err, CodeUnknownMode)
	}
}

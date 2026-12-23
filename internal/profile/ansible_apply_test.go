package profile

import (
	"slices"
	"strings"
	"testing"
)

// The ansible-apply mode of values-hollingsworth.yaml (ansibleApply),
// written out.
const (
	ansibleApplyProfile        = "ansible-apply-operator"
	ansibleApplyServiceAccount = "kelos-ansible-apply"
)

// allModesConfig is bothConfig with the ansible-apply mode on for
// hollingsworth too: all three ops targets on at once.
func allModesConfig() Config {
	c := bothConfig()
	c.AnsibleApplyProfile = ansibleApplyProfile
	c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount,
		Capabilities: []Capability{"github-write", "github-readonly", AnsibleApply}}
	c.Policy.AnsibleApplyProjects = []string{opsProject}
	return c
}

func TestOpsModeCoversAnsibleApply(t *testing.T) {
	c := allModesConfig()
	om, ok := c.OpsMode(ModeAnsibleApply)
	if !ok || !om.Covers(opsProject) || om.Covers("vigie") {
		t.Fatalf("ansible-apply covers by project: %+v %v", om, ok)
	}
	c.Policy.AnsibleApplyProjects = nil
	if om, _ := c.OpsMode(ModeAnsibleApply); om.Covers(opsProject) {
		t.Fatal("ansible-apply: a target without projects covers a project")
	}
}

func TestResolveAnsibleApply(t *testing.T) {
	got, err := allModesConfig().Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeAnsibleApply})
	if err != nil {
		t.Fatal(err)
	}
	want := []Capability{"github-write", "github-readonly", AnsibleApply}
	if got.Mode != ModeAnsibleApply || got.Profile != ansibleApplyProfile || got.ServiceAccount != ansibleApplyServiceAccount ||
		got.Workspace != opsProject || got.ReadOnly || !slices.Equal(got.Capabilities, want) {
		t.Fatalf("ansible-apply resolved %+v", got)
	}
}

func TestResolveAnsibleApplyRefusals(t *testing.T) {
	c := allModesConfig()
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", AnsibleApply}}
	for i := range c.Projects {
		if c.Projects[i].Name == opsProject {
			c.Projects[i].Allowed = map[Mode][]string{ModeImplement: {ansibleApplyProfile, "rogue"}, ModeOps: {ansibleApplyProfile}}
		}
	}
	req := func(mode Mode, project, prof string) Request {
		return Request{Project: project, Variant: "claude-opus", Mode: mode, Profile: prof}
	}
	cases := map[string]struct {
		c    Config
		req  Request
		want string
	}{
		"ansible-apply off":         {bothConfig(), req(ModeAnsibleApply, opsProject, ""), CodeAnsibleApplyOff},
		"project uncovered":         {c, req(ModeAnsibleApply, "vigie", ""), CodeAnsibleApplyOff},
		"ansible-apply override":    {c, req(ModeAnsibleApply, opsProject, opsProfile), CodeProfileNotAllowed},
		"its profile for implement": {c, req(ModeImplement, opsProject, ansibleApplyProfile), CodeAnsibleApplyOnly},
		"its profile for ops":       {c, req(ModeOps, opsProject, ansibleApplyProfile), CodeProfileNotAllowed},
		"ansible apply elsewhere":   {c, req(ModeImplement, opsProject, "rogue"), CodeAnsibleApplyOnly},
	}
	for name, x := range cases {
		_, err := x.c.Resolve(x.req)
		if got := code(err); got != x.want {
			t.Errorf("%s: code %q (%v), want %q", name, got, err, x.want)
		}
	}
}

// TestCheckExclusiveRefusesOtherModesAnsibleApply: the ansible-apply
// capability is refused to every other mode, the other label modes
// included.
func TestCheckExclusiveRefusesOtherModesAnsibleApply(t *testing.T) {
	c := allModesConfig()
	p := Profile{Capabilities: []Capability{"github-write", AnsibleApply}}
	for _, m := range []Mode{ModeImplement, ModeFollowUp, ModeOps, ModeAWSApply} {
		if got := code(c.checkExclusive("p", p, m)); got != CodeAnsibleApplyOnly {
			t.Errorf("%s: code %q, want %q", m, got, CodeAnsibleApplyOnly)
		}
	}
	if err := c.checkExclusive("p", p, ModeAnsibleApply); err != nil {
		t.Fatalf("ansible-apply: %v", err)
	}
}

func TestValidateAnsibleApply(t *testing.T) {
	if err := allModesConfig().ValidateOpsModes(); err != nil {
		t.Fatalf("all three modes on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"unknown project": {func(c *Config) { c.Policy.AnsibleApplyProjects = []string{"nope"} },
			`policy ansible_apply_projects: "nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.AnsibleApplyProfile = "" }, "ansible_apply_profile is required with policy ansible_apply_projects"},
		"unknown profile": {func(c *Config) { c.AnsibleApplyProfile = "ghost" }, `ansible_apply_profile "ghost" is not a profile`},
		"the ops profile": {func(c *Config) { c.AnsibleApplyProfile = opsProfile }, `ansible_apply_profile "cluster-operator" is already ops_profile`},
		"the aws-apply profile": {func(c *Config) { c.AnsibleApplyProfile = awsApplyProfile },
			`ansible_apply_profile "aws-apply-operator" is already aws_apply_profile`},
		"read-only": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, ReadOnly: true, Capabilities: []Capability{AnsibleApply}}
		}, `ansible_apply_profile "ansible-apply-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{Capabilities: []Capability{"github-write", AnsibleApply}}
		}, `ansible_apply_profile "ansible-apply-operator" names no service_account`},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `profile "twin" shares ansible_apply_profile "ansible-apply-operator"'s service_account "kelos-ansible-apply"`},
		"ops account": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{"github-write", AnsibleApply}}
		}, `profile "ansible-apply-operator" shares ops_profile "cluster-operator"'s service_account`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = ansibleApplyProfile },
			`implement profile "ansible-apply-operator" is the ansible-apply profile`},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {ansibleApplyProfile}}
		}, `followup allows the ansible-apply profile "ansible-apply-operator"`},
		"ansible apply elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", AnsibleApply}}
		}, `profile "rogue" grants ansible-apply but is not ansible_apply_profile`},
		"cluster write in its profile": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{"github-write", AnsibleApply, ClusterWrite}}
		}, `profile "ansible-apply-operator" grants cluster-write but is not ops_profile`},
		"ansible apply with the mode off": {func(c *Config) { c.Policy.AnsibleApplyProjects, c.AnsibleApplyProfile = nil, "" },
			`profile "ansible-apply-operator" grants ansible-apply but is not ansible_apply_profile`},
		"no ansible apply": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `ansible_apply_profile "ansible-apply-operator" does not grant ansible-apply`},
		"the review profile": {func(c *Config) { c.AnsibleApplyProfile = c.ReviewProfile }, `ansible_apply_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.AnsibleApplyProjects, c.AnsibleApplyProfile = nil, c.ReviewProfile },
			`ansible_apply_profile "review" is review_profile`},
		"off, the ops profile": {func(c *Config) { c.Policy.AnsibleApplyProjects, c.AnsibleApplyProfile = nil, opsProfile },
			`ansible_apply_profile "cluster-operator" is already ops_profile`},
		"off, with ops off, the ops profile": {func(c *Config) {
			c.Policy.OpsProjects, c.Policy.AnsibleApplyProjects, c.AnsibleApplyProfile = nil, nil, opsProfile
		}, `ansible_apply_profile "cluster-operator" is already ops_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.AnsibleApplyProjects, c.AnsibleApplyProfile = nil, ProfileDefault },
			`implement profile "default" is the ansible-apply profile`},
	}
	for name, x := range cases {
		c := allModesConfig()
		x.edit(&c)
		err := c.ValidateOpsModes()
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", name, err, x.want)
		}
	}
	// Off, with no profile granting ansible-apply, the mode is valid.
	off := bothConfig()
	if err := off.ValidateOpsModes(); err != nil {
		t.Fatalf("ansible-apply off: %v", err)
	}
	// Off, with its own profile still set and reserved, the mode is valid.
	reserved := allModesConfig()
	reserved.Policy.AnsibleApplyProjects = nil
	if err := reserved.ValidateOpsModes(); err != nil {
		t.Fatalf("ansible-apply off, profile set: %v", err)
	}
}

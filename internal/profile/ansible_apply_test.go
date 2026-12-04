package profile

import (
	"slices"
	"strings"
	"testing"
)

// The ansible-apply mode of values-hollingsworth.yaml (ansibleApply),
// written out.
const (
	ansibleApplyLabel          = "ansible-apply"
	ansibleApplyProfile        = "ansible-apply-operator"
	ansibleApplyServiceAccount = "kelos-ansible-apply"
)

// allModesConfig is bothConfig with the ansible-apply mode on for
// hollingsworth too: all three label modes on at once.
func allModesConfig() Config {
	c := bothConfig()
	c.AnsibleApplyProfile = ansibleApplyProfile
	c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount,
		Capabilities: []Capability{GitHubWrite, GitHubReadOnly, AnsibleApply}}
	c.Policy.AnsibleApplyLabel, c.Policy.AnsibleApplyOwner, c.Policy.AnsibleApplyProjects = ansibleApplyLabel, opsOwner, []string{opsProject}
	return c
}

func TestLabelModeCoversAnsibleApply(t *testing.T) {
	c := allModesConfig()
	lm, ok := c.LabelMode(ModeAnsibleApply)
	if !ok || !lm.Covers(opsProject) || lm.Covers("vigie") {
		t.Fatalf("ansible-apply covers by project: %+v %v", lm, ok)
	}
	c.Policy.AnsibleApplyLabel = ""
	if lm, _ := c.LabelMode(ModeAnsibleApply); lm.Covers(opsProject) {
		t.Fatal("ansible-apply: an empty label covers a project")
	}
}

func TestResolveAnsibleApply(t *testing.T) {
	got, err := allModesConfig().Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeAnsibleApply})
	if err != nil {
		t.Fatal(err)
	}
	want := []Capability{GitHubWrite, GitHubReadOnly, AnsibleApply}
	if got.Mode != ModeAnsibleApply || got.Profile != ansibleApplyProfile || got.ServiceAccount != ansibleApplyServiceAccount ||
		got.Workspace != opsProject || got.ReadOnly || !slices.Equal(got.Capabilities, want) {
		t.Fatalf("ansible-apply resolved %+v", got)
	}
}

func TestResolveAnsibleApplyRefusals(t *testing.T) {
	c := allModesConfig()
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, AnsibleApply}}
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
	p := Profile{Capabilities: []Capability{GitHubWrite, AnsibleApply}}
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
	if err := allModesConfig().ValidateLabelModes(); err != nil {
		t.Fatalf("all three modes on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"no owner": {func(c *Config) { c.Policy.AnsibleApplyOwner = "" },
			"policy ansible_apply_owner is required with ansible_apply_label: only the owner's events start an ansible-apply run"},
		"discuss label": {func(c *Config) { c.Policy.AnsibleApplyLabel = c.Policy.DiscussLabel },
			`policy ansible_apply_label "discuss" is already policy discuss_label`},
		"queued label": {func(c *Config) { c.Policy.QueuedLabel = ansibleApplyLabel },
			`policy ansible_apply_label "ansible-apply" is already policy queued_label`},
		"the ops label": {func(c *Config) { c.Policy.AnsibleApplyLabel = opsLabel },
			`policy ansible_apply_label "ops" is already policy ops_label`},
		"the aws-apply label": {func(c *Config) { c.Policy.AnsibleApplyLabel = awsApplyLabel },
			`policy ansible_apply_label "aws-apply" is already policy aws_apply_label`},
		"unknown project": {func(c *Config) { c.Policy.AnsibleApplyProjects = []string{"nope"} },
			`policy ansible_apply_projects: "nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.AnsibleApplyProfile = "" }, "ansible_apply_profile is required with policy ansible_apply_label"},
		"unknown profile": {func(c *Config) { c.AnsibleApplyProfile = "ghost" }, `ansible_apply_profile "ghost" is not a profile`},
		"the ops profile": {func(c *Config) { c.AnsibleApplyProfile = opsProfile }, `ansible_apply_profile "cluster-operator" is already ops_profile`},
		"the aws-apply profile": {func(c *Config) { c.AnsibleApplyProfile = awsApplyProfile },
			`ansible_apply_profile "aws-apply-operator" is already aws_apply_profile`},
		"read-only": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, ReadOnly: true, Capabilities: []Capability{AnsibleApply}}
		}, `ansible_apply_profile "ansible-apply-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{Capabilities: []Capability{GitHubWrite, AnsibleApply}}
		}, `ansible_apply_profile "ansible-apply-operator" names no service_account`},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `profile "twin" shares ansible_apply_profile "ansible-apply-operator"'s service_account "kelos-ansible-apply"`},
		"ops account": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{GitHubWrite, AnsibleApply}}
		}, `profile "ansible-apply-operator" shares ops_profile "cluster-operator"'s service_account`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = ansibleApplyProfile },
			`implement profile "ansible-apply-operator" is the ansible-apply profile`},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {ansibleApplyProfile}}
		}, `followup allows the ansible-apply profile "ansible-apply-operator"`},
		"ansible apply elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, AnsibleApply}}
		}, `profile "rogue" grants ansible-apply but is not ansible_apply_profile`},
		"cluster write in its profile": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{GitHubWrite, AnsibleApply, ClusterWrite}}
		}, `profile "ansible-apply-operator" grants cluster-write but is not ops_profile`},
		"ansible apply with the mode off": {func(c *Config) { c.Policy.AnsibleApplyLabel, c.AnsibleApplyProfile = "", "" },
			`profile "ansible-apply-operator" grants ansible-apply but is not ansible_apply_profile`},
		"no projects": {func(c *Config) { c.Policy.AnsibleApplyProjects = nil },
			"policy ansible_apply_projects is required with ansible_apply_label: the mode covers no project"},
		"no ansible apply": {func(c *Config) {
			c.Profiles[ansibleApplyProfile] = Profile{ServiceAccount: ansibleApplyServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `ansible_apply_profile "ansible-apply-operator" does not grant ansible-apply`},
		"the review profile": {func(c *Config) { c.AnsibleApplyProfile = c.ReviewProfile }, `ansible_apply_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.AnsibleApplyLabel, c.AnsibleApplyProfile = "", c.ReviewProfile },
			`ansible_apply_profile "review" is review_profile`},
		"off, the ops profile": {func(c *Config) { c.Policy.AnsibleApplyLabel, c.AnsibleApplyProfile = "", opsProfile },
			`ansible_apply_profile "cluster-operator" is already ops_profile`},
		"off, with ops off, the ops profile": {func(c *Config) {
			c.Policy.OpsLabel, c.Policy.AnsibleApplyLabel, c.AnsibleApplyProfile = "", "", opsProfile
		}, `ansible_apply_profile "cluster-operator" is already ops_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.AnsibleApplyLabel, c.AnsibleApplyProfile = "", ProfileDefault },
			`implement profile "default" is the ansible-apply profile`},
	}
	for name, x := range cases {
		c := allModesConfig()
		x.edit(&c)
		err := c.ValidateLabelModes()
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", name, err, x.want)
		}
	}
	// Off, with no profile granting ansible-apply, the mode is valid.
	off := bothConfig()
	off.Policy.AnsibleApplyOwner = opsOwner
	if err := off.ValidateLabelModes(); err != nil {
		t.Fatalf("ansible-apply off: %v", err)
	}
	// Off, with its own profile still set and reserved, the mode is valid.
	reserved := allModesConfig()
	reserved.Policy.AnsibleApplyLabel = ""
	if err := reserved.ValidateLabelModes(); err != nil {
		t.Fatalf("ansible-apply off, profile set: %v", err)
	}
}

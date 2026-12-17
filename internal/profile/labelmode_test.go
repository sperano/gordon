package profile

import (
	"slices"
	"strings"
	"testing"
)

// The ops mode of values-hollingsworth.yaml (clusterOperator and
// executionProfiles.system.ops), written out.
const (
	opsLabel          = "ops"
	opsOwner          = "eric"
	opsProfile        = "cluster-operator"
	opsServiceAccount = "kelos-cluster-operator"
	opsProject        = "hollingsworth"
)

// opsConfig is Defaults with the ops mode on for hollingsworth.
func opsConfig() Config {
	c := Defaults()
	c.OpsProfile = opsProfile
	c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount,
		Capabilities: []Capability{GitHubWrite, GitHubReadOnly, ClusterRead, ClusterWrite}}
	c.Policy.OpsLabel, c.Policy.OpsOwner, c.Policy.OpsProjects = opsLabel, opsOwner, []string{opsProject}
	return c
}

func TestResolveOps(t *testing.T) {
	got, err := opsConfig().Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeOps})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeOps || got.Profile != opsProfile || got.ServiceAccount != opsServiceAccount ||
		got.Workspace != opsProject || got.ReadOnly || !slices.Contains(got.Capabilities, ClusterWrite) {
		t.Fatalf("ops resolved %+v", got)
	}
}

func TestResolveOpsRefusals(t *testing.T) {
	c := opsConfig()
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, ClusterWrite}}
	for i := range c.Projects {
		if c.Projects[i].Name == opsProject {
			c.Projects[i].Profiles[ModeOps] = ProfileDefault
			c.Projects[i].Allowed = map[Mode][]string{ModeOps: {ProfileDefault}, ModeImplement: {opsProfile, "rogue"}}
		}
	}
	off := Defaults()
	cases := map[string]struct {
		c    Config
		req  Request
		want string
	}{
		"ops off":                   {off, Request{Project: opsProject, Variant: "claude-opus", Mode: ModeOps}, CodeOpsOff},
		"project uncovered":         {c, Request{Project: "vigie", Variant: "claude-opus", Mode: ModeOps}, CodeOpsOff},
		"ops override":              {c, Request{Project: opsProject, Variant: "claude-opus", Mode: ModeOps, Profile: ProfileDefault}, CodeProfileNotAllowed},
		"ops profile for implement": {c, Request{Project: opsProject, Variant: "claude-opus", Mode: ModeImplement, Profile: opsProfile}, CodeOpsOnly},
		"cluster write elsewhere":   {c, Request{Project: opsProject, Variant: "claude-opus", Mode: ModeImplement, Profile: "rogue"}, CodeOpsOnly},
	}
	for name, x := range cases {
		_, err := x.c.Resolve(x.req)
		if got := code(err); got != x.want {
			t.Errorf("%s: code %q (%v), want %q", name, got, err, x.want)
		}
	}
	// The project's own ops entry is ignored: the ops profile is the
	// configuration's.
	if got, err := c.Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeOps}); err != nil || got.Profile != opsProfile {
		t.Fatalf("ops with a project entry: %+v %v", got, err)
	}
}

func TestLabelModeCovers(t *testing.T) {
	c := bothConfig()
	for _, m := range []Mode{ModeOps, ModeAWSApply} {
		lm, ok := c.LabelMode(m)
		if !ok || !lm.Covers(opsProject) || lm.Covers("vigie") {
			t.Fatalf("%s covers by project: %+v %v", m, lm, ok)
		}
	}
	c.Policy.OpsLabel, c.Policy.AWSApplyLabel = "", ""
	for _, m := range []Mode{ModeOps, ModeAWSApply} {
		if lm, _ := c.LabelMode(m); lm.Covers(opsProject) {
			t.Fatalf("%s: an empty label covers a project", m)
		}
	}
	if _, ok := c.LabelMode(ModeImplement); ok {
		t.Fatal("implement is a label mode")
	}
}

func TestValidateLabelModes(t *testing.T) {
	if err := Defaults().ValidateLabelModes(); err != nil {
		t.Fatalf("defaults (ops off): %v", err)
	}
	if err := opsConfig().ValidateLabelModes(); err != nil {
		t.Fatalf("ops on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"no owner":        {func(c *Config) { c.Policy.OpsOwner = "" }, "ops_owner is required"},
		"no-agent label":  {func(c *Config) { c.Policy.OpsLabel = c.Policy.NoAgentLabel }, `"no-agent" is already policy no_agent_label`},
		"unknown project": {func(c *Config) { c.Policy.OpsProjects = []string{"nope"} }, `"nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.OpsProfile = "" }, "ops_profile is required"},
		"unknown profile": {func(c *Config) { c.OpsProfile = "ghost" }, `ops_profile "ghost" is not a profile`},
		"read-only profile": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, ReadOnly: true, Capabilities: []Capability{ClusterWrite}}
		}, `ops_profile "cluster-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{Capabilities: []Capability{GitHubWrite, ClusterWrite}}
		}, "names no service_account"},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `profile "twin" shares`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = opsProfile }, "implement profile"},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {opsProfile}}
		}, "followup allows the ops profile"},
		"cluster write elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, ClusterWrite}}
		}, `profile "rogue" grants cluster-write`},
		"cluster write with ops off": {func(c *Config) { c.Policy.OpsLabel, c.OpsProfile = "", "" }, "grants cluster-write"},
		"aws apply in the ops profile": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{GitHubWrite, ClusterWrite, AWSApply}}
		}, `profile "cluster-operator" grants aws-apply but is not aws_apply_profile`},
		"no projects": {func(c *Config) { c.Policy.OpsProjects = nil },
			"policy ops_projects is required with ops_label: the mode covers no project"},
		"no cluster write": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `ops_profile "cluster-operator" does not grant cluster-write`},
		"the review profile": {func(c *Config) { c.OpsProfile = c.ReviewProfile }, `ops_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.OpsLabel, c.OpsProfile = "", c.ReviewProfile },
			`ops_profile "review" is review_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.OpsLabel, c.OpsProfile = "", ProfileDefault },
			`implement profile "default" is the ops profile`},
	}
	for name, x := range cases {
		c := opsConfig()
		x.edit(&c)
		err := c.ValidateLabelModes()
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", name, err, x.want)
		}
	}
}

// TestNamespaceReadResolves: a namespaced reader's profile (writing or
// read-only) resolves.
func TestNamespaceReadResolves(t *testing.T) {
	c := Defaults()
	c.Profiles["reader"] = Profile{ServiceAccount: "kelos-read-vigie",
		Capabilities: []Capability{GitHubWrite, GitHubReadOnly, NamespaceRead}}
	c.Profiles["reader-triage"] = Profile{ServiceAccount: "kelos-read-vigie", ReadOnly: true,
		Capabilities: []Capability{GitHubReadOnly, NamespaceRead}}
	c.AlertTriage = &AlertTriage{Project: "vigie", Variant: "claude-opus", Profile: "reader-triage"}
	for i := range c.Projects {
		if c.Projects[i].Name == "vigie" {
			c.Projects[i].Profiles = map[Mode]string{ModeImplement: "reader"}
		}
	}
	for mode, want := range map[Mode]string{ModeImplement: "reader", ModeTriage: "reader-triage", ModeFollowUp: "reader"} {
		got, err := c.Resolve(Request{Project: "vigie", Variant: "claude-opus", Mode: mode})
		if err != nil || got.Profile != want || !slices.Contains(got.Capabilities, NamespaceRead) {
			t.Errorf("%s: %+v, %v", mode, got, err)
		}
	}
}

// The aws-apply mode of values-hollingsworth.yaml (awsApply), written out.
const (
	awsApplyLabel          = "aws-apply"
	awsApplyProfile        = "aws-apply-operator"
	awsApplyServiceAccount = "kelos-aws-apply"
)

// bothConfig is opsConfig with the aws-apply mode on for hollingsworth.
func bothConfig() Config {
	c := opsConfig()
	c.AWSApplyProfile = awsApplyProfile
	c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount,
		Capabilities: []Capability{GitHubWrite, GitHubReadOnly, AWSApply}}
	c.Policy.AWSApplyLabel, c.Policy.AWSApplyOwner, c.Policy.AWSApplyProjects = awsApplyLabel, opsOwner, []string{opsProject}
	return c
}

func TestResolveAWSApply(t *testing.T) {
	got, err := bothConfig().Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeAWSApply})
	if err != nil {
		t.Fatal(err)
	}
	want := []Capability{GitHubWrite, GitHubReadOnly, AWSApply}
	if got.Mode != ModeAWSApply || got.Profile != awsApplyProfile || got.ServiceAccount != awsApplyServiceAccount ||
		got.Workspace != opsProject || got.ReadOnly || !slices.Equal(got.Capabilities, want) {
		t.Fatalf("aws-apply resolved %+v", got)
	}
}

func TestResolveAWSApplyRefusals(t *testing.T) {
	c := bothConfig()
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, AWSApply}}
	for i := range c.Projects {
		if c.Projects[i].Name == opsProject {
			c.Projects[i].Allowed = map[Mode][]string{ModeImplement: {awsApplyProfile, "rogue"}, ModeOps: {awsApplyProfile}}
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
		"aws-apply off":             {opsConfig(), req(ModeAWSApply, opsProject, ""), CodeAWSApplyOff},
		"project uncovered":         {c, req(ModeAWSApply, "vigie", ""), CodeAWSApplyOff},
		"aws-apply override":        {c, req(ModeAWSApply, opsProject, opsProfile), CodeProfileNotAllowed},
		"its profile for implement": {c, req(ModeImplement, opsProject, awsApplyProfile), CodeAWSApplyOnly},
		"its profile for ops":       {c, req(ModeOps, opsProject, awsApplyProfile), CodeProfileNotAllowed},
		"aws apply elsewhere":       {c, req(ModeImplement, opsProject, "rogue"), CodeAWSApplyOnly},
	}
	for name, x := range cases {
		_, err := x.c.Resolve(x.req)
		if got := code(err); got != x.want {
			t.Errorf("%s: code %q (%v), want %q", name, got, err, x.want)
		}
	}
}

// TestCheckExclusiveRefusesOtherModes: a label mode's capability is
// refused to every other mode, the other label mode's included.
func TestCheckExclusiveRefusesOtherModes(t *testing.T) {
	c := bothConfig()
	p := Profile{Capabilities: []Capability{GitHubWrite, AWSApply}}
	for _, m := range []Mode{ModeImplement, ModeFollowUp, ModeOps} {
		if got := code(c.checkExclusive("p", p, m)); got != CodeAWSApplyOnly {
			t.Errorf("%s: code %q, want %q", m, got, CodeAWSApplyOnly)
		}
	}
	if err := c.checkExclusive("p", p, ModeAWSApply); err != nil {
		t.Fatalf("aws-apply: %v", err)
	}
}

func TestValidateAWSApply(t *testing.T) {
	if err := bothConfig().ValidateLabelModes(); err != nil {
		t.Fatalf("both modes on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"no owner": {func(c *Config) { c.Policy.AWSApplyOwner = "" },
			"policy aws_apply_owner is required with aws_apply_label: only the owner's events start an aws-apply run"},
		"no-agent label":  {func(c *Config) { c.Policy.AWSApplyLabel = c.Policy.NoAgentLabel }, `policy aws_apply_label "no-agent" is already policy no_agent_label`},
		"the ops label":   {func(c *Config) { c.Policy.AWSApplyLabel = opsLabel }, `policy aws_apply_label "ops" is already policy ops_label`},
		"unknown project": {func(c *Config) { c.Policy.AWSApplyProjects = []string{"nope"} }, `policy aws_apply_projects: "nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.AWSApplyProfile = "" }, "aws_apply_profile is required with policy aws_apply_label"},
		"unknown profile": {func(c *Config) { c.AWSApplyProfile = "ghost" }, `aws_apply_profile "ghost" is not a profile`},
		"the ops profile": {func(c *Config) { c.AWSApplyProfile = opsProfile }, `aws_apply_profile "cluster-operator" is already ops_profile`},
		"read-only": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, ReadOnly: true, Capabilities: []Capability{AWSApply}}
		}, `aws_apply_profile "aws-apply-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{Capabilities: []Capability{GitHubWrite, AWSApply}}
		}, `aws_apply_profile "aws-apply-operator" names no service_account`},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `profile "twin" shares aws_apply_profile "aws-apply-operator"'s service_account "kelos-aws-apply"`},
		"ops account": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{GitHubWrite, AWSApply}}
		}, `profile "aws-apply-operator" shares ops_profile "cluster-operator"'s service_account`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = awsApplyProfile },
			`implement profile "aws-apply-operator" is the aws-apply profile`},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {awsApplyProfile}}
		}, `followup allows the aws-apply profile "aws-apply-operator"`},
		"aws apply elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{GitHubWrite, AWSApply}}
		}, `profile "rogue" grants aws-apply but is not aws_apply_profile`},
		"cluster write in its profile": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{GitHubWrite, AWSApply, ClusterWrite}}
		}, `profile "aws-apply-operator" grants cluster-write but is not ops_profile`},
		"aws apply with the mode off": {func(c *Config) { c.Policy.AWSApplyLabel, c.AWSApplyProfile = "", "" },
			`profile "aws-apply-operator" grants aws-apply but is not aws_apply_profile`},
		"no projects": {func(c *Config) { c.Policy.AWSApplyProjects = nil },
			"policy aws_apply_projects is required with aws_apply_label: the mode covers no project"},
		"no aws apply": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{GitHubWrite}}
		}, `aws_apply_profile "aws-apply-operator" does not grant aws-apply`},
		"the review profile": {func(c *Config) { c.AWSApplyProfile = c.ReviewProfile }, `aws_apply_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.AWSApplyLabel, c.AWSApplyProfile = "", c.ReviewProfile },
			`aws_apply_profile "review" is review_profile`},
		"off, the ops profile": {func(c *Config) { c.Policy.AWSApplyLabel, c.AWSApplyProfile = "", opsProfile },
			`aws_apply_profile "cluster-operator" is already ops_profile`},
		"off, with ops off, the ops profile": {func(c *Config) {
			c.Policy.OpsLabel, c.Policy.AWSApplyLabel, c.AWSApplyProfile = "", "", opsProfile
		}, `aws_apply_profile "cluster-operator" is already ops_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.AWSApplyLabel, c.AWSApplyProfile = "", ProfileDefault },
			`implement profile "default" is the aws-apply profile`},
	}
	for name, x := range cases {
		c := bothConfig()
		x.edit(&c)
		err := c.ValidateLabelModes()
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", name, err, x.want)
		}
	}
	// Off, with no profile granting aws-apply, the mode is valid.
	off := opsConfig()
	off.Policy.AWSApplyOwner = opsOwner
	if err := off.ValidateLabelModes(); err != nil {
		t.Fatalf("aws-apply off: %v", err)
	}
	// Off, with its own profile still set and reserved, the mode is valid.
	reserved := bothConfig()
	reserved.Policy.AWSApplyLabel = ""
	if err := reserved.ValidateLabelModes(); err != nil {
		t.Fatalf("aws-apply off, profile set: %v", err)
	}
}

// TestRemovedDiscussLabelCollidesWithNothing: the removed discuss_label
// is decoded and never read, so a label mode's label equal to it is no
// conflict.
func TestRemovedDiscussLabelCollidesWithNothing(t *testing.T) {
	c := bothConfig()
	c.Policy.RemovedDiscussLabel = c.Policy.AWSApplyLabel
	if err := c.ValidateLabelModes(); err != nil {
		t.Fatalf("aws_apply_label equal to the removed discuss_label: %v", err)
	}
	if name, ok := c.Policy.labelNamed(c.Policy.RemovedDiscussLabel); ok && name == "discuss_label" {
		t.Fatalf("labelNamed(%q) = %q, want no discuss_label", c.Policy.RemovedDiscussLabel, name)
	}
}

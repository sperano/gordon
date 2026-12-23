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
		Capabilities: []Capability{"github-write", "github-readonly", "cluster-read", ClusterWrite}}
	c.Policy.OpsProjects = []string{opsProject}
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
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", ClusterWrite}}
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

func TestOpsModeCovers(t *testing.T) {
	c := bothConfig()
	for _, m := range []Mode{ModeOps, ModeAWSApply} {
		om, ok := c.OpsMode(m)
		if !ok || !om.Covers(opsProject) || om.Covers("vigie") {
			t.Fatalf("%s covers by project: %+v %v", m, om, ok)
		}
	}
	if got, want := c.OpsTargetsOf(opsProject), []OpsTarget{TargetCluster, TargetAWS}; !slices.Equal(got, want) {
		t.Fatalf("targets of %s: %v, want %v", opsProject, got, want)
	}
	if got := c.OpsTargetsOf("vigie"); got != nil {
		t.Fatalf("targets of vigie: %v, want none", got)
	}
	c.Policy.OpsProjects, c.Policy.AWSApplyProjects = nil, nil
	for _, m := range []Mode{ModeOps, ModeAWSApply} {
		if om, _ := c.OpsMode(m); om.On() || om.Covers(opsProject) {
			t.Fatalf("%s: a target without projects covers a project", m)
		}
	}
	if _, ok := c.OpsMode(ModeImplement); ok {
		t.Fatal("implement is an ops mode")
	}
}

// TestOpsTargetMode: each target is its own mode, profile and
// capability, and TargetOf maps each mode back to its target.
func TestOpsTargetMode(t *testing.T) {
	c := allModesConfig()
	want := map[OpsTarget]struct {
		mode    Mode
		profile string
		grant   Capability
	}{
		TargetCluster: {ModeOps, opsProfile, ClusterWrite},
		TargetAWS:     {ModeAWSApply, awsApplyProfile, AWSApply},
		TargetAnsible: {ModeAnsibleApply, ansibleApplyProfile, AnsibleApply},
	}
	for _, target := range OpsTargets {
		om, ok := c.OpsTargetMode(target)
		w := want[target]
		if !ok || om.Mode != w.mode || om.Profile != w.profile || om.Capability != w.grant {
			t.Errorf("%s: %+v %v, want %+v", target, om, ok, w)
		}
		if got := TargetOf(w.mode); got != target {
			t.Errorf("TargetOf(%s) = %q, want %q", w.mode, got, target)
		}
	}
	if _, ok := c.OpsTargetMode("prod"); ok {
		t.Fatal("an unknown target has a mode")
	}
	if got := TargetOf(ModeImplement); got != "" {
		t.Fatalf("TargetOf(implement) = %q, want none", got)
	}
}

// TestValidateOpsModesToleratesLegacyLabels: the retired label keys are
// read (OpsMode.LegacyLabel, LegacyOwner) but never refused, whatever
// they hold.
func TestValidateOpsModesToleratesLegacyLabels(t *testing.T) {
	c := allModesConfig()
	c.Policy.OpsLabel, c.Policy.OpsOwner = c.Policy.NoAgentLabel, ""
	c.Policy.AWSApplyLabel, c.Policy.AnsibleApplyLabel = c.Policy.NoAgentLabel, c.Policy.NoAgentLabel
	if err := c.ValidateOpsModes(); err != nil {
		t.Fatalf("legacy labels: %v", err)
	}
	om, _ := c.OpsTargetMode(TargetCluster)
	if om.LegacyLabel != c.Policy.NoAgentLabel || om.LegacyOwner != "" {
		t.Fatalf("legacy keys read %+v", om)
	}
	lone := Defaults()
	lone.Policy.OpsLabel, lone.Policy.OpsOwner = opsLabel, opsOwner
	if err := lone.ValidateOpsModes(); err != nil {
		t.Fatalf("a legacy label without projects or a profile: %v", err)
	}
	if om, _ := lone.OpsTargetMode(TargetCluster); om.On() {
		t.Fatal("a legacy label turns its target on")
	}
}

func TestValidateOpsModes(t *testing.T) {
	if err := Defaults().ValidateOpsModes(); err != nil {
		t.Fatalf("defaults (ops off): %v", err)
	}
	if err := opsConfig().ValidateOpsModes(); err != nil {
		t.Fatalf("ops on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"unknown project": {func(c *Config) { c.Policy.OpsProjects = []string{"nope"} }, `"nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.OpsProfile = "" }, "ops_profile is required with policy ops_projects"},
		"unknown profile": {func(c *Config) { c.OpsProfile = "ghost" }, `ops_profile "ghost" is not a profile`},
		"read-only profile": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, ReadOnly: true, Capabilities: []Capability{ClusterWrite}}
		}, `ops_profile "cluster-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{Capabilities: []Capability{"github-write", ClusterWrite}}
		}, "names no service_account"},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `profile "twin" shares`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = opsProfile }, "implement profile"},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {opsProfile}}
		}, "followup allows the ops profile"},
		"cluster write elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", ClusterWrite}}
		}, `profile "rogue" grants cluster-write`},
		"cluster write with ops off": {func(c *Config) { c.Policy.OpsProjects, c.OpsProfile = nil, "" }, "grants cluster-write"},
		"aws apply in the ops profile": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{"github-write", ClusterWrite, AWSApply}}
		}, `profile "cluster-operator" grants aws-apply but is not aws_apply_profile`},
		"no cluster write": {func(c *Config) {
			c.Profiles[opsProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `ops_profile "cluster-operator" does not grant cluster-write`},
		"the review profile": {func(c *Config) { c.OpsProfile = c.ReviewProfile }, `ops_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.OpsProjects, c.OpsProfile = nil, c.ReviewProfile },
			`ops_profile "review" is review_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.OpsProjects, c.OpsProfile = nil, ProfileDefault },
			`implement profile "default" is the ops profile`},
	}
	for name, x := range cases {
		c := opsConfig()
		x.edit(&c)
		err := c.ValidateOpsModes()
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
		Capabilities: []Capability{"github-write", "github-readonly", "namespace-read"}}
	c.Profiles["reader-triage"] = Profile{ServiceAccount: "kelos-read-vigie", ReadOnly: true,
		Capabilities: []Capability{"github-readonly", "namespace-read"}}
	c.AlertTriage = &AlertTriage{Project: "vigie", Variant: "claude-opus", Profile: "reader-triage"}
	for i := range c.Projects {
		if c.Projects[i].Name == "vigie" {
			c.Projects[i].Profiles = map[Mode]string{ModeImplement: "reader"}
		}
	}
	for mode, want := range map[Mode]string{ModeImplement: "reader", ModeTriage: "reader-triage", ModeFollowUp: "reader"} {
		got, err := c.Resolve(Request{Project: "vigie", Variant: "claude-opus", Mode: mode})
		if err != nil || got.Profile != want || !slices.Contains(got.Capabilities, "namespace-read") {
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
		Capabilities: []Capability{"github-write", "github-readonly", AWSApply}}
	c.Policy.AWSApplyProjects = []string{opsProject}
	return c
}

func TestResolveAWSApply(t *testing.T) {
	got, err := bothConfig().Resolve(Request{Project: opsProject, Variant: "claude-opus", Mode: ModeAWSApply})
	if err != nil {
		t.Fatal(err)
	}
	want := []Capability{"github-write", "github-readonly", AWSApply}
	if got.Mode != ModeAWSApply || got.Profile != awsApplyProfile || got.ServiceAccount != awsApplyServiceAccount ||
		got.Workspace != opsProject || got.ReadOnly || !slices.Equal(got.Capabilities, want) {
		t.Fatalf("aws-apply resolved %+v", got)
	}
}

func TestResolveAWSApplyRefusals(t *testing.T) {
	c := bothConfig()
	c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", AWSApply}}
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

// TestCheckExclusiveRefusesOtherModes: an ops target's capability is
// refused to every other mode, the other targets' included.
func TestCheckExclusiveRefusesOtherModes(t *testing.T) {
	c := bothConfig()
	p := Profile{Capabilities: []Capability{"github-write", AWSApply}}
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
	if err := bothConfig().ValidateOpsModes(); err != nil {
		t.Fatalf("both modes on: %v", err)
	}
	cases := map[string]struct {
		edit func(*Config)
		want string
	}{
		"unknown project": {func(c *Config) { c.Policy.AWSApplyProjects = []string{"nope"} }, `policy aws_apply_projects: "nope" is not a configured project`},
		"no profile":      {func(c *Config) { c.AWSApplyProfile = "" }, "aws_apply_profile is required with policy aws_apply_projects"},
		"unknown profile": {func(c *Config) { c.AWSApplyProfile = "ghost" }, `aws_apply_profile "ghost" is not a profile`},
		"the ops profile": {func(c *Config) { c.AWSApplyProfile = opsProfile }, `aws_apply_profile "cluster-operator" is already ops_profile`},
		"read-only": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, ReadOnly: true, Capabilities: []Capability{AWSApply}}
		}, `aws_apply_profile "aws-apply-operator" is read-only`},
		"no account": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{Capabilities: []Capability{"github-write", AWSApply}}
		}, `aws_apply_profile "aws-apply-operator" names no service_account`},
		"shared account": {func(c *Config) {
			c.Profiles["twin"] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `profile "twin" shares aws_apply_profile "aws-apply-operator"'s service_account "kelos-aws-apply"`},
		"ops account": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: opsServiceAccount, Capabilities: []Capability{"github-write", AWSApply}}
		}, `profile "aws-apply-operator" shares ops_profile "cluster-operator"'s service_account`},
		"project names it": {func(c *Config) { c.Projects[0].Profiles[ModeImplement] = awsApplyProfile },
			`implement profile "aws-apply-operator" is the aws-apply profile`},
		"project allows it": {func(c *Config) {
			c.Projects[0].Allowed = map[Mode][]string{ModeFollowUp: {awsApplyProfile}}
		}, `followup allows the aws-apply profile "aws-apply-operator"`},
		"aws apply elsewhere": {func(c *Config) {
			c.Profiles["rogue"] = Profile{Capabilities: []Capability{"github-write", AWSApply}}
		}, `profile "rogue" grants aws-apply but is not aws_apply_profile`},
		"cluster write in its profile": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{"github-write", AWSApply, ClusterWrite}}
		}, `profile "aws-apply-operator" grants cluster-write but is not ops_profile`},
		"aws apply with the mode off": {func(c *Config) { c.Policy.AWSApplyProjects, c.AWSApplyProfile = nil, "" },
			`profile "aws-apply-operator" grants aws-apply but is not aws_apply_profile`},
		"no aws apply": {func(c *Config) {
			c.Profiles[awsApplyProfile] = Profile{ServiceAccount: awsApplyServiceAccount, Capabilities: []Capability{"github-write"}}
		}, `aws_apply_profile "aws-apply-operator" does not grant aws-apply`},
		"the review profile": {func(c *Config) { c.AWSApplyProfile = c.ReviewProfile }, `aws_apply_profile "review" is review_profile`},
		"off, the review profile": {func(c *Config) { c.Policy.AWSApplyProjects, c.AWSApplyProfile = nil, c.ReviewProfile },
			`aws_apply_profile "review" is review_profile`},
		"off, the ops profile": {func(c *Config) { c.Policy.AWSApplyProjects, c.AWSApplyProfile = nil, opsProfile },
			`aws_apply_profile "cluster-operator" is already ops_profile`},
		"off, with ops off, the ops profile": {func(c *Config) {
			c.Policy.OpsProjects, c.Policy.AWSApplyProjects, c.AWSApplyProfile = nil, nil, opsProfile
		}, `aws_apply_profile "cluster-operator" is already ops_profile`},
		"off, a project's profile": {func(c *Config) { c.Policy.AWSApplyProjects, c.AWSApplyProfile = nil, ProfileDefault },
			`implement profile "default" is the aws-apply profile`},
	}
	for name, x := range cases {
		c := bothConfig()
		x.edit(&c)
		err := c.ValidateOpsModes()
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", name, err, x.want)
		}
	}
	// Off, with no profile granting aws-apply, the mode is valid.
	off := opsConfig()
	if err := off.ValidateOpsModes(); err != nil {
		t.Fatalf("aws-apply off: %v", err)
	}
	// Off, with its own profile still set and reserved, the mode is valid.
	reserved := bothConfig()
	reserved.Policy.AWSApplyProjects = nil
	if err := reserved.ValidateOpsModes(); err != nil {
		t.Fatalf("aws-apply off, profile set: %v", err)
	}
}

// TestRemovedDiscussLabelCollidesWithNothing: the removed discuss_label
// is decoded and never read, so a retired label equal to it is no
// conflict.
func TestRemovedDiscussLabelCollidesWithNothing(t *testing.T) {
	c := bothConfig()
	c.Policy.RemovedDiscussLabel = c.Policy.AWSApplyLabel
	if err := c.ValidateOpsModes(); err != nil {
		t.Fatalf("aws_apply_label equal to the removed discuss_label: %v", err)
	}
}

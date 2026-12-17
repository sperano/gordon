package profile

import (
	"fmt"
	"maps"
	"slices"
)

// OpsTarget is what an ops task's run may change: the live cluster, AWS
// or the Ansible hosts. Each target is its own backend, with its own
// mode, profile, ServiceAccount and covered projects (OpsMode): a run
// never gets more than one target's credentials.
type OpsTarget string

// Ops targets.
const (
	TargetCluster OpsTarget = "cluster"
	TargetAWS     OpsTarget = "aws"
	TargetAnsible OpsTarget = "ansible"
)

// OpsTargets are the ops targets, in precedence order.
var OpsTargets = []OpsTarget{TargetCluster, TargetAWS, TargetAnsible}

// OpsMode is an ops target's backend: a task of mode ops whose target is
// Target, in one of Projects, gets a Mode run with Profile instead of its
// implementation run. Capability is granted by Profile and to Mode runs
// only. No project turns the target off.
//
// LegacyLabel and LegacyOwner are the retired label-mode keys
// (ops_label, ops_owner, ...): routing never reads them; only the
// one-time move of the tasks that carried the label to the ops mode does
// (store.MoveLabelledOpsTasks).
type OpsMode struct {
	Target      OpsTarget
	Mode        Mode
	Projects    []string
	Profile     string
	Capability  Capability
	LegacyLabel string
	LegacyOwner string
	// key is the mode's configuration key prefix (ops_projects,
	// aws_apply_profile, ...), for messages.
	key string
}

// Error codes of an ops-mode refusal: a run where the target does not
// cover the project, and the target's profile or capability outside one.
const (
	CodeOpsOff           = "ops-not-enabled"
	CodeOpsOnly          = "ops-only"
	CodeAWSApplyOff      = "aws-apply-not-enabled"
	CodeAWSApplyOnly     = "aws-apply-only"
	CodeAnsibleApplyOff  = "ansible-apply-not-enabled"
	CodeAnsibleApplyOnly = "ansible-apply-only"
)

// opsModeCodes are each ops mode's off and only codes.
var opsModeCodes = map[Mode]struct{ off, only string }{
	ModeOps:          {CodeOpsOff, CodeOpsOnly},
	ModeAWSApply:     {CodeAWSApplyOff, CodeAWSApplyOnly},
	ModeAnsibleApply: {CodeAnsibleApplyOff, CodeAnsibleApplyOnly},
}

// OpsModes are the configuration's ops targets' backends, on or off, in
// precedence order (OpsTargets').
func (c Config) OpsModes() []OpsMode {
	p := c.Policy
	return []OpsMode{
		{Target: TargetCluster, Mode: ModeOps, Projects: p.OpsProjects, Profile: c.OpsProfile, Capability: ClusterWrite,
			LegacyLabel: p.OpsLabel, LegacyOwner: p.OpsOwner, key: "ops"},
		{Target: TargetAWS, Mode: ModeAWSApply, Projects: p.AWSApplyProjects, Profile: c.AWSApplyProfile,
			Capability: AWSApply, LegacyLabel: p.AWSApplyLabel, LegacyOwner: p.AWSApplyOwner, key: "aws_apply"},
		{Target: TargetAnsible, Mode: ModeAnsibleApply, Projects: p.AnsibleApplyProjects, Profile: c.AnsibleApplyProfile,
			Capability: AnsibleApply, LegacyLabel: p.AnsibleApplyLabel, LegacyOwner: p.AnsibleApplyOwner, key: "ansible_apply"},
	}
}

// OpsMode is the ops mode whose runs are m, false for a mode that is
// none.
func (c Config) OpsMode(m Mode) (OpsMode, bool) {
	return c.findOpsMode(func(om OpsMode) bool { return om.Mode == m })
}

// OpsTargetMode is target's ops mode, false for an unknown target.
func (c Config) OpsTargetMode(target OpsTarget) (OpsMode, bool) {
	return c.findOpsMode(func(om OpsMode) bool { return om.Target == target })
}

func (c Config) findOpsMode(match func(OpsMode) bool) (OpsMode, bool) {
	for _, om := range c.OpsModes() {
		if match(om) {
			return om, true
		}
	}
	return OpsMode{}, false
}

// OpsTargetsOf are the targets covering project, in OpsTargets' order:
// the ones an ops task of it may take.
func (c Config) OpsTargetsOf(project string) []OpsTarget {
	var out []OpsTarget
	for _, om := range c.OpsModes() {
		if om.Covers(project) {
			out = append(out, om.Target)
		}
	}
	return out
}

// TargetOf is the ops target whose runs are mode m, "" for a mode that
// is none.
func TargetOf(m Mode) OpsTarget {
	for target, mode := range targetModes {
		if mode == m {
			return target
		}
	}
	return ""
}

// targetModes are each target's run mode.
var targetModes = map[OpsTarget]Mode{TargetCluster: ModeOps, TargetAWS: ModeAWSApply, TargetAnsible: ModeAnsibleApply}

// On reports whether the target is on: it covers at least one project.
func (om OpsMode) On() bool { return len(om.Projects) > 0 }

// Covers reports whether the target applies to the project's tasks.
func (om OpsMode) Covers(project string) bool { return slices.Contains(om.Projects, project) }

// ValidateOpsModes refuses an ops configuration that would widen a
// target past its contract (kelos.clusterOperator.validate,
// kelos.awsApply): projects without a profile, an unknown project, a
// profile that is read-only, runs as no ServiceAccount, shares its
// ServiceAccount or does not grant the target's capability, and a
// target's capability any other profile grants (so no profile grants
// two). A target's profile, once set, is reserved to its runs whether
// the target is on or off: another target's, the review profile and a
// project's profile are refused. A target without projects is off, which
// still refuses its capability in every profile but its own. The retired
// label keys are read and never refused.
func (c Config) ValidateOpsModes() error {
	modes := c.OpsModes()
	for i, om := range modes {
		if err := c.checkReserved(om, modes[:i]); err != nil {
			return err
		}
		if om.On() {
			if err := c.validateOpsMode(om); err != nil {
				return err
			}
		}
		if err := c.checkCapability(om); err != nil {
			return err
		}
	}
	return nil
}

// validateOpsMode checks one target that is on.
func (c Config) validateOpsMode(om OpsMode) error {
	for _, project := range om.Projects {
		if _, ok := c.projectByName(project); !ok {
			return fmt.Errorf("policy %s_projects: %q is not a configured project", om.key, project)
		}
	}
	return c.checkModeProfile(om)
}

// checkModeProfile refuses a missing, read-only or ServiceAccount-less
// target profile, one whose ServiceAccount another profile shares, and
// one that does not grant the target's capability.
func (c Config) checkModeProfile(om OpsMode) error {
	name := om.Profile
	prof, ok := c.Profiles[name]
	switch {
	case name == "":
		return fmt.Errorf("%s_profile is required with policy %s_projects", om.key, om.key)
	case !ok:
		return fmt.Errorf("%s_profile %q is not a profile", om.key, name)
	case prof.ReadOnly:
		return fmt.Errorf("%s_profile %q is read-only", om.key, name)
	case prof.ServiceAccount == "":
		return fmt.Errorf("%s_profile %q names no service_account", om.key, name)
	case !slices.Contains(prof.Capabilities, om.Capability):
		return fmt.Errorf("%s_profile %q does not grant %s", om.key, name, om.Capability)
	}
	for _, other := range slices.Sorted(maps.Keys(c.Profiles)) {
		if other != name && c.Profiles[other].ServiceAccount == prof.ServiceAccount {
			return fmt.Errorf("profile %q shares %s_profile %q's service_account %q", other, om.key, name, prof.ServiceAccount)
		}
	}
	return nil
}

// checkReserved refuses a set target profile that an earlier target, the
// review profile or a project also names, on or off: Resolve reserves it
// to the target's runs, so any other run of it would be refused.
func (c Config) checkReserved(om OpsMode, earlier []OpsMode) error {
	if om.Profile == "" {
		return nil
	}
	for _, other := range earlier {
		if other.Profile == om.Profile {
			return fmt.Errorf("%s_profile %q is already %s_profile", om.key, om.Profile, other.key)
		}
	}
	if om.Profile == c.ReviewProfile {
		return fmt.Errorf("%s_profile %q is review_profile", om.key, om.Profile)
	}
	return c.checkNoProjectNames(om)
}

// checkNoProjectNames refuses a project naming or allowing the target's
// profile for any mode: only the target's own runs take it.
func (c Config) checkNoProjectNames(om OpsMode) error {
	for _, proj := range c.Projects {
		for _, mode := range slices.Sorted(maps.Keys(proj.Profiles)) {
			if proj.Profiles[mode] == om.Profile {
				return fmt.Errorf("project %s: %s profile %q is the %s profile", proj.Name, mode, om.Profile, om.Mode)
			}
		}
		for _, mode := range slices.Sorted(maps.Keys(proj.Allowed)) {
			if slices.Contains(proj.Allowed[mode], om.Profile) {
				return fmt.Errorf("project %s: %s allows the %s profile %q", proj.Name, mode, om.Mode, om.Profile)
			}
		}
	}
	return nil
}

// checkCapability refuses the target's capability in any profile but the
// target's own.
func (c Config) checkCapability(om OpsMode) error {
	for _, name := range slices.Sorted(maps.Keys(c.Profiles)) {
		if name != om.Profile && slices.Contains(c.Profiles[name].Capabilities, om.Capability) {
			return fmt.Errorf("profile %q grants %s but is not %s_profile", name, om.Capability, om.key)
		}
	}
	return nil
}

package profile

import (
	"fmt"
	"maps"
	"slices"
)

// LabelMode is an owner-only, label-routed implementation mode: a task of
// one of Projects carrying Label, created by Owner and started by Owner,
// gets a Mode run with Profile instead of its implementation run.
// Capability is granted by Profile and to Mode runs only. An empty Label
// turns the mode off.
type LabelMode struct {
	Mode       Mode
	Label      string
	Owner      string
	Projects   []string
	Profile    string
	Capability Capability
	// key is the mode's configuration key prefix (ops_label,
	// aws_apply_profile, ...), for messages.
	key string
}

// Error codes of a label-mode refusal: a run where the mode does not
// cover the project, and the mode's profile or capability outside one.
const (
	CodeOpsOff           = "ops-not-enabled"
	CodeOpsOnly          = "ops-only"
	CodeAWSApplyOff      = "aws-apply-not-enabled"
	CodeAWSApplyOnly     = "aws-apply-only"
	CodeAnsibleApplyOff  = "ansible-apply-not-enabled"
	CodeAnsibleApplyOnly = "ansible-apply-only"
)

// labelModeCodes are each label mode's off and only codes.
var labelModeCodes = map[Mode]struct{ off, only string }{
	ModeOps:          {CodeOpsOff, CodeOpsOnly},
	ModeAWSApply:     {CodeAWSApplyOff, CodeAWSApplyOnly},
	ModeAnsibleApply: {CodeAnsibleApplyOff, CodeAnsibleApplyOnly},
}

// LabelModes are the configuration's label modes, on or off, in
// precedence order.
func (c Config) LabelModes() []LabelMode {
	p := c.Policy
	return []LabelMode{
		{Mode: ModeOps, Label: p.OpsLabel, Owner: p.OpsOwner, Projects: p.OpsProjects,
			Profile: c.OpsProfile, Capability: ClusterWrite, key: "ops"},
		{Mode: ModeAWSApply, Label: p.AWSApplyLabel, Owner: p.AWSApplyOwner, Projects: p.AWSApplyProjects,
			Profile: c.AWSApplyProfile, Capability: AWSApply, key: "aws_apply"},
		{Mode: ModeAnsibleApply, Label: p.AnsibleApplyLabel, Owner: p.AnsibleApplyOwner, Projects: p.AnsibleApplyProjects,
			Profile: c.AnsibleApplyProfile, Capability: AnsibleApply, key: "ansible_apply"},
	}
}

// LabelMode is the label mode m, false for a mode that is not one.
func (c Config) LabelMode(m Mode) (LabelMode, bool) {
	for _, lm := range c.LabelModes() {
		if lm.Mode == m {
			return lm, true
		}
	}
	return LabelMode{}, false
}

// Covers reports whether the mode applies to the project's tasks: a
// label is set and the project is listed.
func (lm LabelMode) Covers(project string) bool {
	return lm.Label != "" && slices.Contains(lm.Projects, project)
}

// ValidateLabelModes refuses a label-mode configuration that would widen
// an owner-only mode past its contract (kelos.clusterOperator.validate,
// kelos.awsApply): a label without an owner, projects or a profile, a
// label another policy label or label mode already means, an unknown
// project, a profile that is read-only, runs as no ServiceAccount, shares
// its ServiceAccount or does not grant the mode's capability, and a
// mode's capability any other profile grants. A mode's profile, once set,
// is reserved to its runs whether the mode is on or off: another mode's,
// the review profile and a project's profile are refused. An empty label
// is the mode off, which still refuses its capability in every profile
// but the mode's own.
func (c Config) ValidateLabelModes() error {
	seen := map[string]string{}
	modes := c.LabelModes()
	for i, lm := range modes {
		if err := c.checkReserved(lm, modes[:i]); err != nil {
			return err
		}
		if lm.Label != "" {
			if err := c.validateLabelMode(lm, seen); err != nil {
				return err
			}
		}
		if err := c.checkCapability(lm); err != nil {
			return err
		}
	}
	return nil
}

// validateLabelMode checks one mode that is on; seen maps the labels of
// the modes checked before it to their keys.
func (c Config) validateLabelMode(lm LabelMode, seen map[string]string) error {
	p := c.Policy
	if lm.Owner == "" {
		return fmt.Errorf("policy %s_owner is required with %s_label: only the owner's events start an %s run", lm.key, lm.key, lm.Mode)
	}
	if name, ok := p.labelNamed(lm.Label); ok {
		return fmt.Errorf("policy %s_label %q is already policy %s", lm.key, lm.Label, name)
	}
	if other, ok := seen[lm.Label]; ok {
		return fmt.Errorf("policy %s_label %q is already policy %s_label", lm.key, lm.Label, other)
	}
	if len(lm.Projects) == 0 {
		return fmt.Errorf("policy %s_projects is required with %s_label: the mode covers no project", lm.key, lm.key)
	}
	for _, project := range lm.Projects {
		if _, ok := c.projectByName(project); !ok {
			return fmt.Errorf("policy %s_projects: %q is not a configured project", lm.key, project)
		}
	}
	seen[lm.Label] = lm.key
	return c.checkModeProfile(lm)
}

// checkModeProfile refuses a missing, read-only or ServiceAccount-less
// mode profile, one whose ServiceAccount another profile shares, and one
// that does not grant the mode's capability.
func (c Config) checkModeProfile(lm LabelMode) error {
	name := lm.Profile
	prof, ok := c.Profiles[name]
	switch {
	case name == "":
		return fmt.Errorf("%s_profile is required with policy %s_label", lm.key, lm.key)
	case !ok:
		return fmt.Errorf("%s_profile %q is not a profile", lm.key, name)
	case prof.ReadOnly:
		return fmt.Errorf("%s_profile %q is read-only", lm.key, name)
	case prof.ServiceAccount == "":
		return fmt.Errorf("%s_profile %q names no service_account", lm.key, name)
	case !slices.Contains(prof.Capabilities, lm.Capability):
		return fmt.Errorf("%s_profile %q does not grant %s", lm.key, name, lm.Capability)
	}
	for _, other := range slices.Sorted(maps.Keys(c.Profiles)) {
		if other != name && c.Profiles[other].ServiceAccount == prof.ServiceAccount {
			return fmt.Errorf("profile %q shares %s_profile %q's service_account %q", other, lm.key, name, prof.ServiceAccount)
		}
	}
	return nil
}

// checkReserved refuses a set mode profile that an earlier mode, the
// review profile or a project also names, on or off: Resolve reserves it
// to the mode's runs, so any other run of it would be refused.
func (c Config) checkReserved(lm LabelMode, earlier []LabelMode) error {
	if lm.Profile == "" {
		return nil
	}
	for _, other := range earlier {
		if other.Profile == lm.Profile {
			return fmt.Errorf("%s_profile %q is already %s_profile", lm.key, lm.Profile, other.key)
		}
	}
	if lm.Profile == c.ReviewProfile {
		return fmt.Errorf("%s_profile %q is review_profile", lm.key, lm.Profile)
	}
	return c.checkNoProjectNames(lm)
}

// checkNoProjectNames refuses a project naming or allowing the mode's
// profile for any mode: only the mode's own runs take it.
func (c Config) checkNoProjectNames(lm LabelMode) error {
	for _, proj := range c.Projects {
		for _, mode := range slices.Sorted(maps.Keys(proj.Profiles)) {
			if proj.Profiles[mode] == lm.Profile {
				return fmt.Errorf("project %s: %s profile %q is the %s profile", proj.Name, mode, lm.Profile, lm.Mode)
			}
		}
		for _, mode := range slices.Sorted(maps.Keys(proj.Allowed)) {
			if slices.Contains(proj.Allowed[mode], lm.Profile) {
				return fmt.Errorf("project %s: %s allows the %s profile %q", proj.Name, mode, lm.Mode, lm.Profile)
			}
		}
	}
	return nil
}

// checkCapability refuses the mode's capability in any profile but the
// mode's own.
func (c Config) checkCapability(lm LabelMode) error {
	for _, name := range slices.Sorted(maps.Keys(c.Profiles)) {
		if name != lm.Profile && slices.Contains(c.Profiles[name].Capabilities, lm.Capability) {
			return fmt.Errorf("profile %q grants %s but is not %s_profile", name, lm.Capability, lm.key)
		}
	}
	return nil
}

// labelNamed returns the policy field already holding the label title.
func (p Policy) labelNamed(label string) (string, bool) {
	for _, l := range []struct{ name, value string }{
		{"in_progress_label", p.InProgressLabel}, {"discuss_label", p.DiscussLabel},
		{"no_agent_label", p.NoAgentLabel}, {"chain_label", p.ChainLabel}, {"pr_open_label", p.PROpenLabel},
		{"agent_error_label", p.AgentErrorLabel}, {"action_needed_label", p.ActionNeededLabel},
		{"auto_merge_label", p.AutoMergeLabel}, {"ready_to_merge_label", p.ReadyToMergeLabel},
		{"round_limit_label", p.RoundLimitLabel}, {"draft_label", p.DraftLabel},
		{"fix_suggestions_label", p.FixSuggestionsLabel}, {"no_review_label", p.NoReviewLabel},
		{"queued_label", p.QueuedLabel},
	} {
		if l.value == label {
			return l.name, true
		}
	}
	return "", false
}

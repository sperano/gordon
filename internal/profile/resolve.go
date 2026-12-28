package profile

import (
	"fmt"
	"maps"
	"slices"
)

// readOnlyWorkspaceSuffix names the clone-only copy of a Workspace.
const readOnlyWorkspaceSuffix = "-readonly"

// Error codes of a refused resolution.
const (
	CodeUnknownProject     = "unknown-project"
	CodeUnknownVariant     = "unknown-variant"
	CodeUnsupportedEffort  = "unsupported-effort"
	CodeUnknownProfile     = "unknown-profile"
	CodeProfileNotAllowed  = "profile-not-allowed"
	CodeReadOnlyViolation  = "read-only-violation"
	CodeNoProfileForMode   = "no-profile-for-mode"
	CodeUnknownMode        = "unknown-mode"
	CodeIncompleteVariant  = "incomplete-variant"
	CodeConflictingProfile = "conflicting-profile"
	CodeUnknownCapability  = "unknown-capability"
	CodeUnknownRecipe      = "unknown-recipe"
	CodeStepArgs           = "step-args-refused"
	CodeStepOnly           = "post-merge-step-only"
)

// Error is a refused resolution; Code is stable for decisions and metrics.
type Error struct {
	Code   string
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

func refuse(code, format string, args ...any) error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Request asks for the profile of one run. Every field comes from routing
// on trusted configuration; Effort and Profile are optional overrides that
// must still pass the configuration's allowlists.
type Request struct {
	Project string
	Variant string
	Mode    Mode
	Effort  string
	Profile string
}

// Resolved is the execution profile a run records.
type Resolved struct {
	ConfigVersion string `json:"config_version"`
	Variant       string `json:"variant"`
	Agent         string `json:"agent"`
	Model         string `json:"model"`
	Effort        string `json:"effort,omitempty"`
	Image         string `json:"image"`
	// ArchImages are the runner's per-architecture images, for the
	// dispatch builder's architecture label.
	ArchImages       map[string]string `json:"arch_images,omitempty"`
	CredentialType   string            `json:"credential_type"`
	CredentialSecret string            `json:"credential_secret,omitempty"`
	// Account is the runner's account whose Secret CredentialSecret is,
	// "" for a run of a runner without accounts or without a choice nor a
	// default (dispatch sets it from the task's choice).
	Account string `json:"account,omitempty"`
	// AccountOff is the task's account choice the global settings did
	// not offer when the run was built, which it replaced with Account,
	// its runner's default, or, for a runner without a default account,
	// with its credential_secret, Account then "" (dispatch sets it); ""
	// for a run that took its choice.
	AccountOff     string       `json:"account_off,omitempty"`
	Mode           Mode         `json:"mode"`
	Profile        string       `json:"profile"`
	ServiceAccount string       `json:"service_account"`
	Workspace      string       `json:"workspace"`
	ReadOnly       bool         `json:"read_only"`
	Capabilities   []Capability `json:"capabilities"`
}

var modes = []Mode{ModeImplement, ModeFollowUp, ModeReview, ModeOps, ModeAWSApply, ModeAnsibleApply, ModeTriage,
	ModePlan}

// readOnlyModes are the modes whose runs must have a read-only profile:
// every other mode needs a writing one.
var readOnlyModes = []Mode{ModeTriage, ModePlan}

// Resolve returns the run's profile, or an *Error.
func (c Config) Resolve(r Request) (Resolved, error) {
	if !slices.Contains(modes, r.Mode) {
		return Resolved{}, refuse(CodeUnknownMode, "mode %q", r.Mode)
	}
	proj, ok := c.projectByName(r.Project)
	if !ok {
		return Resolved{}, refuse(CodeUnknownProject, "project %q", r.Project)
	}
	if lm, ok := c.OpsMode(r.Mode); ok && !lm.Covers(proj.Name) {
		return Resolved{}, refuse(opsModeCodes[lm.Mode].off, "%s in %s", lm.Mode, proj.Name)
	}
	out, err := c.agent(r)
	if err != nil {
		return Resolved{}, err
	}
	name, prof, err := c.pickProfile(proj, r)
	if err != nil {
		return Resolved{}, err
	}
	out.ConfigVersion, out.Mode, out.Profile = c.Version, r.Mode, name
	out.ServiceAccount, out.ReadOnly = prof.ServiceAccount, prof.ReadOnly
	out.Capabilities = slices.Clone(prof.Capabilities)
	out.Workspace = proj.Workspace
	if prof.ReadOnly {
		out.Workspace += readOnlyWorkspaceSuffix
	}
	return out, nil
}

// agent resolves the variant's runtime and the effort.
func (c Config) agent(r Request) (Resolved, error) {
	v, ok := c.Variants[r.Variant]
	if !ok {
		return Resolved{}, refuse(CodeUnknownVariant, "variant %q", r.Variant)
	}
	run, ok := c.Runners[v.Runner]
	if !ok {
		return Resolved{}, refuse(CodeIncompleteVariant, "variant %q: runner %q", r.Variant, v.Runner)
	}
	effort := v.Effort
	if r.Effort != "" {
		effort = r.Effort
	}
	if !slices.Contains(run.Efforts, effort) {
		return Resolved{}, refuse(CodeUnsupportedEffort, "effort %q on %s", effort, run.Type)
	}
	return Resolved{
		Variant: r.Variant, Agent: run.Type, Model: v.Model, Effort: effort,
		Image: run.Image, ArchImages: maps.Clone(run.ArchImages), CredentialType: run.CredentialType, CredentialSecret: run.CredentialSecret,
	}, nil
}

// pickProfile returns the mode's profile: the override when the project
// allows it, else the default. Follow-ups default to the implementation
// profile and reviews to the review profile, as legacy does.
// An ops target's run takes its target's profile and nothing else; no other
// mode may.
func (c Config) pickProfile(p Project, r Request) (string, Profile, error) {
	name := c.defaultProfile(p, r.Mode)
	_, opsMode := c.OpsMode(r.Mode)
	if r.Profile != "" && r.Profile != name {
		if opsMode || !slices.Contains(p.Allowed[r.Mode], r.Profile) {
			return "", Profile{}, refuse(CodeProfileNotAllowed, "profile %q for %s in %s", r.Profile, r.Mode, p.Name)
		}
		name = r.Profile
	}
	if name == "" {
		return "", Profile{}, refuse(CodeNoProfileForMode, "%s in %s", r.Mode, p.Name)
	}
	for _, lm := range c.OpsModes() {
		if r.Mode != lm.Mode && name == lm.Profile {
			return "", Profile{}, refuse(opsModeCodes[lm.Mode].only, "profile %q is the %s profile, not %s's", name, lm.Mode, r.Mode)
		}
	}
	prof, ok := c.Profiles[name]
	if !ok {
		return "", Profile{}, refuse(CodeUnknownProfile, "profile %q", name)
	}
	if err := c.checkExclusive(name, prof, r.Mode); err != nil {
		return "", Profile{}, err
	}
	return name, prof, c.checkProfile(name, prof, r.Mode)
}

// checkExclusive refuses an ops target's capability to a run of any other
// mode, and post-merge-step to any agent run.
func (c Config) checkExclusive(name string, p Profile, m Mode) error {
	if m != ModeModelFree && slices.Contains(p.Capabilities, PostMergeStep) {
		return refuse(CodeStepOnly, "profile %q grants %s to %s", name, PostMergeStep, m)
	}
	for _, lm := range c.OpsModes() {
		if m != lm.Mode && slices.Contains(p.Capabilities, lm.Capability) {
			return refuse(opsModeCodes[lm.Mode].only, "profile %q grants %s to %s", name, lm.Capability, m)
		}
	}
	return nil
}

func (c Config) defaultProfile(p Project, m Mode) string {
	if lm, ok := c.OpsMode(m); ok {
		return lm.Profile
	}
	if m == ModeTriage {
		if c.AlertTriage == nil {
			return ""
		}
		return c.AlertTriage.Profile
	}
	if name, ok := p.Profiles[m]; ok {
		return name
	}
	switch m {
	case ModeFollowUp:
		return p.Profiles[ModeImplement]
	case ModeReview:
		return c.ReviewProfile
	default:
		return ""
	}
}

// checkProfile enforces that a triage run is read-only whatever else it
// asks for, that every capability is classified, that a read-only profile
// carries no writing capability, and that a writing mode gets a profile
// that is not read-only and grants at least one writing capability.
func (c Config) checkProfile(name string, p Profile, m Mode) error {
	grantsWrite := false
	for _, capability := range p.Capabilities {
		writing, known := c.Writes(capability)
		if !known {
			return refuse(CodeUnknownCapability, "profile %q grants unclassified %s", name, capability)
		}
		if p.ReadOnly && writing {
			return refuse(CodeConflictingProfile, "profile %q is read-only but grants %s", name, capability)
		}
		grantsWrite = grantsWrite || writing
	}
	readOnly := slices.Contains(readOnlyModes, m)
	if readOnly && !p.ReadOnly {
		return refuse(CodeReadOnlyViolation, "%s needs a read-only profile, %q writes", m, name)
	}
	if !readOnly && p.ReadOnly {
		return refuse(CodeReadOnlyViolation, "%s needs a writing profile, %q is read-only", m, name)
	}
	if !readOnly && !grantsWrite {
		return refuse(CodeReadOnlyViolation, "%s needs a writing profile, %q grants no writing capability", m, name)
	}
	return nil
}

func (c Config) projectByName(name string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}

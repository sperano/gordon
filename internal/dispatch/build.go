package dispatch

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"text/template"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Error codes of a Task that cannot be built; a family whose run fails to
// build is a reject with ReasonPrefix and the code.
const (
	CodeNoTemplate       = "no-task-template"
	CodeUnknownProject   = "unknown-project"
	CodeUnknownVariant   = "unknown-variant"
	CodeUnknownProfile   = "unknown-profile"
	CodeTemplate         = "task-template-invalid"
	CodePod              = "pod-invalid"
	CodeSecretNotGranted = "secret-not-granted"
	// CodeUnknownCoreChoice: the task row chooses cores core_choices no
	// longer lists.
	CodeUnknownCoreChoice = "unknown-core-choice"
	// CodeUnknownMemoryChoice: the task row chooses a memory limit
	// memory_choices no longer lists.
	CodeUnknownMemoryChoice = "unknown-memory-choice"
	// CodeUnknownAccount: the task row chooses an account its run's
	// runner no longer lists.
	CodeUnknownAccount = "unknown-account"
	// CodeArchLabelConflict: labels select different architectures.
	CodeArchLabelConflict = "arch-label-conflict"
	// CodeUnknownStep is a post-merge step run whose step the task's
	// bound steps do not have.
	CodeUnknownStep = "unknown-step"
	// CodeUnknownWake is a wake run whose fired wake the state does not
	// hold.
	CodeUnknownWake = "unknown-wake"
	// CodeUnknownCIFix is a CI fix whose pull request's head, linked
	// task or failed checks the state does not hold.
	CodeUnknownCIFix = "unknown-ci-fix"
	// CodeUnknownThreadFix is a thread fix whose pull request's head,
	// linked task or unresolved review-bot threads the state does not
	// hold.
	CodeUnknownThreadFix = "unknown-thread-fix"
)

// ReasonPrefix starts the family reason of a run whose Task cannot be built.
const ReasonPrefix = "task-spec-"

// Error is a Task that cannot be built.
type Error struct {
	Code   string
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

func refuse(code, format string, args ...any) error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Builder builds Tasks from the routing and dispatch configurations.
type Builder struct {
	Routing profile.Config
	Config  Config
	// MCPTokens, when set, mints the mcp_token of runs of a task.
	MCPTokens TokenMinter
}

// TokenMinter mints the agent MCP token of a task (mcp.Keyring), and a
// plan run's planning token: it reads the task and proposes its plan for
// the planning request, under agent.
type TokenMinter interface {
	Mint(task int64) string
	MintPlan(task int64, agent, request string) (string, error)
}

// Build returns the Task of one run.
func (b Builder) Build(in Input) (kelos.Task, error) {
	t, _, err := b.BuildRun(in)
	return t, err
}

// BuildRun returns the Task of one run and the profile it runs with: the
// run's, its credential Secret the one of its account (accountProfile),
// which the run records.
func (b Builder) BuildRun(in Input) (kelos.Task, profile.Resolved, error) {
	in, err := b.fixInput(in)
	if err != nil {
		return kelos.Task{}, in.Run.Profile, err
	}
	prof, err := b.accountProfile(in)
	if err != nil {
		return kelos.Task{}, prof, err
	}
	in.Run.Profile = prof
	t, err := b.build(in)
	return t, prof, err
}

// build returns the Task of one run of in.Run.Profile.
func (b Builder) build(in Input) (kelos.Task, error) {
	prof := in.Run.Profile
	fam, proj, variant, err := b.entries(in.Run.Identity, prof)
	if err != nil {
		return kelos.Task{}, err
	}
	d, err := b.data(in, proj)
	if err != nil {
		return kelos.Task{}, err
	}
	prompt, err := render("prompt", fam.Prompt, d)
	if err != nil {
		return kelos.Task{}, err
	}
	configs, err := b.agentConfigs(fam, proj, variant, d)
	if err != nil {
		return kelos.Task{}, err
	}
	image, pod, err := b.runPod(in, fam, proj, variant, d)
	if err != nil {
		return kelos.Task{}, err
	}
	meta, err := b.metadata(in, fam, prof, d)
	if err != nil {
		return kelos.Task{}, err
	}
	t := kelos.Task{APIVersion: kelos.APIVersion, Kind: kelos.KindTask, Metadata: meta, Spec: kelos.Spec{
		Prompt: prompt, Branch: in.Run.Branch, TTLSecondsAfterFinished: fam.TTLSecondsAfterFinished,
		PodFailurePolicy: fam.PodFailurePolicy,
		Worker: &kelos.Worker{
			Type: prof.Agent, Image: image, Model: prof.Model, Effort: prof.Effort,
			Credentials:     credentials(prof),
			WorkspaceRef:    &kelos.Ref{Name: prof.Workspace},
			AgentConfigRefs: configs, PodOverrides: pod,
		},
	}}
	return t, b.admit(t, prof, d)
}

// entries looks up the configuration entries a run of id with prof
// builds from: its family's template, its project, its variant, and
// checks its profile has one.
func (b Builder) entries(id run.Identity, prof profile.Resolved) (Family, profile.Project, VariantSpec, error) {
	key := templateFamily(id)
	fam, ok := b.Config.Families[key]
	if !ok {
		return Family{}, profile.Project{}, VariantSpec{}, refuse(CodeNoTemplate, "family %s", key)
	}
	proj, ok := b.project(id.Project)
	if !ok {
		return Family{}, profile.Project{}, VariantSpec{}, refuse(CodeUnknownProject, "project %q", id.Project)
	}
	// A variant's entry may be empty, but it must be there: a missing one
	// would build the Task without its variant's identity and pod pieces.
	// A model-free run has no variant: no variant's piece applies to it.
	variant, ok := b.Config.Variants[id.Variant]
	if !ok && prof.Mode != profile.ModeModelFree {
		return Family{}, profile.Project{}, VariantSpec{}, refuse(CodeUnknownVariant, "variant %q", id.Variant)
	}
	// Likewise a profile: without its entry the Task would lack the
	// profile's pod pieces and network labels, and grant no Secret.
	if _, ok := b.Config.Profiles[prof.Profile]; !ok {
		return Family{}, profile.Project{}, VariantSpec{}, refuse(CodeUnknownProfile, "profile %q", prof.Profile)
	}
	return fam, proj, variant, nil
}

// runPod returns the run's image and its pod overrides: the configured
// pieces, then its cores, memory, architecture and inbox labels.
func (b Builder) runPod(in Input, fam Family, proj profile.Project, variant VariantSpec,
	d Data) (string, *kelos.PodOverrides, error) {
	prof := in.Run.Profile
	pod, err := b.pod(fam, proj, prof, variant, d)
	if err != nil {
		return "", nil, err
	}
	pod, err = b.applyCores(in, pod)
	if err != nil {
		return "", nil, err
	}
	pod, err = b.applyMemory(in, pod)
	if err != nil {
		return "", nil, err
	}
	image, pod, err := b.applyArchLabel(in, prof, pod)
	if err != nil {
		return "", nil, err
	}
	return image, withInboxLabel(pod, in.InboxID), nil
}

func (b Builder) project(name string) (profile.Project, bool) {
	for _, p := range b.Routing.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return profile.Project{}, false
}

func credentials(p profile.Resolved) *kelos.Credentials {
	c := &kelos.Credentials{Type: p.CredentialType}
	if p.CredentialSecret != "" {
		c.SecretRef = &kelos.Ref{Name: p.CredentialSecret}
	}
	return c
}

// metadata is the Task's name, namespace, labels and annotations: the
// family's, rendered (an empty value stays, as a spawner's), then
// Gordon's reserved keys.
func (b Builder) metadata(in Input, fam Family, prof profile.Resolved, d Data) (kelos.Metadata, error) {
	m := kelos.Metadata{Name: in.Run.Name, Namespace: b.Config.Namespace, Labels: map[string]string{},
		Annotations: map[string]string{}}
	for k, v := range fam.Labels {
		out, err := render("label "+k, v, d)
		if err != nil {
			return m, err
		}
		m.Labels[k] = out
	}
	for k, v := range fam.Annotations {
		out, err := render("annotation "+k, v, d)
		if err != nil {
			return m, err
		}
		m.Annotations[k] = out
	}
	m.Labels[ProfileLabel], m.Labels[ModeLabel], m.Labels[ManagedLabel] = prof.Profile, string(prof.Mode), "true"
	if v := in.Run.Identity.Variant; v != "" {
		m.Labels[VariantLabel] = v
	}
	if prof.Account != "" {
		m.Labels[AccountLabel] = prof.Account
	}
	m.Annotations[InboxAnnotation] = strconv.FormatInt(in.InboxID, 10)
	m.Annotations[VersionAnnotation] = prof.ConfigVersion + "/" + b.Config.Version
	return m, nil
}

// agentConfigs expands and suffixes the family's agent config list.
func (b Builder) agentConfigs(fam Family, proj profile.Project, v VariantSpec, d Data) ([]kelos.Ref, error) {
	var names []string
	for _, entry := range fam.AgentConfigs {
		switch entry {
		case AgentConfigsProject:
			names = append(names, proj.AgentConfigs...)
		case AgentConfigMCP:
			if v.MCPAgentConfig != "" {
				names = append(names, v.MCPAgentConfig)
			}
		default:
			name, err := render("agent config", entry, d)
			if err != nil {
				return nil, err
			}
			names = append(names, name)
		}
	}
	out := make([]kelos.Ref, 0, len(names))
	for _, n := range names {
		out = append(out, kelos.Ref{Name: n + v.AgentConfigSuffix})
	}
	return out, nil
}

// pod composes the family's, Workspace's, profile's and variant's pieces
// and sets the profile's ServiceAccount.
func (b Builder) pod(fam Family, proj profile.Project, prof profile.Resolved, v VariantSpec, d Data) (*kelos.PodOverrides, error) {
	out := &kelos.PodOverrides{ServiceAccountName: prof.ServiceAccount}
	pieces := []Pod{fam.Pod, b.Config.Workspaces[proj.Workspace], b.Config.Profiles[prof.Profile].Pod, v.Pod}
	for _, p := range pieces {
		addPiece(out, p)
	}
	for _, p := range pieces {
		out.ExtraInitContainers = append(out.ExtraInitContainers, p.LastInitContainers...)
	}
	if err := expandPod(out, d); err != nil {
		return nil, err
	}
	if err := dedupePod(out); err != nil {
		return nil, err
	}
	if podEmpty(out) {
		return nil, nil
	}
	return out, nil
}

// withInboxLabel labels the pod with the run's generation (InboxLabel).
func withInboxLabel(pod *kelos.PodOverrides, inboxID int64) *kelos.PodOverrides {
	if pod == nil {
		pod = &kelos.PodOverrides{}
	}
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	pod.Labels[InboxLabel] = strconv.FormatInt(inboxID, 10)
	return pod
}

// addPiece adds a pod piece, its last init containers aside, to out.
func addPiece(out *kelos.PodOverrides, p Pod) {
	if len(p.Labels) > 0 {
		if out.Labels == nil {
			out.Labels = map[string]string{}
		}
		maps.Copy(out.Labels, p.Labels)
	}
	if p.Resources != nil {
		out.Resources = p.Resources
	}
	if p.Affinity != nil {
		out.Affinity = p.Affinity
	}
	out.Env = append(out.Env, p.Env...)
	out.ExtraInitContainers = append(out.ExtraInitContainers, p.ExtraInitContainers...)
	out.Volumes = append(out.Volumes, p.Volumes...)
	out.VolumeMounts = append(out.VolumeMounts, p.VolumeMounts...)
}

func podEmpty(p *kelos.PodOverrides) bool {
	return p.ServiceAccountName == "" && len(p.Labels) == 0 && p.Resources == nil && p.Affinity == nil &&
		len(p.Env) == 0 && len(p.ExtraInitContainers) == 0 && len(p.Volumes) == 0 && len(p.VolumeMounts) == 0
}

// render executes one template; a missing variable is an error.
func render(what, text string, d Data) (string, error) {
	tmpl, err := template.New(what).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", refuse(CodeTemplate, "%s: %v", what, err)
	}
	var out strings.Builder
	if err := tmpl.Execute(&out, map[string]any(d)); err != nil {
		return "", refuse(CodeTemplate, "%s: %v", what, err)
	}
	return out.String(), nil
}

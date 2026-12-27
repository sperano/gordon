// Package dispatch builds the Kelos Task a run submits from trusted
// configuration only: the run's resolved profile (internal/profile) picks
// the agent, model, effort, ServiceAccount and Workspace, and this
// package's Config supplies the rest of the legacy TaskSpawner
// taskTemplate (prompt, labels, annotations, agent configs, pod pieces),
// keyed by family, Workspace, profile and variant. A new model, effort or
// variant is one more Config entry, never one more TaskSpawner.
//
// Prompt, label and annotation values, agent config names and every pod
// string containing "{{" are Go text/templates over the run's Data
// (Data's doc comment), which mirrors the Kelos template variables the
// legacy spawners use, so Hollingsworth can render this Config from the
// same templates. A missing variable is an error, never an empty string.
package dispatch

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/tasklabel"
)

// Reserved Task metadata keys: only Gordon sets them, a Config entry that
// names one is refused.
const (
	// ProfileLabel and ModeLabel name the execution profile the admission
	// policy checks the Task against (Hollingsworth executionProfiles).
	ProfileLabel = "kelos.spe.quebec/profile"
	ModeLabel    = "kelos.spe.quebec/mode"
	// DiscussLabel marked a discuss Task; the mode is gone, and the key
	// stays reserved so no template reuses it with another meaning.
	DiscussLabel = tasklabel.Prefix + tasklabel.Discuss
	// VariantLabel is the run's variant: the per-variant concurrency
	// limit counts the Tasks carrying it, the legacy spawners' and
	// sessions' included.
	VariantLabel = tasklabel.Prefix + tasklabel.Variant
	// AccountLabel is the subscription account a run's credential Secret
	// is (profile.Resolved.Account), on a run of a runner with accounts
	// only: the variant limit counts a run's Tasks of its account alone.
	AccountLabel = "gordon.spe.quebec/account"
	// ManagedLabel marks a Task Gordon submitted.
	ManagedLabel = "gordon.spe.quebec/managed"
	// InboxAnnotation is the inbox row whose decision recorded this
	// generation of the run: the marker that tells Gordon's own Task
	// from another submitter's of the same name.
	InboxAnnotation = "gordon.spe.quebec/inbox"
	// InboxLabel carries the same generation on the agent pod, which
	// cannot read its Task's annotations: the pod names its generation
	// when it uploads its session file by name. A reserved key already.
	InboxLabel = InboxAnnotation
	// VersionAnnotation is the routing and dispatch configuration
	// versions the Task was built from.
	VersionAnnotation = "gordon.spe.quebec/config-version"
)

// reservedKeys are the keys Gordon alone sets.
var reservedKeys = []string{ProfileLabel, ModeLabel, DiscussLabel, VariantLabel, AccountLabel, ManagedLabel, InboxAnnotation,
	VersionAnnotation}

// Agent config list entries that expand to a list.
const (
	// AgentConfigsProject is the run's project agentConfigs.
	AgentConfigsProject = "@project"
	// AgentConfigMCP is the variant's MCP AgentConfig
	// (VariantSpec.MCPAgentConfig), nothing for a variant without one.
	AgentConfigMCP = "@mcp"
	// agentConfigExpansion starts every expanding entry: an entry with it
	// that names no known expansion is refused, never sent as a name.
	agentConfigExpansion = "@"
)

// OpsFamily is the Families key of the ops runs' taskTemplate (the legacy
// vikunja-ops-* spawners): ops runs belong to run.TaskImplement, but
// their prompt and PR-opener Task pattern are the ops spawners'.
const OpsFamily run.Family = "task-ops"

// AWSApplyFamily is the Families key of the aws-apply runs' taskTemplate:
// like ops runs, they belong to run.TaskImplement with their own
// prompt and PR-opener Task pattern.
const AWSApplyFamily run.Family = "task-aws-apply"

// AnsibleApplyFamily is the Families key of the ansible-apply runs'
// taskTemplate: like ops runs, they belong to run.TaskImplement with
// their own prompt and PR-opener Task pattern.
const AnsibleApplyFamily run.Family = "task-ansible-apply"

// SiblingConflictFamily is the Families key of a speculative conflict
// resolution's taskTemplate: a run.PRConflict run that resolves a pull
// request's head against an earlier sibling's head on a side branch
// (run.Identity.SiblingHead), with its own prompt. Without it the
// router starts no such run (route.Router.SiblingResolve).
const SiblingConflictFamily run.Family = "pr-conflict-sibling"

// labelModeFamilies are the Families keys that name no run.Family: a
// mode's template, or a speculative resolution's.
var labelModeFamilies = []run.Family{OpsFamily, AWSApplyFamily, AnsibleApplyFamily, SiblingConflictFamily}

// templateFamily is the Families key of a run's taskTemplate.
func templateFamily(id run.Identity) run.Family {
	switch {
	case id.Family == run.TaskImplement && id.Ops:
		return OpsFamily
	case id.Family == run.TaskImplement && id.AWSApply:
		return AWSApplyFamily
	case id.Family == run.TaskImplement && id.AnsibleApply:
		return AnsibleApplyFamily
	case id.Family == run.PRConflict && id.SiblingHead != "":
		return SiblingConflictFamily
	default:
		return id.Family
	}
}

// DefaultTranscriptMaxBytes caps the rendered transcript a prompt quotes
// when the configuration sets no cap.
const DefaultTranscriptMaxBytes = 128 << 10

// TranscriptEntryLimit is the most transcript entries a prompt's read
// fetches, before the byte cap applies.
const TranscriptEntryLimit = 1000

// Config is the trusted Task configuration.
type Config struct {
	// Version names this configuration; each Task records it next to the
	// routing configuration's.
	Version string `json:"version"`
	// Namespace is where Tasks are created: route.KelosNamespace, the
	// namespace every submit action names.
	Namespace string `json:"namespace"`
	// Comments and CommentsMaxBytes are removed settings, still accepted:
	// upstream comments are no longer read, so Context.comments is always
	// "" (the transcript quotes the task's messages).
	Comments         bool `json:"comments"`
	CommentsMaxBytes int  `json:"comments_max_bytes,omitempty"`
	// TranscriptMaxBytes caps the rendered transcript a task run's
	// prompt quotes as transcript: the newest entries that fit are kept.
	TranscriptMaxBytes int `json:"transcript_max_bytes,omitempty"`
	// CoreChoices maps the names of the cores choices a task row may
	// name (tasks.cores, "cores:2") to the whole CPU cores the agent
	// container requests; a row naming no key refuses the Task. Read
	// from core_choices, or from its former name core_labels
	// (UnmarshalJSON). Labels select nothing.
	CoreChoices map[string]int `json:"core_choices,omitempty"`
	// MemoryChoices maps the names of the memory choices a task row may
	// name (tasks.memory, "memory:8") to the memory limit (a Kubernetes
	// quantity of whole bytes, "8Gi") of the agent container; a composed
	// memory request above it is lowered to it. A row naming no key
	// refuses the Task. Read from memory_choices, or from its former name
	// memory_labels (UnmarshalJSON). Labels select nothing.
	MemoryChoices map[string]string `json:"memory_choices,omitempty"`
	// DefaultCores and DefaultMemory name the core_choices and
	// memory_choices a task's runs take when its row chooses none and
	// neither its project's nor the global settings set a listed one
	// (route.Resources.DefaultCores, GlobalDefaultCores, ...: an
	// unlisted project's is skipped for the global one, an unlisted
	// global one for these), "" for none: the
	// composed pod's own. A run with no task (a pull request linked to
	// none) keeps the composed pod's.
	DefaultCores  string `json:"default_cores,omitempty"`
	DefaultMemory string `json:"default_memory,omitempty"`
	// ArchLabels maps trusted task label names to a
	// kubernetes.io/arch value: every run of a task so labelled is pinned
	// to nodes of that architecture and uses its runner's arch_images
	// entry for it, when declared. Labels outside this map do nothing; two
	// labels selecting different architectures refuse the Task.
	ArchLabels map[string]string `json:"arch_labels,omitempty"`
	// CommonSecrets are the Secrets every profile may reference (runner
	// credentials, Authentik identities, ...): the admission
	// policy's commonSecrets.
	CommonSecrets []string               `json:"common_secrets"`
	Families      Families               `json:"families"`
	Workspaces    map[string]Pod         `json:"workspaces,omitempty"`
	Profiles      map[string]ProfileSpec `json:"profiles"`
	Variants      map[string]VariantSpec `json:"variants"`
	Limits        Limits                 `json:"limits"`
}

// Family is one family's taskTemplate.
type Family struct {
	Prompt      string            `json:"prompt"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	// AgentConfigs in order; AgentConfigsProject and AgentConfigMCP
	// expand, every name gets the variant's AgentConfigSuffix.
	AgentConfigs            []string        `json:"agent_configs,omitempty"`
	TTLSecondsAfterFinished *int32          `json:"ttl_seconds_after_finished,omitempty"`
	PodFailurePolicy        json.RawMessage `json:"pod_failure_policy,omitempty"`
	Pod                     Pod             `json:"pod,omitempty"`
}

// ProfileSpec is what a named execution profile adds to the pod: the
// Secrets it grants (besides CommonSecrets) and its reserved pod labels.
type ProfileSpec struct {
	Secrets []string `json:"secrets,omitempty"`
	Pod     Pod      `json:"pod,omitempty"`
}

// VariantSpec is what a variant adds: its purpose, its runner's AgentConfig suffix
// (OpenCode copies), its MCP AgentConfig and its pod pieces (the
// identity and runner env).
type VariantSpec struct {
	// Purpose is one line saying what the variant is for, which the
	// agent MCP server's list_agents shows; "" (or the key omitted) for
	// none (validatePurpose).
	Purpose           string `json:"purpose,omitempty"`
	AgentConfigSuffix string `json:"agent_config_suffix,omitempty"`
	MCPAgentConfig    string `json:"mcp_agent_config,omitempty"`
	Pod               Pod    `json:"pod,omitempty"`
}

// Pod is a piece of spec.worker.podOverrides. A Task's pod is its
// family's, then its Workspace's, its profile's and its variant's
// pieces, lists concatenated in that order; the last piece that sets
// resources or affinity wins. Only a profile's piece may set labels.
// Init containers start in order: every piece's ExtraInitContainers
// come first, then every piece's LastInitContainers, so a family's
// pr-opener still starts after a profile's test-postgres, as in the
// legacy spawners. Volumes repeated by name and volume mounts repeated by
// mountPath collapse to the first when equal (a profile's sidecar may
// declare what a family also declares) and refuse the Task when not. An
// env entry (top-level or in an init container) carrying OmitIfEmptyKey
// is dropped when its rendered value is empty and it has no valueFrom,
// as a spawner's {{if}} leaves it out.
type Pod struct {
	Labels              map[string]string `json:"labels,omitempty"`
	Resources           json.RawMessage   `json:"resources,omitempty"`
	Affinity            json.RawMessage   `json:"affinity,omitempty"`
	Env                 []json.RawMessage `json:"env,omitempty"`
	ExtraInitContainers []json.RawMessage `json:"extraInitContainers,omitempty"`
	LastInitContainers  []json.RawMessage `json:"lastInitContainers,omitempty"`
	Volumes             []json.RawMessage `json:"volumes,omitempty"`
	VolumeMounts        []json.RawMessage `json:"volumeMounts,omitempty"`
}

// Limits bound the Tasks Gordon lets run at once per variant (the legacy
// spawners' maxConcurrency, without the fan-out): a run past its
// variant's limit stays queued in the outbox until a Task finishes.
type Limits struct {
	// Default applies to a variant not in Variants; <= 0 is unbounded.
	Default  int            `json:"default"`
	Variants map[string]int `json:"variants,omitempty"`
}

// For is the limit of a variant; <= 0 is unbounded.
func (l Limits) For(variant string) int {
	if n, ok := l.Variants[variant]; ok {
		return n
	}
	return l.Default
}

// transcriptMax is the transcript cap in effect.
func (c Config) transcriptMax() int {
	if c.TranscriptMaxBytes == 0 {
		return DefaultTranscriptMaxBytes
	}
	return c.TranscriptMaxBytes
}

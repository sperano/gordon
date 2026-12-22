// Package profile resolves a run's execution profile (agent, model,
// effort, ServiceAccount, credentials and named capabilities) from trusted
// configuration only. Nothing in an event payload can name a
// ServiceAccount, a Secret or a pod override: a request names a project,
// a variant and a mode, and at most a named profile the project's
// configuration allows for that mode.
package profile

import "encoding/json"

// Mode is a run's permission mode.
type Mode string

const (
	ModeImplement Mode = "implement"
	ModeFollowUp  Mode = "followup"
	ModeReview    Mode = "review"
	// ModeOps is an implementation run that may change the live cluster
	// (the legacy clusterOperator mode): its profile is the configuration's
	// OpsProfile, never a project's.
	ModeOps Mode = "ops"
	// ModeAWSApply is an implementation run that may apply AWS changes
	// (the AWS apply operator): its profile is the configuration's
	// AWSApplyProfile, never a project's.
	ModeAWSApply Mode = "aws-apply"
	// ModeAnsibleApply is an implementation run that may apply Ansible
	// changes (the Ansible apply operator): its profile is the
	// configuration's AnsibleApplyProfile, never a project's.
	ModeAnsibleApply Mode = "ansible-apply"
)

// Capability is a named grant a profile carries. Gordon 02 binds each one
// to its ServiceAccount, Secrets, database role and network policy.
type Capability string

const (
	// GitHubWrite is the Workspace's GitHub App credential and, for a run
	// on a branch, the PR opener sidecar.
	GitHubWrite Capability = "github-write"
	// GitHubReadOnly is the clone-only PAT of a `<workspace>-readonly`
	// Workspace (kelos-github-readonly).
	GitHubReadOnly Capability = "github-readonly"
	// ImageBuildSubmit is the image-build dispatch key and the
	// image-build-submitter Role.
	ImageBuildSubmit Capability = "image-build-submit"
	// ClusterRead is the kelos-discuss read ClusterRole (the read-only
	// Session and triage accounts').
	ClusterRead Capability = "cluster-read"
	// NamespaceRead is the same read in a namespaced reader account's
	// namespaces only.
	NamespaceRead Capability = "namespace-read"
	// PostgresTest is the pod-local throwaway test Postgres sidecar.
	PostgresTest Capability = "postgres-test"
	// PuckDBProdReadOnly is the puckdb_readonly role on the
	// shared-postgres replica (Secret puckdb-prod-readonly).
	PuckDBProdReadOnly Capability = "puckdb-prod-readonly"
	// Mactest is the mactest client certificate (Secret mactest-client).
	Mactest Capability = "mactest"
	// ClusterWrite is the cluster operator's write ClusterRole: only the
	// ops profile may grant it, and only to an ops run.
	ClusterWrite Capability = "cluster-write"
	// AWSApply is the AWS apply operator's credentials: only the
	// aws-apply profile may grant it, and only to an aws-apply run.
	AWSApply Capability = "aws-apply"
	// AnsibleApply is the Ansible apply operator's credentials: only the
	// ansible-apply profile may grant it, and only to an ansible-apply run.
	AnsibleApply Capability = "ansible-apply"
	// PostMergeStep is a post-merge step runner's credentials (the
	// Secrets its dispatch profile lists): only a recipe's profile may
	// grant it, and only to a model-free step run.
	PostMergeStep Capability = "post-merge-step"
)

// writes classifies every known capability: true when it can change
// something outside the pod. A capability missing here is unknown.
var writes = map[Capability]bool{
	GitHubWrite: true, ImageBuildSubmit: true, ClusterWrite: true, AWSApply: true, AnsibleApply: true, PostMergeStep: true,
	GitHubReadOnly: false, ClusterRead: false, NamespaceRead: false, PostgresTest: false, PuckDBProdReadOnly: false, Mactest: false,
}

// Writes reports whether the capability can change state outside the
// pod; known is false for a capability with no classification, which
// checkProfile refuses so a new grant fails closed.
func (c Capability) Writes() (writing, known bool) {
	writing, known = writes[c]
	return writing, known
}

// Runner is one agent runtime (vikunjaSpawners.runners in the routing configuration).
type Runner struct {
	Type             string   `json:"type"`
	Image            string   `json:"image"`
	CredentialType   string   `json:"credential_type"`
	CredentialSecret string   `json:"credential_secret,omitempty"`
	Efforts          []string `json:"efforts"`
	// ArchImages maps a kubernetes.io/arch value to the image a run
	// pinned to that architecture (dispatch arch_labels) uses instead of
	// Image.
	ArchImages map[string]string `json:"arch_images,omitempty"`
	// Accounts maps the name of each subscription account a task may
	// choose (tasks.account) to its credential Secret; DefaultAccount
	// names the one a run takes without a choice ("" for
	// CredentialSecret). Without accounts, every run takes
	// CredentialSecret (accounts.go).
	Accounts       map[string]string `json:"accounts,omitempty"`
	DefaultAccount string            `json:"default_account,omitempty"`
}

// Variant is one assignable agent (vikunjaSpawners.variants): its name
// is the agent user, the agent a task row or a project's default
// names. No pull request label selects it.
type Variant struct {
	Runner string `json:"runner"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// Profile is a named execution capability profile.
type Profile struct {
	ServiceAccount string       `json:"service_account"`
	ReadOnly       bool         `json:"read_only"`
	Capabilities   []Capability `json:"capabilities"`
}

// Project is one project and the Workspace its runs use.
type Project struct {
	Name string `json:"name"`
	// Title is the project's display name the prompts quote.
	Title string `json:"title,omitempty"`
	ID    int64  `json:"id"`
	// RemovedVikunjaID is id's Vikunja-era name. Decoded, so a routing
	// file that still sets it loads, and never read.
	RemovedVikunjaID int64  `json:"vikunja_id,omitempty"`
	Workspace        string `json:"workspace"`
	Repository       string `json:"repository"`
	// BaseRef is the Workspace's ref, the base its pull requests merge
	// into ("" for DefaultBaseRef).
	BaseRef      string   `json:"base_ref,omitempty"`
	AgentConfigs []string `json:"agent_configs,omitempty"`
	// AutoAssignVariant is the agent username assigned to new unassigned
	// tasks in this project; empty disables automatic assignment.
	AutoAssignVariant string `json:"auto_assign_variant,omitempty"`
	// Profiles maps a mode to its default profile name; Allowed lists
	// further profiles a trusted override may pick per mode.
	Profiles map[Mode]string   `json:"profiles"`
	Allowed  map[Mode][]string `json:"allowed,omitempty"`
	// AskSession is the warm Kelos Session the project's ask-lane
	// messages go to; nil turns the ask lane off for the project.
	AskSession *AskSession `json:"ask_session,omitempty"`
	// FanOutSessions are further warm Sessions, each on its own agent
	// variant, that a fan-out asks beside AskSession; an ask never goes to
	// them. Without one, the project refuses fan-outs.
	FanOutSessions []AskSession `json:"fan_out_sessions,omitempty"`
	// ParallelSubtasks schedules the subtasks of the project's chain
	// parents from their dependency graph: every subtask its blocked-by
	// edges let start runs at once, up to the project's concurrency slots
	// (project_settings). Off (the default), a chain runs its subtasks
	// one at a time in index order, as it always did.
	ParallelSubtasks bool `json:"parallel_subtasks,omitempty"`
}

// Reviewer is one PR reviewer (vikunjaSpawners.prReview.reviewers).
type Reviewer struct {
	Name         string   `json:"name"`
	Variant      string   `json:"variant"`
	Effort       string   `json:"effort"`
	FilePatterns []string `json:"file_patterns,omitempty"`
}

// Config is Gordon's trusted routing configuration.
type Config struct {
	// Version names the configuration; each run records it.
	Version        string             `json:"version"`
	DefaultVariant string             `json:"default_variant"`
	Runners        map[string]Runner  `json:"runners"`
	Variants       map[string]Variant `json:"variants"`
	Profiles       map[string]Profile `json:"profiles"`
	Projects       []Project          `json:"projects"`
	// GlobalSession is the one warm Session behind Gordon's global chat;
	// nil turns the global conversation off.
	GlobalSession *GlobalSession `json:"global_session,omitempty"`
	ReviewProfile string         `json:"review_profile"`
	// OpsProfile is the ops mode's profile (executionProfiles.system.ops),
	// "" while the ops mode is off.
	OpsProfile string `json:"ops_profile,omitempty"`
	// AWSApplyProfile is the aws-apply mode's profile
	// (executionProfiles.system.awsApply), "" while the mode is off.
	AWSApplyProfile string `json:"aws_apply_profile,omitempty"`
	// AnsibleApplyProfile is the ansible-apply mode's profile
	// (executionProfiles.system.ansibleApply), "" while the mode is off.
	AnsibleApplyProfile string              `json:"ansible_apply_profile,omitempty"`
	CommonReviewer      []Reviewer          `json:"common_reviewers"`
	StackReviewers      map[string]Reviewer `json:"stack_reviewers"`
	Policy              Policy              `json:"policy"`
	// RemovedImageBuilds is the image_builds push catalogue earlier
	// releases built images from; push builds now follow the image build
	// catalogue (GORDON_IMAGE_BUILD_CATALOG_FILE). It is decoded, so a routing file that still has it loads, and never read.
	RemovedImageBuilds json.RawMessage `json:"image_builds,omitempty"`
	// PushTasks are the push-trigger rules: a matching push creates a
	// task; none creates nothing.
	PushTasks []PushTask `json:"push_tasks,omitempty"`
	// MajorTasks are the repositories whose Renovate major-update pull
	// requests get a task each; none (the key omitted or an empty list)
	// turns them off.
	MajorTasks []MajorTask `json:"renovate_major_tasks"`
	// PostMergeSteps are the recipes an agent may declare as its task's
	// post-merge steps and the runner that runs them; none turns the
	// steps off.
	PostMergeSteps PostMergeSteps `json:"post_merge_steps,omitzero"`
	// AlertTriage turns Alertmanager's alerts into triage runs; nil is
	// off.
	AlertTriage *AlertTriage `json:"alert_triage,omitempty"`
}

// Policy holds the labels and identities routing keys on.
type Policy struct {
	Owner              string   `json:"owner"`
	GitHubOwner        string   `json:"github_owner"`
	Trigger            string   `json:"trigger"`
	PullRequestAuthors []string `json:"pull_request_authors"`
	// ImplicitRequests makes an owner comment without the trigger a
	// request on a task assigned to an agent or on an agent pull request
	// (route.Router.ImplicitGitHubRequest).
	ImplicitRequests  bool     `json:"implicit_requests,omitempty"`
	ReviewSkipAuthors []string `json:"review_skip_authors"`
	NoAgentLabel      string   `json:"no_agent_label"`
	ChainLabel        string   `json:"chain_label"`
	PROpenLabel       string   `json:"pr_open_label"`
	MergeCloseLabels  []string `json:"merge_close_labels"`
	CloseLabels       []string `json:"close_labels"`
	ReviewBots        []Bot    `json:"review_bots"`
	// The ops targets (OpsMode): a task of mode ops whose target is
	// cluster (clusterOperator), aws (awsApply) or ansible
	// (ansibleApply), in one of the target's projects, gets the target's
	// run instead of its implementation run; a target without projects
	// is off. The *Label and *Owner keys are the retired label modes':
	// still read, never refused, and used only to move the tasks that
	// carried the label to the ops mode (store.MoveLabelledOpsTasks).
	OpsLabel             string   `json:"ops_label,omitempty"`
	OpsOwner             string   `json:"ops_owner,omitempty"`
	OpsProjects          []string `json:"ops_projects,omitempty"`
	AWSApplyLabel        string   `json:"aws_apply_label,omitempty"`
	AWSApplyOwner        string   `json:"aws_apply_owner,omitempty"`
	AWSApplyProjects     []string `json:"aws_apply_projects,omitempty"`
	AnsibleApplyLabel    string   `json:"ansible_apply_label,omitempty"`
	AnsibleApplyOwner    string   `json:"ansible_apply_owner,omitempty"`
	AnsibleApplyProjects []string `json:"ansible_apply_projects,omitempty"`
	// The task lifecycle (Gordon 06): the label a failure sets and a
	// start clears, the chain's
	// auto-merge label and its trusted creator, and Gordon's own user
	// (the author of its notices and of the tasks it creates).
	AgentErrorLabel       string `json:"agent_error_label,omitempty"`
	AutoMergeLabel        string `json:"auto_merge_label,omitempty"`
	AutoMergeLabelCreator string `json:"auto_merge_label_creator,omitempty"`
	ServiceUser           string `json:"service_user,omitempty"`
	// RemovedVikunjaWebURL is the Vikunja web base the chain notices
	// linked without Gordon's web app: they link only Gordon's pages
	// now. Decoded, so a routing file that still sets it loads, and
	// never read.
	RemovedVikunjaWebURL string `json:"vikunja_web_url,omitempty"`
	// RemovedVikunjaOwner and RemovedVikunjaServiceUser are owner's and
	// service_user's Vikunja-era names. Decoded, so a routing file that
	// still sets them loads, and never read.
	RemovedVikunjaOwner       string `json:"vikunja_owner,omitempty"`
	RemovedVikunjaServiceUser string `json:"vikunja_service_user,omitempty"`
	// RemovedDiscussLabel named the label of the removed discuss (plan)
	// task mode, whose runs answered read-only: a task is do, ask or a
	// label mode now, and the label is inert. Decoded, so a routing file
	// that still sets it loads, and never read.
	RemovedDiscussLabel string `json:"discuss_label,omitempty"`
	// RemovedInProgressLabel, RemovedActionNeededLabel and
	// RemovedQueuedLabel are the in-progress, owner-inbox and queued
	// labels earlier releases wrote and read; the task's status label
	// (`gordon:<status>`) replaced them. They are decoded, so a routing
	// file that still sets them loads, and never read.
	RemovedInProgressLabel   string `json:"in_progress_label,omitempty"`
	RemovedActionNeededLabel string `json:"action_needed_label,omitempty"`
	RemovedQueuedLabel       string `json:"queued_label,omitempty"`
	// RemovedVariantLabelPrefix prefixed the `kelos:<variant>` pull
	// request labels that picked a run's variant and made a pull request
	// an agent's: its linked task's agent does both now. Decoded, so a
	// routing file that still sets it loads, and never read.
	RemovedVariantLabelPrefix string `json:"variant_label_prefix,omitempty"`
	// RemovedFixSuggestionsLabel named the pull request label that had
	// review bots' suggestions start follow-ups, and that the suggestions
	// cap removed: the linked task's fix-suggestions flag does both now.
	// Decoded, so a routing file that still sets it loads, and never read.
	RemovedFixSuggestionsLabel string `json:"fix_suggestions_label,omitempty"`
	// RemovedDraftLabel named the pull request label a follow-up added
	// before converting its pull request to a draft: the follow-up converts
	// it directly now. Decoded, so a routing file that still sets it loads,
	// and never read.
	RemovedDraftLabel string `json:"draft_label,omitempty"`
	// RemovedNoReviewLabel named the label that skipped the review of an
	// image-build or onboarding pull request: its head branch alone does
	// now. Decoded, so a routing file that still sets it loads, and never
	// read.
	RemovedNoReviewLabel string `json:"no_review_label,omitempty"`
	// PRReadiness is pr_open's PR_READINESS_ENABLED: the pr-open notice
	// promises a ready-to-merge notice.
	PRReadiness bool `json:"pr_readiness,omitempty"`
	// RemovedCancelReaction is the owner's reaction that withdrew a
	// `/gordon` request from the deleted Vikunja reconciliation's
	// recovery. It is decoded, so a routing file that still sets it
	// loads, and never read.
	RemovedCancelReaction string `json:"cancel_reaction,omitempty"`
	// RemovedDoingBucket, RemovedReviewBucket and RemovedBacklogBucket
	// named the Vikunja Kanban buckets a card moved through: a move into
	// Doing started a run, one back to the backlog cancelled it. Gordon no
	// longer reads Vikunja, so no task has a bucket. Decoded, so a routing
	// file that still sets them loads, and never read.
	RemovedDoingBucket   string `json:"doing_bucket,omitempty"`
	RemovedReviewBucket  string `json:"review_bucket,omitempty"`
	RemovedBacklogBucket string `json:"backlog_bucket,omitempty"`
	// The review-round caps (cap_review_rounds.py), 0 for none: the
	// review-bot rounds a pull request may take (followUp.maxRoundsPerPR),
	// and the pushes whose suggestions-only reviews may start an agent
	// (followUp.fixSuggestions.maxRounds).
	MaxRoundsPerPR       int `json:"max_rounds_per_pr,omitempty"`
	SuggestionsMaxRounds int `json:"suggestions_max_rounds,omitempty"`
	// The PR readiness verdict labels (labels.readyToMerge,
	// labels.roundLimitReached), "" for none, and the readiness gate.
	ReadyToMergeLabel string    `json:"ready_to_merge_label,omitempty"`
	RoundLimitLabel   string    `json:"round_limit_label,omitempty"`
	Readiness         Readiness `json:"readiness,omitzero"`
}

// Readiness is the PR readiness gate (vikunjaSpawners.prReadiness): what
// a head waits for before its READY TO MERGE verdict. The reviewer checks
// it expects are the review/<reviewer> checks of the reviewers whose
// patterns match the pull request's files, as the review family picks
// them.
type Readiness struct {
	// CIChecks are each repository's required CI check names (ciChecks).
	CIChecks map[string][]string `json:"ci_checks,omitempty"`
	// CubicRepos are the repositories whose Cubic check counts
	// (cubicRepos); elsewhere a stray one is ignored.
	CubicRepos []string `json:"cubic_repos,omitempty"`
	// SettleSeconds is how long after the last check completed a head
	// waits (settleSeconds), so a review's follow-up can appear first.
	SettleSeconds int `json:"settle_seconds,omitempty"`
	// MissingCheckMinutes is how long a head may lack a CI check before
	// its CHECKS MISSING notice (missingCheckNoticeMinutes; 0: none).
	MissingCheckMinutes int `json:"missing_check_minutes,omitempty"`
	// MergeMethod is the auto-merge's GitHub merge method (mergeMethod):
	// merge, squash or rebase; "" is squash.
	MergeMethod string `json:"merge_method,omitempty"`
	// Notify sends a ready head to ntfy (notify.enabled).
	Notify bool `json:"notify,omitempty"`
}

// MergeMethods are the merge methods GitHub accepts; DefaultMergeMethod
// is auto_merge.DEFAULT_MERGE_METHOD.
var MergeMethods = []string{"merge", "squash", "rebase"}

// DefaultMergeMethod is the merge method of an empty MergeMethod.
const DefaultMergeMethod = "squash"

// Method is the merge method, the default for "".
func (r Readiness) Method() string {
	if r.MergeMethod == "" {
		return DefaultMergeMethod
	}
	return r.MergeMethod
}

// Bot is a review bot whose findings start a PR follow-up.
type Bot struct {
	Login              string `json:"login"`
	FindingsPattern    string `json:"findings_pattern"`
	SuggestionsPattern string `json:"suggestions_pattern,omitempty"`
}

// DefaultBaseRef is a Workspace's ref when its project names none
// (kelos.workspaceRef's default).
const DefaultBaseRef = "main"

// Base is the project's Workspace ref.
func (p Project) Base() string {
	if p.BaseRef == "" {
		return DefaultBaseRef
	}
	return p.BaseRef
}

// Project returns the project whose id is projectID.
func (c Config) Project(projectID int64) (Project, bool) {
	for _, p := range c.Projects {
		if p.ID == projectID {
			return p, true
		}
	}
	return Project{}, false
}

// ProjectNamed returns the project of a name (Project.Name, the task
// rows' and the project settings' project).
func (c Config) ProjectNamed(name string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}

// PRProject returns the project whose Workspace takes a repository's pull
// requests: the first project on that repository, as kelos.prWorkspace
// picks the first Workspace on a repository.
func (c Config) PRProject(repository string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Repository == repository {
			return p, true
		}
	}
	return Project{}, false
}

// WorkspaceProject returns the first project whose runs use the
// Workspace on the repository: the project a Workspace's conflict runs
// count against.
func (c Config) WorkspaceProject(repository, workspace string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Repository == repository && p.Workspace == workspace {
			return p, true
		}
	}
	return Project{}, false
}

// ServesRepository reports whether the project named project opens its
// pull requests in repository: the projects sharing a repository share
// its pull requests.
func (c Config) ServesRepository(project, repository string) bool {
	for _, p := range c.Projects {
		if p.Name == project && p.Repository == repository {
			return true
		}
	}
	return false
}

// IsAgent reports whether a username is an agent variant.
func (c Config) IsAgent(username string) bool {
	_, ok := c.Variants[username]
	return ok
}

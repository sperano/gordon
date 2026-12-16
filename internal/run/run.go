// Package run defines run identities: which dispatch family a Kelos Task
// belongs to and the deterministic Task name and branch it gets.
//
// Every Task name says what the run does:
// <source>-<subject>-<action>-<detail>[-retry<n>], except review, whose
// name has no separate action word: the reviewer code takes that slot
// (<source>-<subject>-<reviewer>-<detail>). A run tied to a task leads
// with its task's Gordon id, grdn-<task>, so the task's runs sort
// together (Identity.GordonTaskID, Identity.GordonLead). Runs that
// already exist keep the lead they were named with: task-<Gordon id>, or
// vik-<Vikunja id> (Identity.FormerNames); the name parsers read all
// three (TaskLeadPattern). A run on a pull request with no task, or
// whose head names a Vikunja task Gordon has no row of, leads with
// notask-; a kelos/task-<id> head names the Gordon id itself, which
// leads its runs whether or not a row has it. A
// task-led name that would not fit MaxNameLength keeps its lead and
// carries the workspace's WorkspaceCode in place of the workspace.
//
//   - implementation: grdn-<task>-<project>-impl-<short variant>
//   - ops: grdn-<task>-<project>-ops-<short variant>
//   - aws-apply: grdn-<task>-<project>-aws-apply-<short variant>
//   - ansible-apply: grdn-<task>-<project>-ansible-apply-<short variant>
//   - discuss: grdn-<task>-<project>-discuss-<short variant>
//   - Vikunja `/gordon` follow-up (any of the four modes):
//     grdn-<task>-<project>-followup-cmt<id>
//   - follow-up of a Gordon-owned message (a do command):
//     grdn-<task>-<project>-followup-msg<id>
//   - PR follow-up: grdn-<task>-<workspace>-followup-<pr>-<code><id>, else
//     notask-<workspace>-followup-<pr>-<code><id>
//   - review: grdn-<task>-<workspace>-<reviewer>-<pr>-<sha8>, else
//     notask-<workspace>-<reviewer>-<pr>-<sha8>
//   - conflict: grdn-<task>-<workspace>-conflict-<pr>-<base8>-<head8>, else
//     notask-<hash8>-conflict-<pr>-<base8>-<head8>
//   - post-merge step: grdn-<task>-<project>-step<n>-<merge8>[-a<attempt>]
//   - alert triage: grdn-<task>-<project>-triage-b<batch>
//
// ShortVariant drops a variant's vendor prefix, FollowUpKindCode names a
// request kind by three letters, and the common reviewer, pr-challenger,
// is shortened to challenger. A task's runs push its agent branch,
// Identity.TaskBranch: kelos/task-<Gordon id>, or kelos/vikunja-<Vikunja
// id> for a task whose runs pushed it before (TaskKey.VikunjaBranch),
// whose new runs still lead with its Gordon id: the run name and the
// branch are keyed apart.
package run

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Family is a dispatch family: one legacy spawner family, or one group of
// model-free actions that Gordon takes over.
type Family string

const (
	TaskImplement       Family = "task-implement"
	TaskDiscuss         Family = "task-discuss"
	TaskFollowUp        Family = "task-followup"
	TaskFollowUpAnswer  Family = "task-followup-answer"
	TaskFollowUpDiscuss Family = "task-followup-discuss"
	PRFollowUp          Family = "pr-followup"
	PRReview            Family = "pr-review"
	PROpen              Family = "pr-open"
	MergeClose          Family = "merge-close"
	// PRConflict resolves a confirmed merge conflict of an agent pull
	// request, one run per base and head pair (conflictspawners.yaml).
	PRConflict Family = "pr-conflict"
	// The task lifecycle families (Gordon 06): model-free writes, each
	// the successor of one legacy hook or reconciler. Their names keep the
	// vikunja- prefix the ledger records them under.
	VikunjaDoneCleanup Family = "vikunja-done-cleanup"
	VikunjaChain       Family = "vikunja-chain"
	VikunjaFailure     Family = "vikunja-failure"
	// LimitRestart restarts Gordon's runs a subscription limit stopped
	// (limit_reaper.py), once the limit reset.
	LimitRestart Family = "limit-restart"
	// PRReadiness announces an agent pull request's head ready to merge
	// or at its review round limit, labels its task, notifies and merges
	// on request (reconcile_pr_ready.py): model-free writes.
	PRReadiness Family = "pr-readiness"
	// VikunjaQueued explains on its Vikunja task a run Gordon holds back
	// from Kelos: model-free writes with no legacy implementation.
	VikunjaQueued Family = "vikunja-queued"
	// VikunjaBlockerWait explains a start whose run waits for the open
	// tasks blocking it (the task row queued): model-free writes with no
	// legacy implementation.
	VikunjaBlockerWait Family = "vikunja-blocker-wait"
	// PushTask creates the Vikunja task of a push-trigger rule a push to
	// its branch matched; PushTaskCatchUp the next one once the rule's
	// task is done and the branch moved past its commit with a matching
	// change: model-free writes with no legacy implementation.
	PushTask        Family = "push-task"
	PushTaskCatchUp Family = "push-task-catch-up"
	// RenovateMajorTask creates a Vikunja task for each major update a
	// Renovate pull request of an opted-in repository proposes: a
	// model-free write with no legacy implementation.
	RenovateMajorTask Family = "renovate-major-task"
	// TaskCommand is a model-free command on a task (the /v2/ API's, or
	// a one-word `/gordon` comment's): its writes directly (a start's
	// dispatch or a chain parent's start of its chain; a cancel's stopped
	// runs or paused chain), with no legacy implementation.
	TaskCommand Family = "task-command"
	// PostMergeSteps runs a task's declared post-merge steps once its pull
	// request merged and the owner said go: one model-free runner Task
	// per step, in order, stopping at the first failure; its model-free
	// writes announce the steps waiting for the go, a failure and the
	// end. No legacy implementation.
	PostMergeSteps Family = "post-merge-steps"
	// VikunjaSubtasks schedules the subtasks an agent created for its
	// task (route's agent subtask scheduler): the approved ones started
	// by start commands under the chain scheduler's rules. Model-free.
	VikunjaSubtasks Family = "vikunja-subtasks"
	// TaskWake is a task's next run once the subtasks its agent waits
	// for are settled: a follow-up of the task's work on its branch whose
	// request is what happened to each subtask, named
	// grdn-<task>-<project>-wake-w<wake id>. TaskWakeDiscuss is a
	// discuss task's, answering read-only without the branch, under the
	// same name.
	TaskWake        Family = "task-wake"
	TaskWakeDiscuss Family = "task-wake-discuss"
	// AlertIntake records the alerts of an Alertmanager notification
	// (model-free: no run).
	AlertIntake Family = "alert-intake"
	// AlertTriage is the triage run of a batch of alert causes, the run
	// of the batch's Gordon task, read-only in the triage mode.
	AlertTriage Family = "alert-triage"
	// ImageBuildPush queues a branch-head build of each catalogued image
	// a push to one of its onPush branches builds; ImageBuildManual the
	// manual build a signed image-build request asks for: model-free
	// writes to the image build queue (fonderie's intake).
	ImageBuildPush   Family = "image-build-push"
	ImageBuildManual Family = "image-build-manual"
)

// WakeFamilies are the wake runs' families.
var WakeFamilies = []Family{TaskWake, TaskWakeDiscuss}

// Families lists every family the router decides, in a stable order.
var Families = []Family{
	TaskImplement, TaskDiscuss, TaskFollowUp, TaskFollowUpAnswer,
	TaskFollowUpDiscuss, PRFollowUp, PRReview, PROpen, MergeClose,
	VikunjaDoneCleanup, VikunjaChain, VikunjaFailure,
	PRConflict, LimitRestart, PRReadiness, VikunjaQueued,
	VikunjaBlockerWait, PushTask, PushTaskCatchUp, TaskCommand, PostMergeSteps,
	VikunjaSubtasks, TaskWake, TaskWakeDiscuss, AlertIntake, AlertTriage,
	ImageBuildPush, ImageBuildManual,
}

// AgentFamilies are the families whose runs work on a Vikunja task as its
// agent (the implementation and discuss runs a drag to the backlog stops).
var AgentFamilies = []Family{TaskImplement, TaskDiscuss}

// TaskFamilies are the families whose runs come from a Vikunja task: its
// agent runs, its follow-ups and its wakes, and an alert batch's triage
// run, its batch task's own.
var TaskFamilies = append(slices.Clone(AgentFamilies), TaskFollowUp, TaskFollowUpAnswer, TaskFollowUpDiscuss,
	TaskWake, TaskWakeDiscuss, AlertTriage)

// MaxNameLength is the Kubernetes label-value limit a Task name must fit:
// Kelos copies the name into the kelos.dev/task label.
const MaxNameLength = 63

// shortSHALength is how much of a head SHA a review Task name keeps.
const shortSHALength = 8

// Identity is everything that names one run.
type Identity struct {
	Family    Family `json:"family"`
	Project   string `json:"project,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Variant   string `json:"variant,omitempty"`
	Reviewer  string `json:"reviewer,omitempty"`
	// TaskID is the run's Vikunja task; a pull-request run has none (its
	// branch is its head). GordonTaskID is its task's Gordon id, and
	// GordonLead marks an identity whose name leads with it,
	// grdn-<GordonTaskID> (every identity routed since that lead, Keyed).
	// An identity stored before keeps the lead its name had (lead):
	// task-<GordonTaskID> with a GordonTaskID, else vik-<TaskID>, or for
	// a pull-request run its head branch's. VikunjaBranch keeps the
	// task's agent branch kelos/vikunja-<TaskID> (TaskBranch); without
	// it a GordonTaskID branches kelos/task-<GordonTaskID>.
	TaskID        int64 `json:"task_id,omitempty"`
	GordonTaskID  int64 `json:"gordon_task_id,omitempty"`
	GordonLead    bool  `json:"gordon_lead,omitempty"`
	VikunjaBranch bool  `json:"vikunja_branch,omitempty"`
	CommentID     int64 `json:"comment_id,omitempty"`
	// MessageID is the Gordon-owned message a Vikunja follow-up answers
	// in place of a comment (a do command's inbox row id): such a run has
	// no CommentID.
	MessageID int64 `json:"message_id,omitempty"`
	// CommentKind is the follow-up letter: c, l or r (event.CommentKind*).
	CommentKind string `json:"comment_kind,omitempty"`
	PR          int    `json:"pr,omitempty"`
	HeadSHA     string `json:"head_sha,omitempty"`
	HeadRef     string `json:"head_ref,omitempty"`
	// Episode is a conflict's base and head pair
	// (reconcile_conflicts.conflict_payload's id); for a speculative
	// resolution, its sibling's head in place of the base.
	Episode string `json:"episode,omitempty"`
	// Sibling and SiblingHead mark a PRConflict run that resolves the
	// pull request's head HeadSHA against an earlier sibling pull
	// request's head, not its base, on the side branch SideBranch (its
	// Branch), never pushed to the pull request.
	Sibling     int    `json:"sibling,omitempty"`
	SiblingHead string `json:"sibling_head,omitempty"`
	SideBranch  string `json:"side_branch,omitempty"`
	// Retry is the limit restart this run is (limit_reaper.restart_name),
	// 0 for the original run.
	Retry int `json:"retry,omitempty"`
	// Ops marks a TaskImplement run in the ops mode (the legacy
	// vikunja-ops-* spawners): the task's implementation run, named
	// grdn-<task>-<project>-ops-<short variant>.
	Ops bool `json:"ops,omitempty"`
	// AWSApply marks a TaskImplement run in the aws-apply mode: the
	// task's implementation run, named
	// grdn-<task>-<project>-aws-apply-<short variant>.
	AWSApply bool `json:"aws_apply,omitempty"`
	// AnsibleApply marks a TaskImplement run in the ansible-apply
	// mode: the task's implementation run, named
	// grdn-<task>-<project>-ansible-apply-<short variant>.
	AnsibleApply bool `json:"ansible_apply,omitempty"`
	// Step is a PostMergeSteps run's step, from 1, and Attempt its
	// attempt, from 1 (a step run again after it failed); HeadSHA is the
	// merge commit it runs on.
	Step    int `json:"step,omitempty"`
	Attempt int `json:"attempt,omitempty"`
	// Wake is a wake run's wake (its subtasks settled), from 1.
	Wake int64 `json:"wake,omitempty"`
	// Batch is an alert triage run's batch, from 1.
	Batch int64 `json:"batch,omitempty"`
}

// noTaskNamePrefix starts the name of a run on a pull request with no
// task (a task's lead is TaskRef's). Tasks named with the older pr-
// prefix stay in history, so the name parsers (restart, route, notice)
// accept it too.
const noTaskNamePrefix = "notask"

// workspaceCodeLength is how many hex digits of the workspace's SHA-256
// WorkspaceCode keeps.
const workspaceCodeLength = 8

// WorkspaceCode is the short form of a workspace a task-led pull-request
// run's name carries when the workspace would not let it fit
// MaxNameLength: the first hex digits of the workspace's SHA-256.
func WorkspaceCode(workspace string) string {
	sum := sha256.Sum256([]byte(workspace))
	return hex.EncodeToString(sum[:])[:workspaceCodeLength]
}

// The action words a Task name carries after its task and project, or
// its pull request's workspace.
const (
	implNameKind         = "impl"
	opsNameKind          = "ops"
	awsApplyNameKind     = "aws-apply"
	ansibleApplyNameKind = "ansible-apply"
	discussNameKind      = "discuss"
	followUpNameKind     = "followup"
	conflictNameKind     = "conflict"
	resolveNameKind      = "resolve"
	stepNameKind         = "step"
	wakeNameKind         = "wake"
	triageNameKind       = "triage"
)

// batchDetailPrefix starts an alert triage run's name detail, before its
// batch id.
const batchDetailPrefix = "b"

// wakeDetailPrefix starts a wake run's name detail, before its wake id.
const wakeDetailPrefix = "w"

// commonReviewerName and commonReviewerCode shorten the common reviewer's
// name in a rendered Task name, to save space; Identity.Reviewer and
// everything else the reviewer is matched on (labels, the review-tests
// path, the prompt) keep the full name.
const (
	commonReviewerName = "pr-challenger"
	commonReviewerCode = "challenger"
)

// reviewerCode is how a reviewer's name appears in a rendered Task name.
func reviewerCode(name string) string {
	if name == commonReviewerName {
		return commonReviewerCode
	}
	return name
}

// vendorSeparator ends a variant's vendor prefix (claude-opus, gpt-sol).
const vendorSeparator = "-"

// ShortVariant is a variant as an implementation or discuss run's name
// carries it: without its vendor prefix (claude-opus is opus, gpt-sol is
// sol); a variant with no prefix stays whole. Distinct variants must keep
// distinct short names (dispatch.Config.Validate refuses a collision), or
// their runs of one task would share a name.
func ShortVariant(variant string) string {
	if _, rest, ok := strings.Cut(variant, vendorSeparator); ok && rest != "" {
		return rest
	}
	return variant
}

// Name is the Kelos Task name, or "" for a family that submits no Task;
// a limit restart's is its original's with -retry<n>.
func (i Identity) Name() string {
	suffix := ""
	if i.Retry > 0 {
		suffix = fmt.Sprintf("-retry%d", i.Retry)
	}
	name := i.baseName(suffix)
	if name == "" {
		return ""
	}
	return name + suffix
}

// baseName is the name before suffix, the -retry<n> a restart appends.
func (i Identity) baseName(suffix string) string {
	switch i.Family {
	case TaskImplement:
		return i.taskName(i.implKind(), ShortVariant(i.Variant))
	case TaskDiscuss:
		return i.taskName(discussNameKind, ShortVariant(i.Variant))
	case TaskFollowUp, TaskFollowUpAnswer, TaskFollowUpDiscuss:
		// One name across the three modes, so a task whose labels change
		// between deliveries still deduplicates.
		if i.MessageID != 0 {
			return i.taskName(followUpNameKind, fmt.Sprintf("%s%d", MessageKindCode, i.MessageID))
		}
		return i.taskName(followUpNameKind, fmt.Sprintf("%s%d", FollowUpKindCode(vikunjaFollowUpKind), i.CommentID))
	case PRFollowUp:
		return i.followUpName(suffix)
	case PRReview:
		return i.reviewName(suffix)
	case PRConflict:
		return i.conflictName(suffix)
	case PostMergeSteps:
		return i.stepName()
	case TaskWake, TaskWakeDiscuss:
		// One name across the two modes, as for follow-ups.
		return i.taskName(wakeNameKind, fmt.Sprintf("%s%d", wakeDetailPrefix, i.Wake))
	case AlertTriage:
		return i.taskName(triageNameKind, fmt.Sprintf("%s%d", batchDetailPrefix, i.Batch))
	default:
		return ""
	}
}

// stepName is grdn-<task>-<project>-step<n>-<merge8>, with -a<attempt>
// from the second attempt on.
func (i Identity) stepName() string {
	name := i.taskName(fmt.Sprintf("%s%d", stepNameKind, i.Step), short(i.HeadSHA))
	if i.Attempt > 1 {
		name += fmt.Sprintf("-a%d", i.Attempt)
	}
	return name
}

// implKind is an implementation run's action word: its label mode's,
// else impl.
func (i Identity) implKind() string {
	switch {
	case i.Ops:
		return opsNameKind
	case i.AWSApply:
		return awsApplyNameKind
	case i.AnsibleApply:
		return ansibleApplyNameKind
	default:
		return implNameKind
	}
}

// taskName is a task run's name, <lead>-<project>-<kind>-<detail>.
func (i Identity) taskName(kind, detail string) string {
	lead, ok := i.lead()
	if !ok {
		lead = VikunjaRef(i.TaskID).formerLead()
	}
	return fmt.Sprintf("%s-%s-%s-%s", lead, i.Project, kind, detail)
}

// Branch is the Task's spec.branch, which Kelos serialises Tasks on; ""
// for a Task that clones the Workspace ref (answers, discuss follow-ups,
// reviews).
func (i Identity) Branch() string {
	switch i.Family {
	case TaskImplement, TaskDiscuss, TaskFollowUp, TaskWake:
		return i.TaskBranch()
	case PRConflict:
		if i.SideBranch != "" {
			return i.SideBranch
		}
		return i.HeadRef
	case PRFollowUp:
		return i.HeadRef
	default:
		return ""
	}
}

// reviewName is grdn-<task>-<workspace>-<reviewer>-<pr>-<sha8>, or
// notask-<workspace>-<reviewer>-<pr>-<sha8> (prRunName). The head SHA keeps
// each head's review its own name; the reviewer is shortened
// (reviewerCode) to save space.
func (i Identity) reviewName(suffix string) string {
	detail := fmt.Sprintf("%s-%d-%s", reviewerCode(i.Reviewer), i.PR, short(i.HeadSHA))
	return i.prRunName("", detail, suffix)
}

// vikunjaFollowUpKind is the request kind a Vikunja task comment
// follow-up's name carries to FollowUpKindCode: a Vikunja `/gordon`
// comment is the same kind of request as a GitHub conversation comment.
const vikunjaFollowUpKind = "c"

// MessageKindCode is the code a follow-up's name carries before the id of
// the Gordon-owned message it answers, where a comment's follow-up
// carries cmt: the two ids come from different sequences, and never
// share a name.
const MessageKindCode = "msg"

// followUpKindCodes are the three-letter codes a PR follow-up's name
// gives its request kind (event.CommentKind*'s letters).
var followUpKindCodes = map[string]string{
	"c": "cmt", // a pull-request conversation comment
	"l": "inl", // an inline review comment
	"r": ReviewKindCode,
}

// ReviewKindCode is the code of a review request: the review-round cap
// counts the follow-ups whose name carries it.
const ReviewKindCode = "rev"

// FollowUpKindCode is the code a PR follow-up's name carries for a
// request kind letter; an unknown letter stays as it is.
func FollowUpKindCode(kind string) string {
	if code, ok := followUpKindCodes[kind]; ok {
		return code
	}
	return kind
}

// followUpName is grdn-<task>-<workspace>-followup-<pr>-<code><id>, or
// notask-<workspace>-followup-<pr>-<code><id> (prRunName).
func (i Identity) followUpName(suffix string) string {
	detail := fmt.Sprintf("%d-%s%d", i.PR, FollowUpKindCode(i.CommentKind), i.CommentID)
	return i.prRunName(followUpNameKind, detail, suffix)
}

// conflictName is grdn-<task>-<workspace>-conflict-<pr>-<base8>-<head8>
// (the episode without its route hash, taskLedName) for a run with a
// task's lead (lead). Any other is notask-<hash8>-conflict-<pr>-<base8>-<head8>:
// the route hash, not the workspace, keeps it within MaxNameLength. A
// speculative resolution's (SiblingHead) says resolve instead of
// conflict, its episode's base the sibling's head.
func (i Identity) conflictName(suffix string) string {
	kind := conflictNameKind
	if i.SiblingHead != "" {
		kind = resolveNameKind
	}
	hash, sides, _ := strings.Cut(i.Episode, "-")
	if lead, ok := i.lead(); ok && sides != "" {
		return taskLedName(lead, i.Workspace, kind+"-"+sides, suffix)
	}
	name := fmt.Sprintf("%s-%s-%s", noTaskNamePrefix, hash, kind)
	if sides != "" {
		name += "-" + sides
	}
	return name
}

func short(sha string) string {
	if len(sha) < shortSHALength {
		return sha
	}
	return sha[:shortSHALength]
}

var retrySuffix = regexp.MustCompile(`-retry[0-9]+$`)

// StripRetry removes the limit reaper's -retry<n> suffix from a Task name
// (limit_reaper.py), giving the name of the run it restarted.
func StripRetry(name string) string { return retrySuffix.ReplaceAllString(name, "") }

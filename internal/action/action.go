// Package action defines the external writes a routing decision intends.
// Each action carries a durable key: the same intent always yields the
// same key, so a worker that crashed after an ambiguous write can look the
// key up (and the external marker it leaves) before trying again.
package action

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is what an action does.
type Kind string

const (
	SubmitTask   Kind = "submit-task"
	React        Kind = "react"
	AddLabel     Kind = "add-label"
	RemoveLabel  Kind = "remove-label"
	MarkDone     Kind = "mark-done"
	PostNotice   Kind = "post-notice"
	ConvertDraft Kind = "convert-to-draft"
	// MarkReady marks the target pull request ready for review once a
	// follow-up run on it succeeded, when Gordon drafted it (its draft
	// record) and no other follow-up on it is active or queued; Detail is
	// the run, which the key carries too: once per run (StaleReady, the
	// draft sweep's, also carries the draft record's time).
	MarkReady     Kind = "mark-ready"
	SkippedChecks Kind = "post-skipped-checks"
	// ReviewCheck completes, as failed, the review check its review run
	// left unfinished on the head it reviewed, and posts the notice
	// saying so: Value is "<check>@<head SHA>", Detail
	// "<run>@<the run's end, RFC 3339>" ("" after the @ when unknown).
	// Its key carries the run, so each run's end is its own intent.
	ReviewCheck Kind = "complete-review-check"
	// Assign assigns a task to the user Value unless an agent
	// user already has it.
	Assign Kind = "assign"
	// AssignIfUnassigned assigns a newly created task only while
	// it is still unassigned, in its original project and without a skip label.
	AssignIfUnassigned Kind = "assign-if-unassigned"
	// SyncLabel makes the target carry the Value label of the task
	// Detail names, exactly as created by the configured creator.
	SyncLabel Kind = "sync-label"
	// CancelRun stops a task's implementation runs:
	// queued submissions are cancelled, live Kelos Tasks deleted.
	CancelRun Kind = "cancel-run"
	// RetractRun takes back a task's queued follow-ups, the runs
	// Detail names: each one still waiting for its Task is finished and
	// its submission cancelled; one whose Task exists is left running.
	RetractRun Kind = "retract-run"
	// SupersedeReviews stops the reviews of older heads of the target
	// review run's pull request, by the same reviewer
	// (supersede_reviews.py): queued submissions are cancelled, live
	// Kelos Tasks created before the run's deleted.
	SupersedeReviews Kind = "supersede-reviews"
	// Notify sends a ready pull-request head to ntfy, once, with its
	// delivery bookkept in Gordon's ntfy_sends table, by the target
	// task and the head (pr_ready_notify.py); Value is the head
	// SHA, Detail the head (notice.Head).
	Notify Kind = "notify"
	// MergePullRequest merges the target pull request at the head SHA
	// Value (auto_merge.py); Detail is the task a refusal is
	// reported on.
	MergePullRequest Kind = "merge-pull-request"
	// MergeNow is the owner's merge of the target pull request at the
	// head SHA Value, the one the readiness gate found ready (the merge
	// command); Detail is the task a refusal is reported on, once, for
	// the owner to act on: no scan sends it again.
	MergeNow Kind = "merge-now"
	// TrialMerge merges, on a short-lived branch GitHub deletes again,
	// the head of a sibling's overlapping pull request into the target
	// pull request's head Value, and records whether it merged cleanly;
	// Detail is "<sibling pull request>@<sibling head SHA>" (Trial).
	TrialMerge Kind = "trial-merge"
	// UpdateBranch merges the target pull request's base into its head
	// Value (GitHub's update-branch, pinned to Value) once a sibling's
	// overlapping pull request merged, and records the outcome; Detail
	// is the merged sibling pull request (BranchUpdate).
	UpdateBranch Kind = "update-branch"
	// SiblingResolve starts the speculative resolution of the target
	// pull request's head Value against a ready sibling's head its trial
	// merge conflicted with: a side branch at Value and the run that
	// resolves the conflict on it. SiblingReplay replays a finished one
	// onto the pull request once the sibling merged with that head, or
	// falls back; SiblingDiscard drops one a moved head made stale. Each
	// one's Detail is "<sibling pull request>@<sibling head SHA>"
	// (Speculation).
	SiblingResolve Kind = "sibling-resolve"
	SiblingReplay  Kind = "sibling-replay"
	SiblingDiscard Kind = "sibling-discard"
	// ClosePullRequest closes the target pull request unmerged (a delete
	// command's, once per command: its key ends the action's); one merged
	// or closed already is left as it is.
	ClosePullRequest Kind = "close-pull-request"
	// CreatePushTask creates the task of the push-trigger rule
	// Value for the commit Detail in the target project, with its labels
	// and its agent user, then queues its start command, unless an undone
	// task of the rule exists.
	CreatePushTask Kind = "create-push-task"
	// CreateMajorTask creates the task of a Renovate major update
	// in the target project, for the repository Value; Detail is
	// "<pull request number>:<package>@<target major>". No task is
	// created when one for the package and major exists.
	CreateMajorTask Kind = "create-major-task"
	// SetRelation adds the relation Value ("<relation kind>:<other
	// task>") to the target task, or removes it when Detail is "remove".
	SetRelation Kind = "set-relation"
	// CreateSubtask creates a subtask of the target task in its project
	// and relates them, once per Value (the agent command's key, which
	// the subtask's description carries as its mark); Detail is the
	// subtask's title and HTML description (route.SubtaskSpec, JSON).
	CreateSubtask Kind = "create-subtask"
	// CreateTask creates a task in Gordon alone in the
	// target project, once per Value (the create-task command's key, its
	// create key's), with its labels, agent, relations and the row's
	// typed fields, and queues its first message; Detail is the
	// task as decided (route.NewTaskSpec, JSON).
	CreateTask Kind = "create-task"
	// AskSession posts an ask-lane message to the target Kelos Session
	// and records its reply in the task's transcript, once per Value
	// (the ask's "<task>/<command key>"); Detail is the ask
	// (route.AskSpec, JSON).
	AskSession Kind = "ask-session"
	// ChatSession posts a message to Gordon's global Kelos Session and
	// records the taskless conversation, once per command key.
	ChatSession Kind = "chat-session"
	// ReplaceGlobalSession makes the target, the global chat's Session,
	// one created from the template Detail names (globalsession.Spec,
	// JSON): any other Session of that name is deleted, its end waited
	// for, then the template's created. Value carries the choice's
	// revision, the template and the Session it replaces, so each
	// replacement is its own intent.
	ReplaceGlobalSession Kind = "replace-global-session"
	// RestartSession restarts the target Kelos Session, a chat task's,
	// once per Value (the restart-session command's "<task>/<command
	// key>"): its pod deleted, unless one started after the command was
	// received is running already; Detail is the restart
	// (route.RestartSpec, JSON).
	RestartSession Kind = "restart-session"
	// SetFixSuggestions sets the fix-suggestions flag of the target
	// task's row in Gordon's store to Value (FlagOn or FlagOff), the
	// owner's set-fix-suggestions command, once per command (its key
	// ends the action's).
	SetFixSuggestions Kind = "set-fix-suggestions"
	// SetAgent makes the agent user Value the target task's one agent:
	// every other agent assignee unassigned, Value assigned, then the
	// task's row's agent set to Value. The owner's set-agent command,
	// once per command (its key ends the action's).
	SetAgent Kind = "set-agent"
	// SetMode sets the target task's row's mode and ops target to
	// Value's (route.ModeValue: "do", or "ops:<target>"): the owner's
	// set-mode command, once per command (its key ends the action's).
	SetMode Kind = "set-mode"
	// EditTask writes the fields of the target task's row Detail names
	// (route.TaskEdit, JSON: its title, description, effort and
	// priority), each unless an edit-task of the task queued after it
	// writes that field too: an agent's edit command, once per command
	// (its key ends the action's).
	EditTask Kind = "edit-task"
	// SetResources sets the target task's row's cores and memory
	// choices to Detail's (event.CommandResources, JSON; "" for none):
	// the owner's set-resources command, once per command (its key ends
	// the action's).
	SetResources Kind = "set-resources"
	// ApplyPlan applies the target task's approved plan revision Value:
	// the task adopts its title and brief (the ones it held kept in its
	// plan's record), and for a one-task plan its row takes the resolved
	// agent, effort, cores and memory, then Gordon's own start of it is
	// queued; Detail is the plan's (route.PlanApply, JSON). Once per
	// approved revision: a task has one.
	ApplyPlan Kind = "apply-plan"
	// SetAccount sets the target task's row's subscription account
	// choice to Value ("" for none): the owner's set-account command,
	// once per command (its key ends the action's).
	SetAccount Kind = "set-account"
	// MoveTask moves the target task to the project whose id is
	// Value, the configured project Detail names: its
	// project, then its row's. A move command, once per command (its
	// key ends the action's).
	MoveTask Kind = "move-task"
	// QueueImageBuild queues the image build request Detail (a
	// buildrequest.Request as JSON) on the scheduler: Target is the
	// request's key (BuildKey), Value its id. A request id the scheduler
	// already knows is applied.
	QueueImageBuild Kind = "queue-image-build"
	// CreateBuildTask creates the Kelos Task of an image build's attempt
	// (BuildTask): the target is the Task, Value the build id, Detail the
	// attempt. Made only while the build runs that attempt.
	CreateBuildTask Kind = "create-build-task"
	// DeleteBuildTask deletes the Kelos Task of an image build's attempt
	// (BuildTask) once the build no longer runs it: a cancel, a deadline,
	// a Task no build owns.
	DeleteBuildTask Kind = "delete-build-task"
	// DeleteRunTask deletes the finished Kelos Task of a run a restart
	// command restarts (the target), only while it is still the
	// generation of inbox row Value and finished: never a live Task, nor
	// one created again under the name. A Task already gone is done.
	DeleteRunTask Kind = "delete-run-task"
	// CancelImageBuild cancels the image build Value on the scheduler
	// (the owner's cancel-build command, once per command: its key ends
	// the action's): Target is the build's key (BuildKey), Detail who
	// cancelled it. A build already finished is left as it is.
	CancelImageBuild Kind = "cancel-image-build"
	// WebPush sends the target notification (Notification) to every
	// browser subscribed to the owner's notifications, each at most once
	// unconfirmed (webpush.Executor). The tasks' status trigger queues it
	// (v2 202612170228_web_push), keyed as WebPushNotification keys it.
	WebPush Kind = "web-push"
)

// The values of a SetFixSuggestions action.
const (
	FlagOn  = "on"
	FlagOff = "off"
)

// Target is the object an action writes to.
type Target string

// TaskPrefix starts every target of the task provider (Task,
// TaskProject, TaskComment): its first segment, the provider, is "task".
const TaskPrefix = "task/"

// notificationPrefix starts a notification's target.
const notificationPrefix = "gordon/notification/"

// Notification is the target of the owner's notification id.
func Notification(id int64) Target { return Target(notificationPrefix + strconv.FormatInt(id, 10)) }

// NotificationID is the notification a Notification target names; false
// for any other target.
func NotificationID(t Target) (int64, bool) {
	rest, ok := strings.CutPrefix(string(t), notificationPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == rest
}

// WebPushNotification is the web-push action of notification id, as the
// status trigger queues it.
func WebPushNotification(id int64) Action { return New(WebPush, Notification(id), "") }

// Task is a task target, task/<Gordon id>.
func Task(id int64) Target { return Target(fmt.Sprintf("%s%d", TaskPrefix, id)) }

// TaskProject is a project target, task/project/<project id>.
func TaskProject(id int64) Target { return Target(fmt.Sprintf("%sproject/%d", TaskPrefix, id)) }

// TaskComment is a comment target, task/comment/<id>: only the retired
// kinds that wrote a Vikunja comment had one.
func TaskComment(id int64) Target { return Target(fmt.Sprintf("%scomment/%d", TaskPrefix, id)) }

// PullRequest is a GitHub pull-request target.
func PullRequest(repo string, number int) Target {
	return Target(fmt.Sprintf("github/%s/pull/%d", repo, number))
}

// GitHubComment is a GitHub comment or review target; kind is the
// follow-up letter (c, l, r).
func GitHubComment(repo, kind string, id int64) Target {
	return Target(fmt.Sprintf("github/%s/%s/%d", repo, kind, id))
}

// KelosTask is a Kelos Task target.
func KelosTask(namespace, name string) Target {
	return Target(fmt.Sprintf("kelos/%s/%s", namespace, name))
}

// KelosSession is a Kelos Session target: its own provider, so an ask
// waiting for its turn never holds a slot of the Task writes'.
func KelosSession(namespace, name string) Target {
	return Target(fmt.Sprintf("kelos-session/%s/%s", namespace, name))
}

// BuildKey is an image build key's target: the scheduler's queue of
// image in environment, its own provider (no upstream limit).
func BuildKey(image, environment string) Target {
	return Target(fmt.Sprintf("image-build/%s/%s", image, environment))
}

// Action is one intended write.
type Action struct {
	Key    string `json:"key"`
	Kind   Kind   `json:"kind"`
	Target Target `json:"target"`
	// Value is the label, bucket, reaction or notice kind, the Task name,
	// or the username an assign gives the task; "" when the kind needs
	// none.
	Value string `json:"value,omitempty"`
	// Detail qualifies a notice (the pull request a pr-open or merged
	// notice names, the run or subtask it is about), names the runs a
	// cancel-run stops (comma-separated) or the task a sync-label copies
	// from, or carries a GitHub reaction's subject node id; it is not part
	// of a reaction's key.
	Detail string `json:"detail,omitempty"`
	// After is the key of an action of the same decision that must be
	// done first ("" for none): a start notice waits for its run's submission,
	// a chain's move for the subtask's assignment. When that action is
	// dead-lettered or cancelled, this one is cancelled.
	After string `json:"after,omitempty"`
}

// WaitFor returns a waiting for first: After set to first's key, so
// a.WaitFor(first) runs a once first is done.
func (a Action) WaitFor(first Action) Action {
	a.After = first.Key
	return a
}

// New builds an action and its durable key, kind:target[:value].
func New(kind Kind, target Target, value string) Action {
	key := string(kind) + ":" + string(target)
	if value != "" {
		key += ":" + value
	}
	return Action{Key: key, Kind: kind, Target: target, Value: value}
}

// Notice builds a post-notice action whose key includes the detail, so
// two different notices on one target never collide.
func Notice(target Target, kind, detail string) Action {
	a := New(PostNotice, target, kind)
	if detail != "" {
		a.Key += ":" + detail
		a.Detail = detail
	}
	return a
}

// PushTask is the create-push-task action of a rule's task for a commit:
// its key carries the commit, so each commit's task is its own intent.
func PushTask(project int64, rule, sha string) Action {
	a := New(CreatePushTask, TaskProject(project), rule)
	a.Detail = sha
	a.Key += ":" + sha
	return a
}

// QueueBuild is the queue-image-build action of the request id on the
// key (image, environment), detail its request: its key carries the id,
// so each request is its own intent.
func QueueBuild(image, environment, id, detail string) Action {
	a := New(QueueImageBuild, BuildKey(image, environment), id)
	a.Detail = detail
	return a
}

// CancelBuild is the cancel-image-build action of the cancel-build
// command key on build id of the key (image, environment), by who
// cancels: its key carries the command's, so each command is its own
// intent.
func CancelBuild(image, environment, id, by, key string) Action {
	a := New(CancelImageBuild, BuildKey(image, environment), id)
	a.Detail = by
	a.Key += ":" + key
	return a
}

// MajorTask is the create-major-task action of a pull request's update:
// its key carries the pull request and the update, so each update of a
// decision is its own intent.
func MajorTask(project int64, repository string, number int, key string) Action {
	a := New(CreateMajorTask, TaskProject(project), repository)
	a.Detail = fmt.Sprintf("%d:%s", number, key)
	a.Key += ":" + a.Detail
	return a
}

// Ready is the mark-ready action of the pull request's follow-up run: its
// key carries the run, so each run's end is its own intent and a repeated
// observation of it queues nothing more.
func Ready(repo string, number int, runName string) Action {
	a := New(MarkReady, PullRequest(repo, number), "")
	a.Detail = runName
	a.Key += ":" + runName
	return a
}

// StaleReady is the mark-ready of a draft whose follow-ups all finished
// without one taking effect (lifecycle.DraftSweep): its key carries the
// latest run and the draft record's time, so a sweep queues it once per
// draft, apart from the run's own mark-ready.
func StaleReady(repo string, number int, runName string, draftedAt time.Time) Action {
	a := Ready(repo, number, runName)
	a.Key += ":" + strconv.FormatInt(draftedAt.UnixMicro(), 10)
	return a
}

// UnfinishedReview is the complete-review-check action of a review run
// that ended at ended (RFC 3339, "" when unknown): its key carries the
// check, the head and the run, so a repeated observation of the run's
// end queues nothing more.
func UnfinishedReview(repo string, number int, check, sha, runName, ended string) Action {
	a := New(ReviewCheck, PullRequest(repo, number), check+"@"+sha)
	a.Detail = runName + "@" + ended
	a.Key += ":" + runName
	return a
}

// BuildTask is the create-build-task or delete-build-task action of the
// Task name of an image build's attempt, in namespace: its key carries
// the build id and the attempt, so each attempt's Task is its own intent.
func BuildTask(kind Kind, namespace, name, buildID string, attempt int) Action {
	a := New(kind, KelosTask(namespace, name), buildID)
	a.Detail = strconv.Itoa(attempt)
	a.Key += ":" + a.Detail
	return a
}

// Trial is the trial-merge action of the pull request's head with the
// sibling pull request's head: its key carries both heads, so each pair
// of heads is its own intent.
func Trial(repo string, number int, head string, sibling int, siblingHead string) Action {
	a := New(TrialMerge, PullRequest(repo, number), head)
	a.Detail = fmt.Sprintf("%d@%s", sibling, siblingHead)
	a.Key += ":" + a.Detail
	return a
}

// BranchUpdate is the update-branch action of the pull request's head
// after the sibling pull request merged: its key carries the head and
// the sibling, so each merge a head misses is its own intent.
func BranchUpdate(repo string, number int, head string, sibling int) Action {
	a := New(UpdateBranch, PullRequest(repo, number), head)
	a.Detail = strconv.Itoa(sibling)
	a.Key += ":" + a.Detail
	return a
}

// Speculation is a speculative resolution's action of kind (SiblingResolve,
// SiblingReplay or SiblingDiscard) for the pull request's head and the
// sibling pull request's head: its key carries both heads, so each pair
// of heads is its own intent.
func Speculation(kind Kind, repo string, number int, head string, sibling int, siblingHead string) Action {
	a := New(kind, PullRequest(repo, number), head)
	a.Detail = fmt.Sprintf("%d@%s", sibling, siblingHead)
	a.Key += ":" + a.Detail
	return a
}

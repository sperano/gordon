// Package event defines the typed events Gordon routes and how a raw,
// already authenticated webhook delivery becomes one.
//
// Two keys identify an event. Its delivery key names one transport
// delivery: a redelivery of the same bytes or of the same GitHub delivery
// GUID carries the same key and is a duplicate. Its request key names the
// owner request or state change behind it: a reconciler resend of a
// `/gordon` comment has a new delivery key but the comment's request key,
// while a new `/gordon` comment is a new request even on the same task.
package event

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Source is the webhook source a delivery arrived on.
type Source string

const (
	// SourceTask is the task updates Gordon queues itself (a requeue
	// after a related change, a reconciliation): ParseTaskUpdate.
	SourceTask   Source = "task"
	SourceGitHub Source = "github"
	// SourceWikiComment is the legacy Wiki.js comment poller's dispatch
	// source. Its family is retired, never routed by Gordon.
	SourceWikiComment Source = "wiki-comment"
	// SourceImageBuild is the signed image-build request source: the
	// router queues the manual build its body asks for (route's
	// image-build-manual family).
	SourceImageBuild Source = "image-build"
)

// Kind is the source-qualified event type.
type Kind string

const (
	TaskUpdated         Kind = "task/updated"
	GitHubIssueComment  Kind = "github/issue_comment"
	GitHubReview        Kind = "github/pull_request_review"
	GitHubReviewComment Kind = "github/pull_request_review_comment"
	GitHubPullRequest   Kind = "github/pull_request"
	GitHubCheckRun      Kind = "github/check_run"
	GitHubPush          Kind = "github/push"
)

// Delivery is one webhook request as received, before authentication.
type Delivery struct {
	Source     Source
	Headers    map[string]string
	Body       []byte
	ReceivedAt time.Time
	// InboxID is the inbox row that stores the delivery; 0 for one not
	// stored (a receiver's check, a test).
	InboxID int64
}

// Header returns the delivery's header value, matching the name
// case-insensitively as HTTP does.
func (d Delivery) Header(name string) string {
	if v, ok := d.Headers[name]; ok {
		return v
	}
	for k, v := range d.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// Event is a parsed, authenticated delivery.
type Event struct {
	Source      Source
	Kind        Kind
	Action      string
	DeliveryKey string
	// RequestKey is empty for an event that is no request (a push, a
	// check run).
	RequestKey string
	// Actor is the GitHub login that caused it, or a command's sender.
	Actor string
	// InboxID is the inbox row that stores the delivery (0 for one not
	// stored): the id of a Gordon-owned message, a do command, which names
	// the follow-up run that answers it.
	InboxID int64
	// Synthetic is the kind of command Gordon queued itself
	// (SyntheticHeader), or empty for an owner or agent command.
	Synthetic string
	// OnTask is a task event's task: a task update's, or a command's,
	// which names only the task id (a create-task, on a project, has
	// none).
	OnTask *OnTask
	GitHub *GitHub
	// Alerts is an Alertmanager delivery's notification or batch
	// (SourceAlertmanager).
	Alerts *Alerts
	// Command is a command delivery's command (SourceCommand).
	Command *Command
	// Ask is the agent of the ask Session that sent Command on the
	// owner's behalf (AskCommandHeader, AskOwnerCommands); "" for any
	// other delivery, the owner's own command among them.
	Ask string
	// ReceivedAt is when the delivery was received (Delivery.ReceivedAt),
	// zero for one not stored: the time of the transcript entry a run's
	// prompt quotes before the entry is recorded.
	ReceivedAt time.Time
}

// Scope is the project hint the worker's per-project limit keys on: a
// task update's project or the GitHub repository; "" for neither, and for a
// command, which never waits behind a project's deliveries.
func (e Event) Scope() string {
	switch {
	case e.Command != nil:
		return ""
	case e.OnTask != nil:
		return fmt.Sprintf("%s/project/%d", SourceTask, e.OnTask.Task.ProjectID)
	case e.GitHub != nil:
		return "github/" + e.GitHub.Repository
	}
	return ""
}

// OnTask is the part of a task event Gordon routes on.
type OnTask struct {
	Task Task
	// Synthetic is a task update's requeue or reconciliation: nil on a
	// command.
	Synthetic *Synthetic
}

// Task is a task snapshot, from a delivery or a fresh read.
type Task struct {
	// ID is the task's Gordon id.
	ID int64 `json:"id"`
	// GordonOnly is a task read from its row (worker.RowTasks): every
	// task since Gordon stopped reading Vikunja; ID is its Gordon id.
	GordonOnly bool  `json:"gordon_only,omitempty"`
	ProjectID  int64 `json:"project_id"`
	// Title and Description (HTML) are the task's as it was read: a run's
	// prompt quotes its task row's instead once the row has a description
	// (dispatch.Preparer.Briefs).
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Done        bool     `json:"done"`
	Labels      []string `json:"labels"`
	Assignees   []string `json:"assignees"`
	// Index is the task's number in its project, the chain order.
	Index int64 `json:"index,omitempty"`
	// Relations are the task's related tasks, fresh reads only.
	Relations Relations `json:"relations,omitzero"`
	// CreatedBy is the username of the task's creator, "" when unknown.
	CreatedBy string `json:"created_by,omitempty"`
	// LabelCreators maps each label title to the usernames that created
	// a label of that title on the task (a fresh read only): an auto-merge
	// label counts only when its trusted creator made it.
	LabelCreators map[string][]string `json:"label_creators,omitempty"`
	// Origin is the task row's origin (store.TaskOrigin), "" for none: the
	// router takes only an ask on a chat task (OriginGlobalChat,
	// OriginProjectChat).
	Origin string `json:"origin,omitempty"`
	// Mode is the task row's mode (store.TaskMode), and OpsTarget its ops
	// target (profile.OpsTargets) when Mode is ops: only the owner's web
	// command sets them (CommandSetMode, an ops create-task).
	Mode      string `json:"mode,omitempty"`
	OpsTarget string `json:"ops_target,omitempty"`
	// Account is the task row's subscription account choice, "" for
	// none: set-agent refuses an agent whose runner cannot run it.
	Account string `json:"account,omitempty"`
	// Effort is the task row's effort, "" for none: the task's
	// implementation runs take it instead of their variant's
	// (profile.Request.Effort), refused when the runner no longer takes it.
	Effort string `json:"effort,omitempty"`
}

// OriginGlobalChat is the origin of the one task holding the global chat.
const OriginGlobalChat = "global-chat"

// OriginProjectChat is the origin of a project's chat task: the thread of
// the owner's conversation with the project's ask Session.
const OriginProjectChat = "project-chat"

// HasLabel reports whether the task carries the label title.
func (t Task) HasLabel(title string) bool { return contains(t.Labels, title) }

// LabelBy reports whether the task carries a label titled title that
// creator created.
func (t Task) LabelBy(title, creator string) bool {
	return creator != "" && contains(t.LabelCreators[title], creator)
}

// GitHub is the part of a GitHub delivery Gordon routes on.
type GitHub struct {
	Repository string
	// CommentKind is the request kind letter of the request key and
	// action targets: 'c' issue comment, 'l' inline review comment, 'r'
	// review; 0 otherwise. A follow-up's Task name carries its
	// run.FollowUpKindCode instead.
	CommentKind byte
	CommentID   int64
	// CommentNodeID is the comment's or review's GraphQL node id, which
	// addReaction needs: REST has no reactions on a submitted review.
	CommentNodeID string
	Body          string
	// CommentURL is the comment's or review's html_url; ReviewID is the
	// review an inline comment belongs to (0 otherwise).
	CommentURL string
	ReviewID   int64
	// ReviewCommitID is a submitted review's commit_id: the head it
	// reviewed, one suggestions round per head.
	ReviewCommitID string
	// OnPullRequest is false for an issue_comment on a plain issue.
	OnPullRequest bool
	PullRequest   PullRequest
	// Synthetic is a delivery the worker queued (SyntheticHeader); only
	// one carries ConflictWorkspace, the Workspace whose conflict
	// reconciliation found the conflict.
	Synthetic         bool
	ConflictWorkspace string
	// Resolve is a synthetic speculative resolution's sibling
	// (ActionSiblingResolve); nil on any other delivery.
	Resolve *SiblingResolve
	// CheckRunHeadSHA is a check_run's head_sha: the head whose pull
	// requests the readiness family decides.
	CheckRunHeadSHA string
	// Push is a push delivery's ref, commit and files; nil otherwise.
	Push *Push
}

// SiblingResolve is what a speculative resolution's delivery names: the
// earlier sibling pull request and the head its conflict is resolved
// against.
type SiblingResolve struct {
	Sibling     int
	SiblingHead string
}

// Push is what the push-trigger rules route a push on.
type Push struct {
	// Ref is the pushed ref (refs/heads/<branch>, refs/tags/<tag>).
	Ref string
	// Before is the commit the ref pointed to before the push: all zeros
	// when the push created the ref.
	Before string
	// After is the commit the ref points to after the push: all zeros
	// when the push deleted the ref.
	After string
	// Created and Deleted are the payload's created and deleted flags.
	Created, Deleted bool
	// Pusher is the payload's pusher name ("" when it names none).
	Pusher string
	// Files are the paths the push's commits added, removed or modified,
	// each once, in payload order.
	Files []string
	// Truncated is a payload listing GitHub's maximum of commits: Files
	// may miss what the commits past them changed.
	Truncated bool
}

// branchRefPrefix starts a branch's ref.
const branchRefPrefix = "refs/heads/"

// NoBefore reports a push without a commit to compare with: one that
// created its ref (the created flag, or a before that is empty or all
// zeros).
func (p Push) NoBefore() bool { return p.Created || strings.Trim(p.Before, "0") == "" }

// Valid reports a push with a ref and a full after commit.
func (p Push) Valid() bool { return p.Ref != "" && IsCommitSHA(p.After) }

// Branch is the pushed branch, "" for a ref that is no branch (a tag).
func (p Push) Branch() string {
	b, ok := strings.CutPrefix(p.Ref, branchRefPrefix)
	if !ok {
		return ""
	}
	return b
}

// PullRequest is a GitHub pull-request snapshot, from a delivery or a
// fresh read. An issue_comment delivery carries only its number.
type PullRequest struct {
	Repository string   `json:"repository"`
	Number     int      `json:"number"`
	Title      string   `json:"title,omitempty"`
	URL        string   `json:"url,omitempty"`
	State      string   `json:"state"`
	Draft      bool     `json:"draft"`
	Merged     bool     `json:"merged"`
	Author     string   `json:"author"`
	HeadRef    string   `json:"head_ref"`
	HeadSHA    string   `json:"head_sha"`
	HeadRepo   string   `json:"head_repo"`
	BaseRef    string   `json:"base_ref"`
	Labels     []string `json:"labels"`
	Files      []string `json:"files"`
	// BaseSHA is the PR's base.sha (not the base branch's tip);
	// Mergeable (nil while GitHub computes it) and MergeableState come
	// from a fresh read of the one pull request.
	BaseSHA        string `json:"base_sha,omitempty"`
	Mergeable      *bool  `json:"mergeable,omitempty"`
	MergeableState string `json:"mergeable_state,omitempty"`
	// CreatedAt is when the pull request was opened (a fresh read).
	CreatedAt time.Time `json:"created_at,omitzero"`
	// Body is the pull request's description (a fresh read only: a
	// delivery's is notification data).
	Body string `json:"body,omitempty"`
	// MergeSHA is a merged pull request's merge commit (a fresh read
	// only).
	MergeSHA string `json:"merge_sha,omitempty"`
}

// Conflicting reports a pull request GitHub found in conflict with its
// base (reconcile_conflicts.py: mergeable false, mergeable_state dirty).
func (p PullRequest) Conflicting() bool {
	return p.Mergeable != nil && !*p.Mergeable && p.MergeableState == MergeableDirty
}

// MergeableDirty is GitHub's mergeable_state of a merge conflict.
const MergeableDirty = "dirty"

// PullRequestOpen is GitHub's state of an open pull request.
const PullRequestOpen = "open"

// HasLabel reports whether the pull request carries the label.
func (p PullRequest) HasLabel(name string) bool { return contains(p.Labels, name) }

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// Parse parses an authenticated delivery of a routed source (GitHub,
// Alertmanager or a command; Vikunja is refused); any other source is ErrUnsupported.
func Parse(d Delivery) (Event, error) {
	ev, err := parse(d)
	if err != nil {
		return Event{}, err
	}
	ev.ReceivedAt = d.ReceivedAt
	return ev, nil
}

// parse is Parse without the delivery's received time.
func parse(d Delivery) (Event, error) {
	switch d.Source {
	case SourceGitHub:
		return ParseGitHub(d)
	case SourceTask:
		return ParseTaskUpdate(d.Body)
	case SourceAlertmanager:
		return ParseAlertmanager(d)
	case SourceCommand:
		ev, err := ParseCommand(d.Body)
		if err != nil {
			return Event{}, err
		}
		if err := checkCommandOrigin(d, *ev.Command); err != nil {
			return Event{}, err
		}
		if ev.Ask, err = askAgent(d, *ev.Command); err != nil {
			return Event{}, err
		}
		ev.InboxID = d.InboxID
		ev.Synthetic = d.Header(SyntheticHeader)
		return ev, nil
	default:
		return Event{}, fmt.Errorf("%w: source %q", ErrUnsupported, d.Source)
	}
}

// checkCommandOrigin refuses a command its row's origin may not send:
// a chain, a wake or a plan-run on any row but Gordon's own (SyntheticHeader),
// a move's planning request on any row but an agent's (its planning
// Session's, through Gordon's MCP server), and
// the owner's go or no-go on an agent's proposals from Gordon's own row
// or an agent's (AgentCommandHeader) but an ask's, which sends it for
// the owner (askAgent checks the rest of an ask's row), a comment's
// author from any row but an agent's, a create-task's origin from any
// row but an agent's (checkCreateTaskOrigin), a web-only command or
// an ops create-task from any row but the web app's (checkWebOnly),
// a plan command from Gordon's own row or an agent's (checkPlanOrigin),
// and a planning command from an agent's row or Gordon's but its
// created task's own plan-now (checkPlanningOrigin).
func checkCommandOrigin(d Delivery, c Command) error {
	synthetic, agent := d.Header(SyntheticHeader) != "", d.Header(AgentCommandHeader) != ""
	ask := agent && d.Header(AskCommandHeader) != "" && strings.HasPrefix(c.Key, AskKeyPrefix)
	switch {
	case c.Chain != 0 && !synthetic:
		return fmt.Errorf("%w: only Gordon's own commands take a chain", ErrMalformed)
	case c.Name == CommandWake && !synthetic:
		return fmt.Errorf("%w: only Gordon sends a wake", ErrMalformed)
	case c.Name == CommandPlanRun && !synthetic:
		return fmt.Errorf("%w: only Gordon hands a planning request to a run", ErrMalformed)
	case c.Name == CommandMove && c.PlanRequest != "" && !agent:
		return fmt.Errorf("%w: only a planning Session's move takes a plan request", ErrMalformed)
	case slices.Contains(OwnerSubtaskCommands, c.Name) && (synthetic || agent && !ask):
		return fmt.Errorf("%w: only the owner decides an agent's proposals", ErrMalformed)
	case c.Author != "" && (synthetic || !agent):
		return fmt.Errorf("%w: only an agent's comment takes an author", ErrMalformed)
	}
	if err := checkWebOnly(c, !synthetic && !agent && d.Header(WebCommandHeader) != "" && IsWebKey(c.Key)); err != nil {
		return err
	}
	if err := checkPlanOrigin(c, synthetic, agent); err != nil {
		return err
	}
	if err := checkPlanningOrigin(c, synthetic, agent); err != nil {
		return err
	}
	return checkCreateTaskOrigin(c, agent)
}

package dispatch

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/session"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// Input is everything one run's Task is built from: the run as routed
// (identity and resolved profile), the delivery and the fresh state the
// router decided on, the inbox row that recorded it, and, for a task's
// family, the end of its transcript as transcript.Prompt renders it and
// its row's title and description (nil: the fresh task's stand in).
type Input struct {
	Run        route.Run
	Event      event.Event
	State      route.State
	InboxID    int64
	Transcript string
	Brief      *store.TaskBrief
}

// Data is the template data of a run, a map so that templates read the
// legacy Kelos variable names:
//
//   - every run: name, family, project, project_title, workspace,
//     repository, variant, short_variant (run.ShortVariant: the variant
//     without its vendor prefix, as in an implementation run's
//     name), reviewer, profile, mode, model, effort, branch (the Task's
//     spec.branch), task_branch (the agent branch of the run's task,
//     kelos/task-<Gordon id>, whether or not the run clones it:
//     run.Identity.TaskBranch; "" for a run on a
//     pull request, whose Branch is its head for a follow-up or a
//     conflict run and "" for a review run);
//   - Task families: task (the Gordon id),
//     gordon_only (always true: every task is Gordon's alone, so nothing
//     may read upstream with task), comment, Title (the task row's title), Body
//     (the description for implement, the request comment
//     for follow-ups), description (the task row's), description_format
//     ("HTML", imported, or "Markdown", edited in Gordon: the fresh
//     task's title and HTML description stand in while the row
//     has no description or could not be read), author, Context.comments
//     (always "": no upstream comments are read), Branch,
//     transcript (the end of the task's transcript before this event,
//     oldest first: transcript.Prompt), message ("" but for the
//     follow-up of a Gordon-owned message, a do command: then the
//     message's id, Body its Markdown text (an ask's for the owner
//     framed as its relay: transcript.Relayed), author the owner, and
//     comment unset, so a template that names the comment without
//     asking for the message first fails to build rather than render a
//     comment that does not exist);
//   - GitHub families: Number, Title, URL, Branch (the PR head), Event
//     (issue_comment, pull_request_review_comment, pull_request_review,
//     pull_request), Action, CommentURL, CommentBody and
//     Payload.Comment.ID, Payload.Comment.PullRequestReviewID,
//     Payload.Review.ID, Payload.PullRequest.Head.SHA (and .GetSHA),
//     Payload.PullRequest.Head.Ref, Payload.PullRequest.Base.Ref;
//   - a CI fix (a pr-followup run of run.CIKind, decided on a readiness
//     delivery): its pull request's readiness state stands in for the
//     fresh pull request and its linked task (fixInput), Event is
//     check_run, Action completed, CommentURL the head's checks page and
//     CommentBody the failed checks (route.CIFixText), with no comment
//     or review id;
//   - a thread fix (a pr-followup run of run.ThreadKind, decided on a
//     readiness delivery): the same readiness state (fixInput), Event
//     pull_request_review_thread, Action unresolved, CommentURL the pull
//     request's files page and CommentBody the review-bot threads left
//     unresolved (route.ThreadFixText), with no comment or review id;
//   - pr-conflict, the conflict dispatch's fields: id and ID (the
//     episode), number, title, url, base_ref, base_sha, head_sha; a
//     speculative resolution's (pr-conflict-sibling) also sibling (the
//     earlier sibling pull request's number), sibling_url, sibling_head
//     (the head to merge and resolve against) and side_branch (the
//     Task's branch, at head_sha, which the resolution is pushed to);
//     its head_sha is the identity's, the head the side branch starts at;
//   - runs naming a Gordon task (run.Identity.GordonTaskID: a task's
//     run, or a pull request's run whose head is a task's): gordon_task,
//     that Gordon id, which links the task's page
//     (https://<gordon>/tasks/<gordon_task>) and is the task_id of
//     Gordon's MCP tools. Unset otherwise, so a template naming it
//     fails to build rather than render a link to no task;
//   - runs of a task (the Gordon id in the identity) when the
//     Builder mints MCP tokens: mcp_token, the task's token for Gordon's
//     agent MCP server (internal/mcp), and mcp_token_secret, the name
//     of the Secret holding it under mcp_token_key (MCPTokenSecretKey;
//     a plan run's planning token under MCPPlanTokenSecretKey), which the
//     submitter applies before the run's Task: a template names the
//     Secret in a secretKeyRef rather than render the token into the
//     Task, where whoever reads Tasks or pods reads it. Unset otherwise,
//     so a template naming either fails to build rather than render an
//     empty token or a Secret nobody applies;
//   - runs of a task but post-merge steps: session_id, the Claude Code
//     session id Gordon chose for the task's conversation (session.ID),
//     the same for every run of the task, so a run resumes the session
//     the previous one stored (internal/session);
//   - task-wake, the fired wake's fields (route.State.Wake): wake
//     (route.WakeText, also the Body) and wake_id;
//   - task-plan, its planning request's fields (its plan-run command):
//     plan (route.PlanText, also the Body), and mcp_token its planning
//     token (planData);
//   - alert-triage, the batch's fields (event.AlertBatch, never an
//     alert's free text: the receiver kept none): task (the batch task's
//     Gordon id), batch (its id), alerts (one line per cause key, each
//     in backticks: "- `alert/<alertname>/<namespace>/<target>`", oldest
//     queued first) and causes (the keys, a list);
//   - post-merge-steps, the step's fields from the task's bound steps
//     (route.State.Steps), never from the payload: recipe, args (a list)
//     and args_json (the list as a JSON array), command and command_json
//     (the step's whole command line, post_merge_steps.command's words,
//     the recipe and its arguments, as a list and as a JSON array), step
//     and steps (its position and the merge's step count), attempt,
//     merge_sha and pr (the merged pull request's number).
type Data map[string]any

func (b Builder) data(in Input, proj profile.Project) (Data, error) {
	id, prof := in.Run.Identity, in.Run.Profile
	d := Data{
		"name": in.Run.Name, "family": string(id.Family), "project": proj.Name, "project_title": proj.Title,
		"workspace": proj.Workspace, "repository": proj.Repository, "variant": id.Variant,
		"short_variant": run.ShortVariant(id.Variant),
		"reviewer":      id.Reviewer, "profile": prof.Profile, "mode": string(prof.Mode), "model": prof.Model,
		"effort": prof.Effort, "branch": in.Run.Branch, "Branch": in.Run.Branch, "task_branch": id.TaskBranch(),
	}
	if id.GordonTaskID > 0 {
		d["gordon_task"] = strconv.FormatInt(id.GordonTaskID, 10)
	}
	if b.MCPTokens != nil && id.TaskID > 0 && id.Family != run.PostMergeSteps {
		d["mcp_token"] = b.MCPTokens.Mint(id.TaskID)
		d["mcp_token_secret"], d["mcp_token_key"] = MCPTokenSecret(id.TaskID), MCPTokenSecretKey
	}
	if id.TaskID > 0 && id.Family != run.PostMergeSteps {
		d["session_id"] = session.ID(id.TaskID)
	}
	switch {
	case id.Family == run.PostMergeSteps:
		d["task"] = strconv.FormatInt(id.TaskID, 10)
		return d, stepData(d, in, b.Routing.PostMergeSteps)
	case id.Family == run.AlertTriage:
		return d, alertData(d, in)
	case in.Event.OnTask != nil:
		taskData(d, in, b.Routing.Policy.Owner)
		if slices.Contains(run.WakeFamilies, id.Family) {
			return d, wakeData(d, in)
		}
		if id.Family == run.TaskPlan {
			return d, b.planData(d, in)
		}
	case in.Event.GitHub != nil:
		githubData(d, in)
		if id.Family == run.PRConflict {
			conflictData(d, in)
		}
		if ciFix(id) {
			return d, b.ciData(d, in)
		}
		if threadFix(id) {
			return d, b.threadData(d, in)
		}
	}
	return d, nil
}

// stepData are a post-merge step's fields: its bound step of the
// identity's merge and position, still allowlisted for the project.
func stepData(d Data, in Input, steps profile.PostMergeSteps) error {
	id := in.Run.Identity
	var m *route.StepsMerge
	if in.State.Steps != nil {
		m = in.State.Steps.Merge
	}
	if m == nil || m.SHA != id.HeadSHA || id.Step < 1 || id.Step > len(m.Steps) {
		return refuse(CodeUnknownStep, "step %d of %s", id.Step, id.HeadSHA)
	}
	s := m.Steps[id.Step-1]
	args := s.Args
	if args == nil {
		args = []string{}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return refuse(CodeUnknownStep, "step %d arguments: %v", id.Step, err)
	}
	d["recipe"], d["args"], d["args_json"] = s.Recipe, args, string(raw)
	command := steps.CommandLine(s.Step)
	if raw, err = json.Marshal(command); err != nil {
		return refuse(CodeUnknownStep, "step %d command: %v", id.Step, err)
	}
	d["command"], d["command_json"] = command, string(raw)
	d["step"], d["steps"], d["attempt"] = strconv.Itoa(s.Position), strconv.Itoa(len(m.Steps)), strconv.Itoa(id.Attempt)
	d["merge_sha"], d["pr"] = m.SHA, strconv.Itoa(m.PR)
	return nil
}

// wakeData are a wake run's fields: wake, the Markdown list of what
// happened to each subtask the agent waited for (route.WakeText), which
// is also the run's Body, and wake_id; a run whose fired wake the state
// does not hold is refused, never rendered without it.
func wakeData(d Data, in Input) error {
	w := in.State.Wake
	if w == nil || w.ID == 0 || w.ID != in.Run.Identity.Wake {
		return refuse(CodeUnknownWake, "wake %d of task %d", in.Run.Identity.Wake, in.Run.Identity.TaskID)
	}
	text := route.WakeText(*w)
	d["wake"], d["wake_id"], d["Body"] = text, strconv.FormatInt(w.ID, 10), text
	return nil
}

// conflictData are the conflict dispatch's fields
// (reconcile_conflicts.conflict_payload), from the fresh pull request.
func conflictData(d Data, in Input) {
	pr := in.Event.GitHub.PullRequest
	if in.State.PullRequest != nil {
		pr = *in.State.PullRequest
	}
	d["id"], d["ID"] = in.Run.Identity.Episode, in.Run.Identity.Episode
	d["number"], d["title"], d["url"] = strconv.Itoa(pr.Number), pr.Title, pr.URL
	d["base_ref"], d["base_sha"], d["head_sha"] = pr.BaseRef, pr.BaseSHA, pr.HeadSHA
	if id := in.Run.Identity; id.SiblingHead != "" {
		d["sibling"], d["sibling_head"], d["side_branch"] = strconv.Itoa(id.Sibling), id.SiblingHead, id.SideBranch
		d["sibling_url"] = fmt.Sprintf("https://github.com/%s/pull/%d", pr.Repository, id.Sibling)
		d["head_sha"] = id.HeadSHA
	}
}

// formatNames name a description's format in a prompt.
var formatNames = map[store.DescriptionFormat]string{store.FormatHTML: "HTML", store.FormatMarkdown: "Markdown"}

// taskData are a task family's fields; owner is the author of a
// Gordon-owned message, which only the owner sends: an ask's for the
// owner (event.Event.Ask) is quoted as its relay (transcript.Relayed).
func taskData(d Data, in Input, owner string) {
	v, id := in.Event.OnTask, in.Run.Identity
	// The task's row is authoritative for its title and description
	// (in.Brief); without one the fresh task is, an emptied description
	// included, and the delivery's copy stands in only without that.
	task := v.Task
	if in.State.Task != nil {
		task = *in.State.Task
	}
	title, description, format := task.Title, task.Description, store.FormatHTML
	if b := in.Brief; b != nil {
		title, description, format = b.Title, b.Description.Text, b.Description.Format
	}
	d["task"], d["gordon_only"] = strconv.FormatInt(id.TaskID, 10), true
	d["Title"], d["description"], d["Body"] = title, description, description
	d["description_format"] = formatNames[format]
	d["comment"], d["author"], d["message"] = "", "", ""
	if c := in.Event.Command; c != nil && c.Name == event.CommandDo && id.Family == run.TaskFollowUp {
		// A do's follow-up quotes the message on its own.
		delete(d, "comment")
		d["message"] = strconv.FormatInt(id.MessageID, 10)
		d["author"], d["Body"] = owner, c.Text
		if in.Event.Ask != "" {
			// The ask's words for the owner, never quoted as the owner's.
			d["Body"] = transcript.Relayed(in.Event.Ask, c.Text)
		}
	}
	d["Context"] = map[string]any{"comments": ""}
	d["transcript"] = in.Transcript
}

func githubData(d Data, in Input) {
	gh := in.Event.GitHub
	pr := gh.PullRequest
	if in.State.PullRequest != nil {
		pr = *in.State.PullRequest
	}
	d["Number"] = strconv.Itoa(pr.Number)
	d["Title"], d["URL"], d["Branch"] = pr.Title, pr.URL, pr.HeadRef
	d["Event"] = strings.TrimPrefix(string(in.Event.Kind), "github/")
	d["Action"] = in.Event.Action
	d["CommentURL"], d["CommentBody"] = gh.CommentURL, gh.Body
	comment := map[string]any{"ID": "", "PullRequestReviewID": ""}
	review := map[string]any{"ID": ""}
	switch gh.CommentKind {
	case event.CommentKindIssue, event.CommentKindInline:
		comment["ID"] = strconv.FormatInt(gh.CommentID, 10)
		if gh.ReviewID > 0 {
			comment["PullRequestReviewID"] = strconv.FormatInt(gh.ReviewID, 10)
		}
	case event.CommentKindReview:
		review["ID"] = strconv.FormatInt(gh.CommentID, 10)
	}
	d["Payload"] = map[string]any{
		"Comment": comment, "Review": review,
		"PullRequest": map[string]any{
			// GetSHA is go-github's accessor, which the legacy review
			// Task name slices.
			"Head": map[string]any{"SHA": pr.HeadSHA, "GetSHA": pr.HeadSHA, "Ref": pr.HeadRef},
			"Base": map[string]any{"Ref": pr.BaseRef},
		},
	}
}

// quotesTask reports a family whose Task quotes its task.
func quotesTask(f run.Family) bool {
	switch f {
	case run.TaskImplement, run.TaskFollowUp, run.TaskWake, run.TaskPlan:
		return true
	}
	return false
}

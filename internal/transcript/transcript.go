// Package transcript projects a decided delivery onto its task's
// transcript (nextgen Gordon M1.3): the messages it carries, each with its
// source, author and kind. Run and subtask events are not here: the store
// records them from the runs and task rows themselves (migration v2 0004).
//
// Only configured projects get entries: a Vikunja task of a configured
// project, or an agent pull request (an allowed author's
// agent branch, run.ParseBranch) of a configured repository. Message bodies
// come from the delivery: a comment's text is what was posted, which no
// fresh read would make more current. A task's title and description come
// from the fresh task when the decision read it.
package transcript

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Review verdicts, a review_verdict entry's detail: what the review bot's
// patterns (profile.Bot) find in its review.
const (
	VerdictBlocking    = "blocking"
	VerdictSuggestions = "suggestions"
	VerdictApprove     = "approve"
	// VerdictUnknown is a review whose bot pattern does not compile.
	VerdictUnknown = "unknown"
)

// Pull request events, a pr_event entry's detail.
const (
	PROpened   = "opened"
	PRReopened = "reopened"
	PRMerged   = "merged"
	PRClosed   = "closed"
)

// GitHub actions that post a message; another action (an edit, a
// deletion) adds nothing.
const (
	actionCreated   = "created"
	actionSubmitted = "submitted"
	actionClosed    = "closed"
)

// Of is what the delivery ev, decided as dec with the fresh state st,
// adds to its task's transcript under the trusted configuration cfg.
// Only a command's entries read the decision: a command that did nothing
// says so (refusal).
func Of(cfg profile.Config, ev event.Event, st route.State, dec route.Decision) store.Transcript {
	switch {
	case ev.Command != nil:
		return command(cfg, ev, st, dec)
	case ev.Vikunja != nil:
		return vikunja(cfg, ev, st)
	case ev.GitHub != nil:
		return github(cfg, ev, st)
	}
	return store.Transcript{}
}

// vikunja is a comment's or a created task's entry.
func vikunja(cfg profile.Config, ev event.Event, st route.State) store.Transcript {
	t := ev.Vikunja.Task
	if st.Task != nil && st.Task.ID == t.ID {
		t = *st.Task
	}
	if _, ok := cfg.Project(t.ProjectID); !ok {
		return store.Transcript{}
	}
	var e store.TranscriptEntry
	switch ev.Kind {
	case event.VikunjaTaskCreated:
		e = TaskCreated(cfg, t, ev.Actor)
		e.Key = ev.DeliveryKey
	case event.VikunjaTaskCommentCreated:
		c := ev.Vikunja.Comment
		e = Comment(cfg, t.ID, c.ID, ev.Actor, c.Body)
		e.Key = ev.RequestKey
	default:
		return store.Transcript{}
	}
	return store.Transcript{Entries: []store.TranscriptEntry{e}}
}

// TaskCreated is the task_created entry of Vikunja task t (its key aside):
// by its creator (actor when Vikunja names none), detail its title, body
// its description. The Vikunja import records the same entry for a task
// created before the transcript, under the key a task.created delivery
// would have (TaskCreatedKey).
func TaskCreated(cfg profile.Config, t event.Task, actor string) store.TranscriptEntry {
	e := store.TranscriptEntry{TaskID: t.ID, Source: store.SourceVikunja, Kind: store.KindTaskCreated,
		Author: actor, Detail: t.Title, Body: t.Description, Ref: taskURL(cfg, t.ID, "")}
	if t.CreatedBy != "" {
		e.Author = t.CreatedBy
	}
	return e
}

// Comment is the entry of Vikunja comment id on task by author (its key
// aside): its kind by author, an agent reply Gordon's user posted for an
// agent read as that agent's. The import records the same entry under
// the key the comment's delivery would have (CommentKey).
func Comment(cfg profile.Config, task, id int64, author, body string) store.TranscriptEntry {
	e := store.TranscriptEntry{TaskID: task, Source: store.SourceVikunja, Kind: vikunjaKind(cfg, author),
		Author: author, Body: body, Ref: taskURL(cfg, task, fmt.Sprintf("#comment-%d", id))}
	if agent, ok := notice.AgentReplyBy(author, cfg.Policy.VikunjaServiceUser, body); ok {
		// Gordon's user posted it for the agent (the MCP server).
		e.Kind, e.Author = store.KindAgentReply, agent
	}
	return e
}

// TaskCreatedKey is the transcript key of a Vikunja task's creation: its
// task.created delivery's key.
func TaskCreatedKey(task int64) string { return fmt.Sprintf("vikunja/task.created/%d", task) }

// CommentKey is the transcript key of a Vikunja comment: its delivery's
// request key.
func CommentKey(id int64) string { return commentKeyPrefix + strconv.FormatInt(id, 10) }

// commentKeyPrefix starts a Vikunja comment's key, its id follows.
const commentKeyPrefix = "vikunja/comment/"

// vikunjaKind classifies a Vikunja comment by its author.
func vikunjaKind(cfg profile.Config, author string) store.TranscriptKind {
	p := cfg.Policy
	switch {
	case author != "" && author == p.VikunjaOwner:
		return store.KindOwnerMessage
	case author != "" && author == p.VikunjaServiceUser:
		return store.KindNotice
	case cfg.IsAgent(author):
		return store.KindAgentReply
	}
	return store.KindComment
}

// taskURL links a Vikunja task (and fragment), "" without a web base.
func taskURL(cfg profile.Config, id int64, fragment string) string {
	if cfg.Policy.VikunjaWebURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/tasks/%d%s", cfg.Policy.VikunjaWebURL, id, fragment)
}

// github is a pull request comment's, review's or event's entry, and the
// link of an agent pull request whose head branch the delivery or the
// fresh state names. A reconciled delivery (synthetic) counts as the
// webhook it stands for: both carry the same request key, the entry's.
func github(cfg profile.Config, ev event.Event, st route.State) store.Transcript {
	gh := ev.GitHub
	if !gh.OnPullRequest {
		return store.Transcript{}
	}
	if _, ok := cfg.PRProject(gh.Repository); !ok {
		return store.Transcript{}
	}
	pr := gh.PullRequest
	if st.PullRequest != nil && st.PullRequest.Number == pr.Number {
		pr = *st.PullRequest
	}
	var out store.Transcript
	taskID, linked := agentTask(cfg, pr, st)
	if linked {
		out.Links = []store.PRLink{{Repository: gh.Repository, Number: pr.Number, TaskID: taskID,
			MergeSHA: mergeSHA(pr)}}
	}
	e := store.TranscriptEntry{TaskID: taskID, Repository: gh.Repository, Number: pr.Number,
		Source: store.SourceGitHub, Author: ev.Actor, Key: ev.RequestKey}
	switch {
	case ev.Kind == event.GitHubPullRequest && linked:
		if !prEvent(&e, ev.Action, gh.PullRequest.Merged || pr.Merged) {
			return out
		}
		e.Ref = pr.URL
	case comment(ev):
		e.Kind, e.Detail, e.Body, e.Ref = githubKind(cfg, ev), verdict(cfg, ev), gh.Body, gh.CommentURL
		e.ReviewKey = reviewKey(gh)
	default:
		return out
	}
	out.Entries = []store.TranscriptEntry{e}
	return out
}

// mergeSHA is the merge commit of pr when merged and the fresh read gave
// a full commit SHA, else "": what pull_request_merges takes.
func mergeSHA(pr event.PullRequest) string {
	if !pr.Merged || !mergeCommit.MatchString(pr.MergeSHA) {
		return ""
	}
	return pr.MergeSHA
}

// mergeCommit is a full commit SHA, as pull_request_merges.merge_sha holds.
var mergeCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// reviewKey is the request key of the review an inline comment was
// posted in, "" for any other comment.
func reviewKey(gh *event.GitHub) string {
	if gh.CommentKind != event.CommentKindInline || gh.ReviewID <= 0 {
		return ""
	}
	return event.CommentRequestKey(gh.Repository, event.CommentKindReview, gh.ReviewID)
}

// agentTask is the Vikunja task of an agent pull request: an allowed
// author's on an agent branch, as the router links them (pr-open,
// merge-close). A kelos/task-<id> branch names the task's Gordon id: it
// links only once the decision read that task (the fresh task or the
// pull request's linked task), whose Vikunja id it gives. A delivery
// without the head branch (an issue comment), or whose task is unread,
// links nothing; its entry finds the task through an earlier link.
func agentTask(cfg profile.Config, pr event.PullRequest, st route.State) (int64, bool) {
	ref, ok := run.ParseBranch(pr.HeadRef)
	if !ok || !slices.Contains(cfg.Policy.PullRequestAuthors, pr.Author) {
		return 0, false
	}
	switch {
	case !ref.Gordon:
		return ref.ID, true
	case st.Task != nil && ref.Matches(st.Task.ID, st.Task.GordonID):
		return st.Task.ID, true
	case st.PRTask != nil && st.PRTask.Ref == ref && st.PRTask.ID > 0:
		return st.PRTask.ID, true
	}
	return 0, false
}

// prEvent fills a pull request event's kind and detail; false for an
// action that is no event of the transcript (a push, a label).
func prEvent(e *store.TranscriptEntry, action string, merged bool) bool {
	e.Kind = store.KindPREvent
	switch {
	case action == PROpened || action == PRReopened:
		e.Detail = action
	case action == actionClosed && merged:
		e.Detail = PRMerged
	case action == actionClosed:
		e.Detail = PRClosed
	default:
		return false
	}
	return true
}

// comment reports a posted comment or a submitted review.
func comment(ev event.Event) bool {
	switch ev.Kind {
	case event.GitHubIssueComment, event.GitHubReviewComment:
		return ev.Action == actionCreated
	case event.GitHubReview:
		return ev.Action == actionSubmitted
	}
	return false
}

// githubKind classifies a GitHub comment or review: the owner's, a review
// bot's review, an allowed pull request author's (an agent or Gordon's
// App; with a personal access token an agent posts as the owner, so its
// replies read as the owner's), anyone else's.
func githubKind(cfg profile.Config, ev event.Event) store.TranscriptKind {
	p := cfg.Policy
	switch {
	case ev.Actor != "" && ev.Actor == p.GitHubOwner:
		return store.KindOwnerMessage
	case ev.GitHub.CommentKind == event.CommentKindReview && reviewBot(cfg, ev.Actor) != nil:
		return store.KindReviewVerdict
	case slices.Contains(p.PullRequestAuthors, ev.Actor):
		return store.KindAgentReply
	}
	return store.KindComment
}

// verdict is a review bot's review's verdict, "" for any other entry.
func verdict(cfg profile.Config, ev event.Event) string {
	if githubKind(cfg, ev) != store.KindReviewVerdict {
		return ""
	}
	bot := reviewBot(cfg, ev.Actor)
	body := ev.GitHub.Body
	blocking, err := matches(bot.FindingsPattern, body)
	if err != nil {
		return VerdictUnknown
	}
	if blocking {
		return VerdictBlocking
	}
	suggestions, err := matches(bot.SuggestionsPattern, body)
	switch {
	case err != nil:
		return VerdictUnknown
	case suggestions:
		return VerdictSuggestions
	}
	return VerdictApprove
}

func reviewBot(cfg profile.Config, login string) *profile.Bot {
	for i, b := range cfg.Policy.ReviewBots {
		if b.Login == login {
			return &cfg.Policy.ReviewBots[i]
		}
	}
	return nil
}

// matches reports whether pattern (none: never) matches body.
func matches(pattern, body string) (bool, error) {
	if pattern == "" {
		return false, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, err
	}
	return re.MatchString(body), nil
}

// Package transcript projects a decided delivery onto its task's
// transcript (nextgen Gordon M1.3): the messages it carries, each with its
// source, author and kind. Run and subtask events are not here: the store
// records them from the runs and task rows themselves (migration v2 0004).
//
// Only configured projects get entries: a Vikunja task of a configured
// project, or an agent pull request (an allowed author's
// kelos/vikunja-<task> branch) of a configured repository. Message bodies
// come from the delivery: a comment's text is what was posted, which no
// fresh read would make more current. A task's title and description come
// from the fresh task when the decision read it.
package transcript

import (
	"fmt"
	"regexp"
	"slices"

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
	e := store.TranscriptEntry{TaskID: t.ID, Source: store.SourceVikunja, Author: ev.Actor}
	switch ev.Kind {
	case event.VikunjaTaskCreated:
		e.Key, e.Kind, e.Detail, e.Body = ev.DeliveryKey, store.KindTaskCreated, t.Title, t.Description
		if t.CreatedBy != "" {
			e.Author = t.CreatedBy
		}
		e.Ref = taskURL(cfg, t.ID, "")
	case event.VikunjaTaskCommentCreated:
		c := ev.Vikunja.Comment
		e.Key, e.Kind, e.Body = ev.RequestKey, vikunjaKind(cfg, ev.Actor), c.Body
		if agent, ok := notice.AgentReplyBy(ev.Actor, cfg.Policy.VikunjaServiceUser, c.Body); ok {
			// Gordon's user posted it for the agent (the MCP server).
			e.Kind, e.Author = store.KindAgentReply, agent
		}
		e.Ref = taskURL(cfg, t.ID, fmt.Sprintf("#comment-%d", c.ID))
	default:
		return store.Transcript{}
	}
	return store.Transcript{Entries: []store.TranscriptEntry{e}}
}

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
	taskID, linked := agentTask(cfg, pr)
	if linked {
		out.Links = []store.PRLink{{Repository: gh.Repository, Number: pr.Number, TaskID: taskID}}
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
	default:
		return out
	}
	out.Entries = []store.TranscriptEntry{e}
	return out
}

// agentTask is the task of an agent pull request: an allowed author's on
// a kelos/vikunja-<task> branch, as the router links them (pr-open,
// merge-close). A delivery without the head branch (an issue comment)
// links nothing; its entry finds the task through an earlier link.
func agentTask(cfg profile.Config, pr event.PullRequest) (int64, bool) {
	id, ok := run.TaskIDFromBranch(pr.HeadRef)
	if !ok || id < 1 || !slices.Contains(cfg.Policy.PullRequestAuthors, pr.Author) {
		return 0, false
	}
	return id, true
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

package route

import (
	"errors"
	"regexp"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// GitHub routing reasons.
const (
	ReasonRepositoryNotConfigured = "repository-not-configured"
	ReasonNotAPullRequest         = "not-a-pull-request"
	ReasonAuthorNotAllowed        = "pull-request-author-not-allowed"
	ReasonPullRequestClosed       = "pull-request-closed"
	ReasonActionNotRouted         = "action-not-routed"
	// ReasonBadBotPattern refuses a review bot's review whose configured
	// pattern does not compile, instead of panicking on the delivery.
	ReasonBadBotPattern = "review-bot-pattern-invalid"
)

// requestActions are the comment and review actions that carry a request.
var requestActions = map[event.Kind]string{
	event.GitHubIssueComment:  "created",
	event.GitHubReviewComment: "created",
	event.GitHubReview:        "submitted",
}

// prComment routes a PR follow-up request: the owner's `/gordon` or
// implicit comment, inline comment or review, or a review bot's findings
// (followupspawners.yaml).
func (r Router) prComment(ev event.Event, st State, led Ledger) Decision {
	proj, owner, gate, ok := r.prCommentGate(ev, st, led)
	if !ok {
		return gate
	}
	return r.prFollowUp(ev, st, led, proj, owner)
}

// prCommentGate returns the project of a PR follow-up request and
// whether the owner sent it, or false and the decision of an event that
// is no request to act on, or of a request refused, retried or already
// handled.
func (r Router) prCommentGate(ev event.Event, st State, led Ledger) (profile.Project, bool, Decision, bool) {
	gh := ev.GitHub
	proj, ok := r.Config.PRProject(gh.Repository)
	switch {
	case !ok:
		return proj, false, Decision{Outcome: Ignore, Reason: ReasonRepositoryNotConfigured}, false
	case requestActions[ev.Kind] != ev.Action:
		return proj, false, Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}, false
	case !gh.OnPullRequest:
		return proj, false, Decision{Outcome: Ignore, Reason: ReasonNotAPullRequest}, false
	}
	owner, why := r.classify(ev, st)
	if why != "" {
		return proj, owner, Decision{Outcome: classifiedOutcome(why), Reason: why}, false
	}
	if led.HandledRequest(ev.RequestKey) {
		return proj, owner, Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}, false
	}
	if st.PullRequest == nil {
		return proj, owner, Decision{Outcome: Retry, Reason: ReasonStateUnavailable}, false
	}
	if owner && !isRequest(gh.Body, r.Config.Policy.Trigger, false) {
		if o, why := r.implicitGate(ev, st); why != "" {
			return proj, owner, Decision{Outcome: o, Reason: why}, false
		}
	}
	return proj, owner, Decision{}, true
}

// classifiedOutcome is the outcome of an event classify finds no request
// for reason why.
func classifiedOutcome(why string) Outcome {
	switch why {
	case ReasonNotOwner, ReasonBadBotPattern:
		return Reject
	case ReasonStateUnavailable:
		return Retry
	}
	return Ignore
}

// prFollowUp decides the follow-up run of a PR request that passed
// prCommentGate.
func (r Router) prFollowUp(ev event.Event, st State, led Ledger, proj profile.Project, owner bool) Decision {
	gh := ev.GitHub
	fd := r.family(run.PRFollowUp, proj.Name)
	pr := *st.PullRequest
	variant, ok := r.prRunVariant(&fd, gh.PullRequest, st)
	if !ok {
		return Decision{Families: []FamilyDecision{fd}}
	}
	kind := string(gh.CommentKind)
	id := run.Identity{Family: run.PRFollowUp, Project: proj.Name, Workspace: proj.Workspace, Variant: variant,
		PR: pr.Number, CommentKind: kind, CommentID: gh.CommentID, HeadRef: pr.HeadRef,
		GordonTaskID: prGordonID(st)}
	_, dupName, dup := existing(led, id)
	if !dup && !owner && r.capsOn() {
		if st.History == nil {
			fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
			return Decision{Families: []FamilyDecision{fd}}
		}
		if r.roundCap(&fd, ev, st.History, led, proj) {
			return Decision{Families: []FamilyDecision{fd}}
		}
	}
	if rn, _, ok := r.submit(&fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: profile.ModeFollowUp,
		Effort: st.PRTask.Effort}); ok {
		r.followUpWrites(&fd, owner, gh, pr, rn.Name)
	} else if fd.Outcome == Duplicate {
		r.recoverWrites(&fd, owner, gh, pr, dupName)
	}
	return Decision{Families: []FamilyDecision{fd}}
}

// classify tells an owner request (true) from a bot's findings (false);
// a non-empty reason means the event is no request.
func (r Router) classify(ev event.Event, st State) (bool, string) {
	p, gh := r.Config.Policy, ev.GitHub
	if isRequest(gh.Body, p.Trigger, false) {
		if ev.Actor != p.GitHubOwner {
			return false, ReasonNotOwner
		}
		return true, ""
	}
	if r.implicitCandidate(prCommentOf(ev)) {
		return true, "" // gated on the fresh pull request by implicitGate
	}
	if ev.Kind != event.GitHubReview {
		return false, ReasonNotARequest
	}
	for _, bot := range p.ReviewBots {
		if bot.Login != ev.Actor {
			continue
		}
		if why := r.botRequest(bot, gh, st); why != ReasonNotARequest {
			return false, why
		}
	}
	return false, ReasonNotARequest
}

// errInlineUnread is a bodyless review whose inline comments were not
// read.
var errInlineUnread = errors.New("review inline comments unread")

// implicitGate checks an owner comment without the trigger against the
// fresh pull request (ImplicitGitHubRequest). One that is no request is
// ignored silently: no 👀, unlike a `/gordon` comment.
func (r Router) implicitGate(ev event.Event, st State) (Outcome, string) {
	ok, err := r.ImplicitGitHubRequest(prCommentOf(ev), *st.PullRequest, func() (bool, error) {
		if st.ReviewInline == nil {
			return false, errInlineUnread
		}
		return *st.ReviewInline, nil
	})
	switch {
	case err != nil:
		return Retry, ReasonStateUnavailable
	case !ok:
		return Ignore, ReasonNotARequest
	}
	return "", ""
}

func prCommentOf(ev event.Event) PRComment {
	gh := ev.GitHub
	return PRComment{Author: ev.Actor, Body: gh.Body, Kind: gh.CommentKind, ReviewID: gh.ReviewID}
}

// botRequest is "" when the bot's review carries findings it acts on.
// Suggestions count only on a pull request whose linked task has the
// fix-suggestions flag on, read with the fresh pull request: while either
// is unavailable, a suggestions review waits for them instead of being
// dropped.
func (r Router) botRequest(bot profile.Bot, gh *event.GitHub, st State) string {
	optIn, known := false, false
	if st.PullRequest != nil && st.PRTask != nil {
		ref, _ := LinkedTask(*st.PullRequest)
		known = st.PRTask.Ref == ref
		optIn = known && st.PRTask.suggestionsOn()
	}
	found, err := botFindings(bot, gh.Body, optIn || !known)
	switch {
	case err != nil:
		return ReasonBadBotPattern
	case !found:
		return ReasonNotARequest
	case known:
		return ""
	}
	if findings, _ := matches(bot.FindingsPattern, gh.Body); findings {
		return ""
	}
	return ReasonStateUnavailable
}

func botFindings(bot profile.Bot, body string, fixSuggestions bool) (bool, error) {
	found, err := matches(bot.FindingsPattern, body)
	if err != nil || found || !fixSuggestions || bot.SuggestionsPattern == "" {
		return found, err
	}
	return matches(bot.SuggestionsPattern, body)
}

func matches(pattern, text string) (bool, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, err
	}
	return re.MatchString(text), nil
}

// prRunVariant checks the fresh pull request (prGate) and picks the
// variant of a run on it from its linked task (PRVariant).
func (r Router) prRunVariant(fd *FamilyDecision, sent event.PullRequest, st State) (string, bool) {
	pr := *st.PullRequest
	if !r.prGate(fd, sent, pr) {
		return "", false
	}
	t, ok := prTask(fd, pr, st)
	if !ok {
		return "", false
	}
	return r.PRVariant(t), true
}

// prGate checks the fresh pull request: an allowed author's, still open.
func (r Router) prGate(fd *FamilyDecision, sent, pr event.PullRequest) bool {
	p := r.Config.Policy
	switch {
	case !slices.Contains(p.PullRequestAuthors, pr.Author):
		fd.Outcome, fd.Reason = Reject, ReasonAuthorNotAllowed
		return false
	case pr.State != event.PullRequestOpen:
		fd.Outcome, fd.Reason = Ignore, ReasonPullRequestClosed
		if sent.State == "" || sent.State == event.PullRequestOpen {
			fd.Outcome = Stale
		}
		return false
	}
	return true
}

// recoverWrites replays the follow-up writes of a request whose run
// exists but which the ledger has not recorded as handled: a worker that
// crashed after submitting the Task. Their durable keys make the replay
// idempotent. The draft writes replay only while the run is active: a
// finished run has already marked the PR ready, and drafting it again
// would leave it a draft nobody undoes. Any replayed write makes the
// outcome Act, keeping the duplicate reason.
func (r Router) recoverWrites(fd *FamilyDecision, owner bool, gh *event.GitHub, pr event.PullRequest, name string) {
	if fd.Reason != ReasonRunActive {
		name = ""
	}
	r.followUpWrites(fd, owner, gh, pr, name)
	if len(fd.Actions) > 0 {
		fd.Outcome = Act
	}
}

// followUpWrites adds the reactor's writes: 👀 on an owner request, and
// the conversion of the pull request to a draft for the run draftFor
// ("" drafts nothing) when it is not one already
// (github_reactor.GitHub.draft, without its label). The conversion
// names its run (Detail): it records its draft as Gordon's for that run's
// end to mark ready, and drafts nothing once the run has finished.
// The 👀 is GraphQL addReaction on the comment's or review's node id, its
// Detail (REST has no reactions on a submitted review), as
// github_reactor.py does; a delivery without a node id gets none, as in
// legacy.
func (r Router) followUpWrites(fd *FamilyDecision, owner bool, gh *event.GitHub, pr event.PullRequest, draftFor string) {
	if owner && gh.CommentNodeID != "" {
		target := action.GitHubComment(gh.Repository, string(gh.CommentKind), gh.CommentID)
		react := action.New(action.React, target, reactionEyes)
		react.Detail = gh.CommentNodeID
		fd.Actions = append(fd.Actions, react)
	}
	if draftFor != "" && !pr.Draft {
		convert := action.New(action.ConvertDraft, action.PullRequest(gh.Repository, pr.Number), "")
		convert.Detail = draftFor
		fd.Actions = append(fd.Actions, convert)
	}
}

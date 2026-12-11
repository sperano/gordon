package route

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// KelosNamespace is where agent Tasks run.
const KelosNamespace = "kelos-agents"

// Reasons shared by several families.
const (
	ReasonRedelivery       = "redelivery"
	ReasonRequestHandled   = "request-handled"
	ReasonRunActive        = "run-active"
	ReasonRunExists        = "run-exists"
	ReasonStateUnavailable = "state-unavailable"
	ReasonNotARequest      = "not-a-request"
	ReasonNotOwner         = "not-owner"
	ReasonNotRouted        = "family-not-routed"
	ReasonRetired          = "family-retired"
	ReasonKelosOwned       = "kelos-owned"
	ReasonMalformed        = "malformed"
	ReasonUnsupported      = "unsupported-event"
	// ReasonNameTooLong refuses a run whose Task name exceeds
	// run.MaxNameLength: Kelos could not label the Task with it.
	ReasonNameTooLong = "task-name-too-long"
)

// Router decides deliveries. It holds only trusted configuration.
type Router struct {
	Config profile.Config
	Keys   auth.Keys
	// Cores and Memory are the trusted dispatch configuration's choice
	// names. NewTask refuses a named choice absent from either map.
	Cores  map[string]int
	Memory map[string]string
}

// Decide authenticates, parses and routes one delivery.
func (r Router) Decide(d event.Delivery, st State, led Ledger) Decision {
	if err := r.Keys.Verify(d); err != nil {
		return Decision{Outcome: Reject, Reason: authReason(err), Status: auth.Status(err)}
	}
	return r.DecideAuthenticated(d, st, led)
}

// DecideAuthenticated parses and routes a delivery whose signature the
// receiver already verified before persisting it, so the worker deciding
// it holds no webhook key.
func (r Router) DecideAuthenticated(d event.Delivery, st State, led Ledger) Decision {
	switch d.Source {
	case event.SourceWikiComment:
		return Decision{Outcome: Ignore, Reason: ReasonRetired}
	case event.SourceImageBuild:
		return Decision{Outcome: Ignore, Reason: ReasonKelosOwned}
	}
	ev, err := parse(d)
	if err != nil {
		return parseRefusal(err)
	}
	if led.SeenDelivery(ev.DeliveryKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRedelivery, DeliveryKey: ev.DeliveryKey, RequestKey: ev.RequestKey}
	}
	dec := r.route(ev, st, led)
	dec.DeliveryKey, dec.RequestKey = ev.DeliveryKey, ev.RequestKey
	if dec.Outcome == "" {
		dec.Outcome = overall(dec.Families)
	}
	return dec
}

func (r Router) route(ev event.Event, st State, led Ledger) Decision {
	switch ev.Kind {
	case event.VikunjaTaskCreated:
		return r.taskCreated(ev, st)
	case event.VikunjaTaskUpdated:
		return r.taskUpdated(ev, st, led)
	case event.VikunjaTaskCommentCreated:
		return r.taskComment(ev, st, led)
	case event.GitHubIssueComment, event.GitHubReview, event.GitHubReviewComment:
		return r.prComment(ev, st, led)
	case event.GitHubPullRequest:
		return r.pullRequest(ev, st, led)
	case event.GitHubCheckRun:
		return r.checkRun(ev, st, led)
	case event.GitHubPush:
		return r.push(ev)
	case event.CommandTask:
		return r.command(ev, st, led)
	case event.CommandProject:
		return r.projectCommand(ev, st, led)
	default:
		return Decision{Outcome: Ignore, Reason: ReasonNotRouted}
	}
}

func parse(d event.Delivery) (event.Event, error) { return event.Parse(d) }

func authReason(err error) string {
	switch {
	case errors.Is(err, auth.ErrUnsigned):
		return "signature-missing"
	case errors.Is(err, auth.ErrBadSignature):
		return "signature-invalid"
	case errors.Is(err, auth.ErrTooLarge):
		return "body-too-large"
	default:
		return "unknown-source"
	}
}

func parseRefusal(err error) Decision {
	if errors.Is(err, event.ErrUnsupported) {
		return Decision{Outcome: Ignore, Reason: ReasonUnsupported}
	}
	return Decision{Outcome: Reject, Reason: ReasonMalformed, Status: auth.Status(err)}
}

// family starts a family decision.
func (r Router) family(f run.Family, project string) FamilyDecision {
	return FamilyDecision{Family: f, Project: project}
}

// resolved builds a run, or a Reject naming the configuration's refusal
// or a Task name too long for its kelos.dev/task label.
func (r Router) resolved(fd *FamilyDecision, id run.Identity, req profile.Request) (Run, bool) {
	if len(id.Name()) > run.MaxNameLength {
		fd.Outcome, fd.Reason = Reject, ReasonNameTooLong
		return Run{}, false
	}
	prof, err := r.Config.Resolve(req)
	if err != nil {
		fd.Outcome, fd.Reason = Reject, profileReason(err)
		return Run{}, false
	}
	return Run{Name: id.Name(), Branch: id.Branch(), Identity: id, Profile: prof}, true
}

// profileReason is a refused resolution's reason: its code, else the
// error.
func profileReason(err error) string {
	var perr *profile.Error
	if errors.As(err, &perr) {
		return perr.Code
	}
	return err.Error()
}

// existing classifies the run of id the ledger already has, under its
// name or one it had before every run was led by its task's Gordon id
// (run.Identity.FormerNames), and names it: active or still present in
// Kelos is a duplicate, as the legacy Task name was; a record whose Task
// is gone and finished lets a new request run again.
func existing(led Ledger, id run.Identity) (reason, name string, dup bool) {
	for _, n := range append([]string{id.Name()}, id.FormerNames()...) {
		rec, ok := led.Run(n)
		switch {
		case !ok:
		case rec.Active:
			return ReasonRunActive, n, true
		case rec.Exists:
			return ReasonRunExists, n, true
		}
	}
	return "", "", false
}

// keyed is id keyed by its task's run key (Ledger.RunTask), the task's
// row seeded from proj and t when it has none.
func (r Router) keyed(led Ledger, proj profile.Project, t event.Task, id run.Identity) run.Identity {
	return id.Keyed(led.RunTask(t.ID, *r.seed(proj, t)))
}

// isRequest matches an owner command the way the legacy filters do: the
// trigger at the start of the text (after an optional <p> in Vikunja's
// HTML), then whitespace, a tag or the end.
func isRequest(text, trigger string, html bool) bool {
	prefix := `^`
	if html {
		prefix = `^(<p>)?`
	}
	end := `(\s|$)`
	if html {
		end = `([ \t\n\f\r]|<|$)`
	}
	return regexp.MustCompile(prefix + regexp.QuoteMeta(trigger) + end).MatchString(text)
}

// IsVikunjaRequest reports whether a Vikunja comment's HTML is an owner
// command for trigger, as the router matches it.
func IsVikunjaRequest(text, trigger string) bool { return isRequest(text, trigger, true) }

// IsGitHubRequest reports whether a GitHub comment's or review's Markdown
// is an owner command for trigger, as the router matches it.
func IsGitHubRequest(text, trigger string) bool { return isRequest(text, trigger, false) }

// ImplicitVikunjaRequest reports whether a Vikunja comment without the
// trigger is a request on its fresh task t (policy implicit_requests):
// the owner's, on a task with one agent assignee, not done and without
// the no-agent label.
func (r Router) ImplicitVikunjaRequest(author, body string, t event.Task) bool {
	p := r.Config.Policy
	return p.ImplicitRequests && author == p.VikunjaOwner && !isRequest(body, p.Trigger, true) &&
		r.followUpBlocker(t, t) == nil
}

// PRComment is a GitHub comment or review as the implicit-request
// predicate sees it: Kind is its event.CommentKind* letter, ReviewID the
// review an inline comment belongs to (0 for none).
type PRComment struct {
	Author, Body string
	Kind         byte
	ReviewID     int64
}

// ImplicitGitHubRequest reports whether a GitHub comment or review
// without the trigger is a request on its fresh pull request pr (policy
// implicit_requests): the owner's, on an agent pull request the follow-up
// gate lets through. An inline comment that belongs to a review is not
// one (its review is), and a review without a body is one only when it
// has inline comments, which inline reports; it is called for such a
// review only, and its error is the predicate's.
func (r Router) ImplicitGitHubRequest(c PRComment, pr event.PullRequest, inline func() (bool, error)) (bool, error) {
	if !r.implicitCandidate(c) || !r.AgentPR(pr) {
		return false, nil
	}
	if !bodyless(c) {
		return true, nil
	}
	return inline()
}

// implicitCandidate is the part of ImplicitGitHubRequest that needs no
// fresh state.
func (r Router) implicitCandidate(c PRComment) bool {
	p := r.Config.Policy
	return p.ImplicitRequests && c.Author == p.GitHubOwner && !isRequest(c.Body, p.Trigger, false) &&
		(c.Kind != event.CommentKindInline || c.ReviewID == 0)
}

// bodyless is a review without a body: a request only with inline
// comments.
func bodyless(c PRComment) bool {
	return c.Kind == event.CommentKindReview && strings.TrimSpace(c.Body) == ""
}

// AgentPR is a pull request an agent works on: open, by an allowed
// author, and linked to a task (its agent head branch, run.ParseBranch).
// One the owner opened by hand on another branch, an image-build pin or
// an onboarding pull request is not, whatever its labels.
func (r Router) AgentPR(pr event.PullRequest) bool {
	var fd FamilyDecision
	if !r.prGate(&fd, pr, pr) {
		return false
	}
	_, ok := LinkedTask(pr)
	return ok
}

// agents returns the task's assignees that are agent variants.
func (r Router) agents(t event.Task) []string {
	var out []string
	for _, a := range t.Assignees {
		if r.Config.IsAgent(a) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

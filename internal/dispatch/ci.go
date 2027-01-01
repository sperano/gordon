package dispatch

import (
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The event a CI fix's Task names, whatever delivery decided it (a
// completed check run or the readiness backstop's synthetic
// pull_request): its request is the head's failed checks.
const (
	ciEvent  = "check_run"
	ciAction = "completed"
)

// The event a thread fix's Task names, whatever delivery decided it: its
// request is the review-bot threads left unresolved on the head.
const (
	threadEvent  = "pull_request_review_thread"
	threadAction = "unresolved"
)

// threadFilesPage is the pull request's page a thread fix's request
// links: where its review threads are.
const threadFilesPage = "/files"

// ciFix reports a CI fix's identity.
func ciFix(id run.Identity) bool { return id.Family == run.PRFollowUp && id.CommentKind == run.CIKind }

// threadFix reports a thread fix's identity.
func threadFix(id run.Identity) bool {
	return id.Family == run.PRFollowUp && id.CommentKind == run.ThreadKind
}

// fixCode is the refusal code of a CI or thread fix whose state is
// missing; ok is false for any other run.
func fixCode(id run.Identity) (string, bool) {
	switch {
	case ciFix(id):
		return CodeUnknownCIFix, true
	case threadFix(id):
		return CodeUnknownThreadFix, true
	}
	return "", false
}

// fixReadiness is the readiness state of a CI or thread fix's pull
// request at the head it fixes, with its linked task read; false when
// the state holds none.
func fixReadiness(in Input) (route.Readiness, bool) {
	id := in.Run.Identity
	for _, rd := range in.State.Readiness {
		pr := rd.PullRequest
		if pr.Number == id.PR && pr.HeadSHA == id.HeadSHA && rd.PRTask != nil {
			return rd, true
		}
	}
	return route.Readiness{}, false
}

// fixInput is a CI or thread fix's input with its pull request's
// readiness state as the fresh pull request and linked task, which the
// run's account, cores, memory, architecture and fields read; any other
// run's input is returned as it is. A fix whose state is missing is
// refused.
func (b Builder) fixInput(in Input) (Input, error) {
	id := in.Run.Identity
	code, ok := fixCode(id)
	if !ok {
		return in, nil
	}
	rd, ok := fixReadiness(in)
	if !ok {
		return in, refuse(code, "pull request %d at %s", id.PR, id.HeadSHA)
	}
	pr, t := rd.PullRequest, *rd.PRTask
	in.State.PullRequest, in.State.PRTask = &pr, &t
	return in, nil
}

// ciData are a CI fix's request fields: the head's failed checks, which
// must still be there (the decision saw them).
func (b Builder) ciData(d Data, in Input) error {
	id := in.Run.Identity
	rd, ok := fixReadiness(in)
	failed := route.Router{Config: b.Routing}.CIFailed(rd.PullRequest, rd.CheckRuns)
	if !ok || len(failed) == 0 {
		return refuse(CodeUnknownCIFix, "failed checks of pull request %d at %s", id.PR, id.HeadSHA)
	}
	pr := rd.PullRequest
	d["Event"], d["Action"] = ciEvent, ciAction
	d["CommentURL"], d["CommentBody"] = pr.URL+"/checks", route.CIFixText(pr, failed)
	return nil
}

// threadData are a thread fix's request fields: the review-bot threads
// left unresolved, which must still be there (the decision saw them).
func (b Builder) threadData(d Data, in Input) error {
	id := in.Run.Identity
	rd, ok := fixReadiness(in)
	threads := route.Router{Config: b.Routing}.UnresolvedBotThreads(&rd)
	if !ok || len(threads) == 0 {
		return refuse(CodeUnknownThreadFix, "unresolved review-bot threads of pull request %d at %s", id.PR, id.HeadSHA)
	}
	pr := rd.PullRequest
	d["Event"], d["Action"] = threadEvent, threadAction
	d["CommentURL"], d["CommentBody"] = pr.URL+threadFilesPage, route.ThreadFixText(pr, threads)
	return nil
}

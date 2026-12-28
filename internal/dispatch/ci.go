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

// ciFix reports a CI fix's identity.
func ciFix(id run.Identity) bool { return id.Family == run.PRFollowUp && id.CommentKind == run.CIKind }

// ciReadiness is the readiness state of a CI fix's pull request at the
// head it fixes, with its linked task read; false when the state holds
// none.
func ciReadiness(in Input) (route.Readiness, bool) {
	id := in.Run.Identity
	for _, rd := range in.State.Readiness {
		pr := rd.PullRequest
		if pr.Number == id.PR && pr.HeadSHA == id.HeadSHA && rd.PRTask != nil {
			return rd, true
		}
	}
	return route.Readiness{}, false
}

// ciInput is a CI fix's input with its pull request's readiness state as
// the fresh pull request and linked task, which the run's account,
// cores, memory, architecture and fields read; any other run's input
// is returned as it is. A CI fix whose state is missing is refused.
func (b Builder) ciInput(in Input) (Input, error) {
	id := in.Run.Identity
	if !ciFix(id) {
		return in, nil
	}
	rd, ok := ciReadiness(in)
	if !ok {
		return in, refuse(CodeUnknownCIFix, "pull request %d at %s", id.PR, id.HeadSHA)
	}
	pr, t := rd.PullRequest, *rd.PRTask
	in.State.PullRequest, in.State.PRTask = &pr, &t
	return in, nil
}

// ciData are a CI fix's request fields: the head's failed checks, which
// must still be there (the decision saw them).
func (b Builder) ciData(d Data, in Input) error {
	id := in.Run.Identity
	rd, ok := ciReadiness(in)
	failed := route.Router{Config: b.Routing}.CIFailed(rd.PullRequest, rd.CheckRuns)
	if !ok || len(failed) == 0 {
		return refuse(CodeUnknownCIFix, "failed checks of pull request %d at %s", id.PR, id.HeadSHA)
	}
	pr := rd.PullRequest
	d["Event"], d["Action"] = ciEvent, ciAction
	d["CommentURL"], d["CommentBody"] = pr.URL+"/checks", route.CIFixText(pr, failed)
	return nil
}

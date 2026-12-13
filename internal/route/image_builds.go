package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// Image build reasons.
const (
	// ReasonImageBuildsOff ignores a signed image-build request while
	// image builds are off (no catalogue).
	ReasonImageBuildsOff = "image-builds-off"
	// ReasonImageBuildInvalid rejects a signed image-build request whose
	// body has problems (Decision.Problems).
	ReasonImageBuildInvalid = "image-build-invalid"
	// ReasonPushBranchCreated queues every image of a push that created
	// its branch: there is no before to compare with.
	ReasonPushBranchCreated = "push-branch-created"
	// ReasonPushChangesUnknown queues every image of a push whose net
	// change could not be read (PushChanges.Unknown).
	ReasonPushChangesUnknown = "push-changes-unknown"
)

// PushChanges is a push's net change: the files whose content differs
// between its before and its after, a renamed file under both names.
// Unknown says why they are not known (a failed comparison, one at
// GitHub's file limit, a malformed before): then every image is built.
type PushChanges struct {
	Files   []string `json:"files,omitempty"`
	Unknown string   `json:"unknown,omitempty"`
}

// manualBuild routes a signed image-build request: a manual build of
// the ref its body names, or a reject listing its body's problems. The
// receiver verified its signature before storing it.
func (r Router) manualBuild(d event.Delivery) Decision {
	if r.Builds == nil {
		return Decision{Outcome: Ignore, Reason: ReasonImageBuildsOff}
	}
	req, problems := buildrequest.ParseManual(d.Body, r.Builds)
	if len(problems) > 0 {
		return Decision{Outcome: Reject, Reason: ReasonImageBuildInvalid, Problems: problems}
	}
	fd := r.family(run.ImageBuildManual, "")
	fd.Outcome, fd.Actions = Act, []action.Action{req.Action()}
	return Decision{Outcome: Act, Families: []FamilyDecision{fd}}
}

// pushImages are the catalogued images with onPush automation of
// repository; none while image builds are off.
func (r Router) pushImages(repository string) []buildcatalog.Image {
	if r.Builds == nil {
		return nil
	}
	return buildrequest.RepositoryImages(r.Builds.Images(), repository)
}

// branchImages are the images a push to its branch may build.
func (r Router) branchImages(ev event.Event) []buildcatalog.Image {
	p := ev.GitHub.Push
	if p == nil || !p.Valid() || p.Deleted || p.Branch() == "" {
		return nil
	}
	return buildrequest.BranchImages(r.pushImages(ev.GitHub.Repository), p.Branch())
}

// needsPushChanges reports a push whose images depend on its net
// change: one of them has file patterns and the push has a before to
// compare with.
func (r Router) needsPushChanges(ev event.Event) bool {
	images := r.branchImages(ev)
	p := ev.GitHub.Push
	return len(images) > 0 && !p.NoBefore() && event.IsCommitSHA(p.Before) && hasPatterns(images)
}

func hasPatterns(images []buildcatalog.Image) bool {
	for _, img := range images {
		if buildrequest.HasFilePatterns(img) {
			return true
		}
	}
	return false
}

// pushBuilds is the family queueing a branch-head build of each image
// the push builds: of its repository and branch, those without file
// patterns, and those whose patterns admit the push's net change. The
// payload's commit files are not used: a merge commit lists every file
// it brought in, so merging main into a branch and back would build
// images the push did not change. When the net change is unknown (a
// created branch, a failed or truncated comparison, an unread one),
// every image of the branch is built, and, when an image of the branch
// has file patterns (without one, every image is built anyway), the
// family's reason says why: a needed build is never left out. false
// when it builds none.
func (r Router) pushBuilds(ev event.Event, changes *PushChanges) (FamilyDecision, bool) {
	images := r.branchImages(ev)
	if len(images) == 0 {
		return FamilyDecision{}, false
	}
	p := ev.GitHub.Push
	fd := r.family(run.ImageBuildPush, "")
	if hasPatterns(images) {
		switch {
		case p.NoBefore():
			fd.Reason = ReasonPushBranchCreated
		case !event.IsCommitSHA(p.Before) || changes == nil || changes.Unknown != "":
			fd.Reason = ReasonPushChangesUnknown
		default:
			images = buildrequest.Admitted(images, changes.Files)
		}
	}
	if len(images) == 0 {
		return FamilyDecision{}, false
	}
	for _, img := range images {
		fd.Actions = append(fd.Actions, buildrequest.PushRequest(img, p.Branch(), p.After, p.Pusher).Action())
	}
	fd.Outcome = Act
	return fd, true
}

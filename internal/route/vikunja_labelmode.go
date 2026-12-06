package route

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Label-mode refusals. A task carrying a label mode's label whose creator
// or starting event is not the mode owner's runs nothing: never its
// implementation run either. Nor does a task carrying the labels of two
// label modes that cover its project: Gordon does not pick one.
const (
	ReasonOpsCreator          = "ops-creator-not-owner"
	ReasonOpsDoer             = "ops-doer-not-owner"
	ReasonAWSApplyCreator     = "aws-apply-creator-not-owner"
	ReasonAWSApplyDoer        = "aws-apply-doer-not-owner"
	ReasonAnsibleApplyCreator = "ansible-apply-creator-not-owner"
	ReasonAnsibleApplyDoer    = "ansible-apply-doer-not-owner"
	ReasonConflictingModes    = "conflicting-label-modes"
)

// ownerReasons are each label mode's creator and doer refusals.
var ownerReasons = map[profile.Mode]struct{ creator, doer string }{
	profile.ModeOps:          {ReasonOpsCreator, ReasonOpsDoer},
	profile.ModeAWSApply:     {ReasonAWSApplyCreator, ReasonAWSApplyDoer},
	profile.ModeAnsibleApply: {ReasonAnsibleApplyCreator, ReasonAnsibleApplyDoer},
}

// startMode is the run a task.updated starts: discuss with its label,
// else the label mode whose label the task carries in a project that
// mode covers, else implementation; refused is why a task carrying two
// such labels starts nothing. A label-mode run is the task's
// implementation run, in the implementation family.
func (r Router) startMode(proj profile.Project, t event.Task) (family run.Family, mode profile.Mode, refused string) {
	if t.HasLabel(r.Config.Policy.DiscussLabel) {
		return run.VikunjaDiscuss, profile.ModeDiscuss, ""
	}
	mode = profile.ModeImplement
	for _, lm := range r.Config.LabelModes() {
		if !lm.Covers(proj.Name) || !t.HasLabel(lm.Label) {
			continue
		}
		if mode != profile.ModeImplement {
			return run.VikunjaImplement, mode, ReasonConflictingModes
		}
		mode = lm.Mode
	}
	return run.VikunjaImplement, mode, ""
}

// TaskMode is the mode a start of t runs in (startMode's): discuss, a
// label mode, or implementation. With two label modes' labels, nothing
// starts and TaskMode is the first one's.
func (r Router) TaskMode(proj profile.Project, t event.Task) profile.Mode {
	_, mode, _ := r.startMode(proj, t)
	return mode
}

// ownerBlocker is why a label-mode start is not the owner's
// (kelos.clusterOperator.filters): the task's creator and the event's
// doer must both be the mode's owner. A synthetic delivery has no doer,
// so only the owner's own update starts a label-mode run.
func ownerBlocker(lm profile.LabelMode, doer string, t event.Task) string {
	reasons := ownerReasons[lm.Mode]
	switch {
	case t.CreatedBy != lm.Owner:
		return reasons.creator
	case doer != lm.Owner:
		return reasons.doer
	default:
		return ""
	}
}

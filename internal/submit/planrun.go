package submit

import (
	"context"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// PlanRunStore settles a plan run's planning request
// (store.Store.RecordPlanRunReply).
type PlanRunStore interface {
	RecordPlanRunReply(ctx context.Context, e store.TranscriptEntry, request string, succeeded bool) error
}

// PlanRunReplyDetail is a plan run's reply entry's detail, an ask's
// (asklane.ReplyDetail): the thread shows it as the Session's reply would
// be. A run that did not succeed adds PlanRunFailedStatus.
const (
	PlanRunReplyDetail  = "ask"
	PlanRunFailedStatus = "failed"
)

// PlanRunReplyKey is the transcript key of plan run name's reply.
func PlanRunReplyKey(name string) string { return "plan-run/" + name }

// PlanRuns is the observer's hook for plan runs (run.TaskPlan): a
// finished one's answer (the Task's response output) joins its task's
// thread as its agent's reply, and settles its planning request as a
// Session's reply does (store.Store.RecordPlanRunReply): answered once it
// succeeded, failed otherwise, a subscription limit's stop included (a
// plan run is not restarted). Any other run is left alone.
type PlanRuns struct {
	Store PlanRunStore
}

// Finished records the finished plan run's reply.
func (p *PlanRuns) Finished(ctx context.Context, r store.ObservedRun, t kelos.Task) error {
	if r.Family != run.TaskPlan || r.TaskID <= 0 || r.PlanRequest == "" {
		return nil
	}
	succeeded := t.Phase() == kelos.PhaseSucceeded
	detail, body := PlanRunReplyDetail, strings.TrimSpace(t.Response())
	if !succeeded {
		detail += " " + PlanRunFailedStatus
	}
	if body == "" {
		body = fmt.Sprintf("(no reply: the plan run %s ended %s)", r.Name, strings.ToLower(t.Phase()))
	}
	e := store.TranscriptEntry{TaskID: r.TaskID, Key: PlanRunReplyKey(r.Name), Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: r.Variant, Detail: detail, Ref: r.Name, Body: body}
	return p.Store.RecordPlanRunReply(ctx, e, r.PlanRequest, succeeded)
}

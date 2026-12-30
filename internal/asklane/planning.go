package asklane

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// A planning request (route.AskSpec.PlanRequest, a plan-now's key) is an
// ask that asks the project's Session for its task's plan, under a
// planning token (AskTokens.MintPlan) that only reads, moves a misfiled
// task and proposes it.
// It is posted only while the request is pending and not handed to a plan
// run (PlanningPostable, planrun.go), is marked planning as it is posted
// (MarkPlanning), and its reply settles the
// request (RecordPlanReply): answered, failed, or archived as superseded
// when the owner ended the request meanwhile. A Session that cannot take
// it (missing, failed, suspended by its spec) fails the request at once
// rather than retrying it: the owner may ask again on the same task.

// errPlanSuperseded ends a planning request's ask that was never posted:
// its request is no longer pending, so nothing is sent.
var errPlanSuperseded = errors.New("planning request no longer pending")

// PlanStore is what the executor writes of a planning request
// (store.Store's planning methods), a plan run's hand-off included.
type PlanStore interface {
	PlanningPostable(ctx context.Context, task int64, request string) (bool, error)
	MarkPlanning(ctx context.Context, task int64, request string) error
	RecordPlanReply(ctx context.Context, e store.TranscriptEntry, request string, completed bool) error
	PlanRunStore
}

// planPostable refuses posting q, a planning request, once its request
// is no longer pending (errPlanSuperseded); any other ask is posted.
func (e *Executor) planPostable(ctx context.Context, q ask) error {
	if q.plan == "" {
		return nil
	}
	ok, err := e.Store.PlanningPostable(ctx, q.spec.Task, q.plan)
	switch {
	case err != nil:
		return fmt.Errorf("reading task %d's planning: %w", q.spec.Task, err)
	case !ok:
		return errPlanSuperseded
	}
	return nil
}

// markPlanning records that q, a planning request, reached its Session.
func (e *Executor) markPlanning(ctx context.Context, q ask) error {
	if q.plan == "" {
		return nil
	}
	if err := e.Store.MarkPlanning(ctx, q.spec.Task, q.plan); err != nil {
		return fmt.Errorf("marking task %d planning: %w", q.spec.Task, err)
	}
	return nil
}

// noteUnready notes the hold of q, whose Session is not ready (err,
// noteHold), and for a planning request makes a hold that is no deferral
// (its Session missing, failed or suspended by its spec) permanent: the
// request fails at once (its dead-letter fails it,
// store.settleFailedPlanning) instead of waiting for tries. Any other
// error (a failed read, retried), or any other ask's, is noteHold's.
func (e *Executor) noteUnready(ctx context.Context, q ask, err error) error {
	_, isHeld := err.(heldError) //nolint:errorlint // only Execute's own outermost wrapper, as noteHold reads it
	err = e.noteHold(ctx, q, err)
	if q.plan == "" || !isHeld || err == nil {
		return err
	}
	if _, deferred := outcome.AsDeferral(err); deferred {
		return err
	}
	return outcome.Permanent(err)
}

// planDone is Execute's end of q: a planning request found no longer
// pending before it was posted, or handed to a plan run, is done,
// nothing sent.
func planDone(err error) error {
	if errors.Is(err, errPlanSuperseded) || errors.Is(err, errPlanHanded) {
		return nil
	}
	return err
}

// planToken is the planning token of q's task and request for its
// Session's agent; "" (no token: the message names none) when it cannot
// be minted, never an ask token, which would grant what planning must
// not.
func (e *Executor) planToken(q ask) string {
	if e.Tokens == nil {
		return ""
	}
	token, err := e.Tokens.MintPlan(q.spec.Task, q.spec.Variant, q.plan)
	if err != nil {
		return ""
	}
	return token
}

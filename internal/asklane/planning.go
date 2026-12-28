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
// planning token (AskTokens.MintPlan) that only reads and proposes it.
// It is posted only while the request is pending (PlanningPostable), is
// marked planning once posted (MarkPlanning), and its reply settles the
// request (RecordPlanReply): answered, failed, or archived as superseded
// when the owner ended the request meanwhile. A Session that cannot take
// it (missing, failed, suspended by its spec) fails the request at once
// rather than retrying it: the owner may ask again on the same task.

// planNowPrompt follows the header of a planning request's message: it
// replaces askFirstPrompt's demand for subtasks with the planning rules
// (route.AskSpec.PlanRequest).
const planNowPrompt = "The owner asked you for this task's plan (Plan Now). Read the task, its transcript and its " +
	"attachments, and the repository and project context the plan needs. Then propose the plan with " +
	"propose_plan: its title, brief, outcome, scope and exclusions, acceptance criteria and how to verify them, " +
	"assumptions, and only the open questions whose answer would materially change the work. Prefer one task " +
	"(task) when one coherent pull request can deliver and verify the outcome: several steps do not make several " +
	"tasks. Split into children only when independently reviewable outcomes, a necessary order or genuinely " +
	"independent work justify it. Pick each runnable task's agent, effort, cores and memory from list_agents, " +
	"with a short rationale. Choose a Sonnet agent only when the work is very safe and Opus would add no value " +
	"(mechanical edits, docs, a pattern copied exactly with no state, concurrency or cross-file invariants); " +
	"otherwise choose Opus. When a question must be answered before any sensible plan, ask it in your answer " +
	"instead of proposing one. This request cannot start, approve, close or create anything: the owner reviews " +
	"the plan and approves it. Your answer is the request's reply, shown beside the plan: at most two short " +
	"lines, no progress notes, and never a restatement of the plan, its rationale or its choices, which the plan " +
	"panel already shows; say why it is split only when it is split, and when a question blocks the plan, the " +
	"reply is that question alone. The owner's text, when there is one, follows."

// errPlanSuperseded ends a planning request's ask that was never posted:
// its request is no longer pending, so nothing is sent.
var errPlanSuperseded = errors.New("planning request no longer pending")

// PlanStore is what the executor writes of a planning request
// (store.Store's planning methods).
type PlanStore interface {
	PlanningPostable(ctx context.Context, task int64, request string) (bool, error)
	MarkPlanning(ctx context.Context, task int64, request string) error
	RecordPlanReply(ctx context.Context, e store.TranscriptEntry, request string, completed bool) error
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
// pending before it was posted is done, nothing sent.
func planDone(err error) error {
	if errors.Is(err, errPlanSuperseded) {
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

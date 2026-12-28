package store

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// Run states: submitting until its Task is created, active while the
// Task has not finished, finished once it has (or is gone). The Kelos
// observer (internal/submit) keeps state and task_exists current.
const (
	runSubmitting = "submitting"
	runActive     = "active"
	runFinished   = "finished"
)

// RunFinished is a finished run's state.
const RunFinished = runFinished

// RunSubmitting is the state of a run whose Task is not created yet.
const RunSubmitting = runSubmitting

// requestKinds are the event kinds whose request key names an owner
// request the router deduplicates (a `/gordon` comment or review). A
// task update's request key names the task, which changes many times.
var requestKinds = map[event.Kind]bool{
	event.GitHubIssueComment:  true,
	event.GitHubReview:        true,
	event.GitHubReviewComment: true,
}

// Complete finishes a claimed row with its decision, in one transaction
// fenced by the lease: the decision; for each family that has runs or
// actions, its runs and its actions in the outbox (an unanswered owner
// request's writes included); the task row's status change
// and the projection of its status; the decision's requeues (synthetic
// inbox rows); and the handled request.
//
// The owner request is claimed first: when another delivery of it was
// recorded since the router read the ledger, this one queues nothing and
// is a duplicate. A run another worker recorded meanwhile is dropped with
// its submit action, so two deliveries never queue two submissions.
// Complete returns the decision as recorded.
func (s *Store) Complete(ctx context.Context, l Lease, dec route.Decision) (route.Decision, error) {
	c, err := s.CompleteWith(ctx, l, dec, Transcript{})
	return c.Decision, err
}

// Completed is what CompleteWith recorded.
type Completed struct {
	Decision route.Decision
	// TranscriptErr is why the delivery's transcript was dropped, nil
	// when it was recorded. The decision is recorded either way.
	TranscriptErr error
}

// CompleteWith is Complete that also records what the delivery adds to
// its task's transcript, in the same fenced transaction, whatever the
// decision (a duplicate delivery adds nothing: its entries' keys are
// recorded). The transcript is written under a savepoint: when it fails,
// it alone is rolled back and reported in TranscriptErr, so a transcript
// write never fails, retries or dead-letters the decision.
func (s *Store) CompleteWith(ctx context.Context, l Lease, dec route.Decision, t Transcript) (Completed, error) {
	var transcriptErr error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		kind, requestKey, err := finishItem(ctx, tx, l, t.Verdict)
		if err != nil {
			return err
		}
		claims := requestKinds[event.Kind(kind)] && requestKey != "" && recordsRequest(dec)
		if claims {
			if claims, err = claimRequest(ctx, tx, requestKey, l.ID, dec.Outcome); err != nil {
				return err
			}
			if !claims {
				dec = route.HandledElsewhere(dec)
			}
		}
		if err := admitDecision(ctx, tx, &dec); err != nil {
			return err
		}
		// The status goes before the transcript: the task row is locked
		// before any transcript lock, the order every writer takes them
		// in, so two never wait on each other.
		if _, err := changeStatus(ctx, tx, dec); err != nil {
			return err
		}
		if err := recordPlanning(ctx, tx, dec); err != nil {
			return err
		}
		if transcriptErr, err = recordTranscriptSavepoint(ctx, tx, l.ID, t); err != nil {
			return err
		}
		executed, err := recordFamilies(ctx, tx, l.ID, requestKey, &dec)
		if err != nil {
			return err
		}
		if err := recordFollowUps(ctx, tx, dec); err != nil {
			return err
		}
		return recordDecision(ctx, tx, l.ID, dec, executed, claims, requestKey)
	})
	if err != nil {
		transcriptErr = nil
	}
	return Completed{Decision: dec, TranscriptErr: transcriptErr}, err
}

// admitDecision applies to dec what the commit reads before its status
// is changed: the scheduler's admission of a chain's starts, the
// refusal of unapproved start runs, a plan's keep and its approval, the
// subtask writes and the alerts.
func admitDecision(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	// The scheduler admits a chain's starts first: its schedule is
	// recorded with the decision as admitted.
	if err := admitStarts(ctx, tx, dec); err != nil {
		return err
	}
	// Before the status: a refused start run drops its running.
	if err := refuseUnapprovedRuns(ctx, tx, dec); err != nil {
		return err
	}
	// A plan's keep goes before the status: it may refuse the decision.
	if err := recordPlanKept(ctx, tx, dec); err != nil {
		return err
	}
	// The subtask writes go before the status: they may refuse the
	// decision, or change its status (decideProposals).
	if err := recordPlanned(ctx, tx, dec); err != nil {
		return err
	}
	return recordAlerts(ctx, tx, dec.Alerts)
}

// recordPlanned records dec's plan approval, then its subtask writes:
// a refused approval drops its children's writes, and a refusal of the
// children by recordSubtasks undoes the approval, in a savepoint, so an
// approval is never left without them. recordSubtasks refuses no batch
// of plain proposals today (the children carry no wake and decide
// nothing); the savepoint keeps that guarantee should it re-check one.
func recordPlanned(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	if dec.Plan == nil {
		return recordSubtasks(ctx, tx, dec)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := recordPlan(ctx, sp, dec); err != nil {
		return err
	}
	children := dec.Subtasks != nil
	if err := recordSubtasks(ctx, sp, dec); err != nil {
		return err
	}
	if dec.Plan != nil && children && dec.Subtasks == nil {
		dec.Plan = nil
		return sp.Rollback(ctx)
	}
	return sp.Commit(ctx)
}

// recordFamilies records each family's runs and actions and sets dec's
// overall outcome; executed reports a decision that starts, runs or
// writes anything.
func recordFamilies(ctx context.Context, tx pgx.Tx, inboxID int64, requestKey string, dec *route.Decision) (executed bool, err error) {
	for i := range dec.Families {
		fd := &dec.Families[i]
		executed = executed || len(fd.Starts) > 0
		if len(fd.Runs) == 0 && len(fd.Actions) == 0 {
			continue
		}
		if err := recordFamily(ctx, tx, inboxID, requestKey, fd); err != nil {
			return false, err
		}
		executed = executed || len(fd.Runs) > 0 || len(fd.Actions) > 0
	}
	if len(dec.Families) > 0 {
		dec.Outcome = route.Overall(dec.Families)
	}
	return executed, nil
}

// recordFollowUps binds dec's steps, queues its requeues, review
// requests and start commands, and fires the wakes its runs settle.
func recordFollowUps(ctx context.Context, tx pgx.Tx, dec route.Decision) error {
	// The binding goes before the requeues: the task's next decision
	// reads the bound steps.
	if err := bindSteps(ctx, tx, dec.BindSteps); err != nil {
		return err
	}
	// The start commands share the transaction of the decision that
	// asks for them: a chain step starts only once its parent's
	// decision is recorded.
	if _, err := enqueue(ctx, tx, slices.Concat(requeues(dec), reviewRequests(dec), starts(dec))); err != nil {
		return err
	}
	// A run recorded may settle an agent's subtask (one that ran).
	return fireWakesOf(ctx, tx, runTasks(dec))
}

// recordDecision records the request's final outcome when this row
// claimed it, and the decision.
func recordDecision(ctx context.Context, tx pgx.Tx, inboxID int64, dec route.Decision, executed, claims bool, requestKey string) error {
	if claims { // this row holds the request: record its final outcome
		if _, err := tx.Exec(ctx, `UPDATE requests SET outcome = $2, executed = $3 WHERE request_key = $1`,
			requestKey, string(dec.Outcome), executed); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO decisions (inbox_id, outcome, reason, executed, decision)
		VALUES ($1, $2, $3, $4, $5)`, inboxID, string(dec.Outcome), dec.Reason, executed, dec)
	return err
}

// finishItem marks the leased row done, its last error the command's
// verdict (Transcript.Verdict, "" for none); ErrLeaseLost when the lease
// is no longer this worker's.
func finishItem(ctx context.Context, tx pgx.Tx, l Lease, verdict string) (kind, requestKey string, err error) {
	err = tx.QueryRow(ctx, `UPDATE inbox SET state = 'done', finished_at = now(), last_error = $3,
			lease_token = NULL, lease_owner = NULL, lease_until = NULL
		WHERE id = $1 AND lease_token = $2::uuid AND state = 'pending'
		RETURNING kind, request_key`, l.ID, l.Token, verdict).Scan(&kind, &requestKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrLeaseLost
	}
	return kind, requestKey, err
}

// recordsRequest reports a decision that handles its owner request: one
// that dispatches or acts, or queues writes (an unanswered request's
// reaction).
func recordsRequest(dec route.Decision) bool {
	o := dec.Outcome
	if len(dec.Families) > 0 {
		o = route.Overall(dec.Families)
	}
	if o == route.Dispatch || o == route.Act {
		return true
	}
	for _, fd := range dec.Families {
		if len(fd.Runs) > 0 || len(fd.Actions) > 0 {
			return true
		}
	}
	return false
}

// claimRequest records the owner request as handled by this row; fresh is
// false when another delivery's decision already did. A concurrent claim
// waits on the key until that transaction ends.
func claimRequest(ctx context.Context, tx pgx.Tx, key string, inboxID int64, o route.Outcome) (fresh bool, err error) {
	var got string
	err = tx.QueryRow(ctx, `INSERT INTO requests (request_key, inbox_id, outcome, executed)
		VALUES ($1, $2, $3, false) ON CONFLICT (request_key) DO NOTHING RETURNING request_key`,
		key, inboxID, string(o)).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// recordFamily records an executed family's runs and queues its actions.
func recordFamily(ctx context.Context, tx pgx.Tx, inboxID int64, requestKey string, fd *route.FamilyDecision) error {
	runs := fd.Runs[:0:0]
	dupReason := ""
	for _, rn := range fd.Runs {
		taken, reason, err := recordRun(ctx, tx, inboxID, requestKey, rn)
		if err != nil {
			return err
		}
		if !taken {
			runs = append(runs, rn)
			continue
		}
		dupReason = reason
		submit := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, rn.Name), "").Key
		fd.Actions = dropWithDependents(fd.Actions, submit)
	}
	fd.Runs = runs
	switch {
	case dupReason == "":
		// No run dropped: the router's outcome stands (an unanswered
		// request keeps its ignore, stale or conflict).
	case len(fd.Runs) == 0 && len(fd.Actions) == 0:
		fd.Outcome, fd.Reason = route.Duplicate, dupReason
		return nil
	case len(fd.Runs) == 0:
		fd.Outcome = route.Act
	}
	return insertActions(ctx, tx, inboxID, fd)
}

// insertActions queues a family's actions on an inbox row, each key once.
func insertActions(ctx context.Context, tx pgx.Tx, inboxID int64, fd *route.FamilyDecision) error {
	for _, a := range fd.Actions {
		if _, err := tx.Exec(ctx, `INSERT INTO actions
			(inbox_id, key, kind, target, value, detail, family, project, after_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (inbox_id, key) DO NOTHING`,
			inboxID, a.Key, string(a.Kind), string(a.Target), a.Value, a.Detail,
			string(fd.Family), fd.Project, a.After); err != nil {
			return err
		}
	}
	return nil
}

// dropWithDependents removes the action keyed key and every action that
// waits for it, transitively: a run another worker took is claimed by
// that worker's decision, not this one's.
func dropWithDependents(actions []action.Action, key string) []action.Action {
	gone := map[string]bool{key: true}
	for changed := true; changed; {
		changed = false
		for _, a := range actions {
			if !gone[a.Key] && a.After != "" && gone[a.After] {
				gone[a.Key], changed = true, true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(actions), func(a action.Action) bool { return gone[a.Key] })
}

// recordRun records a new run, or a new generation of a finished run
// whose Task is gone (the owner's restart after cleanup); taken reports a
// run that is still active or present, with the router's reason.
func recordRun(ctx context.Context, tx pgx.Tx, inboxID int64, requestKey string, rn route.Run) (taken bool, reason string, err error) {
	rec, ok, err := runRecord(ctx, tx, rn.Name, true)
	if err != nil {
		return false, "", err
	}
	if ok && (rec.Active || rec.Exists) {
		return true, takenReason(rec), nil
	}
	var name string
	err = tx.QueryRow(ctx, `INSERT INTO runs
			(name, family, project, request_key, inbox_id, identity, profile, config_version, state, task)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (name) DO UPDATE SET family = EXCLUDED.family, project = EXCLUDED.project,
			request_key = EXCLUDED.request_key, inbox_id = EXCLUDED.inbox_id,
			identity = EXCLUDED.identity, profile = EXCLUDED.profile,
			config_version = EXCLUDED.config_version, state = EXCLUDED.state, task = EXCLUDED.task,
			task_uid = '', phase = '', limit_restart = '',
			task_exists = false, generation = runs.generation + 1, observed_at = '-infinity',
			updated_at = now()
		WHERE runs.state = 'finished' AND NOT runs.task_exists
		RETURNING name`,
		rn.Name, string(rn.Identity.Family), rn.Identity.Project, requestKey, inboxID,
		rn.Identity, rn.Profile, rn.Profile.ConfigVersion, runSubmitting, rn.Task).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another transaction inserted the run after our read.
		return true, route.ReasonRunActive, nil
	}
	return false, "", err
}

func takenReason(rec route.RunRecord) string {
	if rec.Active {
		return route.ReasonRunActive
	}
	return route.ReasonRunExists
}

package store_test

import (
	"context"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// replanText is the owner's plan-now text a re-plan carries again.
const replanText = "Keep the CLI in English."

// Move-task action keys of the transcript task's planning Session's
// moves.
const (
	replanMoveKey = "move-task:task/5:142:mcp-move_task-r1"
	otherMoveKey  = "move-task:task/5:142:mcp-move_task-r2"
)

// requestPlanWith completes a plan-now of request with the owner's text
// on the transcript task.
func requestPlanWith(t *testing.T, s *store.Store, request, text string) {
	t.Helper()
	complete(t, s, request, planningDecision(request, route.Act,
		&route.PlanningChange{Task: transcriptTask, Request: request, Text: text}))
}

// linkMove completes the decision of request's planning Session's move,
// linking request to the move-task action keyed move.
func linkMove(t *testing.T, s *store.Store, key, request, move string) {
	t.Helper()
	complete(t, s, key, planningDecision(key, route.Act,
		&route.PlanningChange{Task: transcriptTask, Request: request, Move: move}))
}

// makeMove runs the move-task action keyed move of the transcript task
// to dummy as ws.
func makeMove(t *testing.T, ws *store.Store, move string) {
	t.Helper()
	superseded, err := ws.WithMoveTask(ctx, "task/5", move, transcriptTask, "dummy",
		func(context.Context) error { return nil })
	if err != nil || superseded {
		t.Fatalf("WithMoveTask(%s) = %v, %v; want the move made", move, superseded, err)
	}
}

// replans reads the re-plans queued for move: how many, each Gordon's
// own synthetic row, and the text of the last.
func replans(t *testing.T, dbURL, move string) (n int, text string) {
	t.Helper()
	storetest.QueryRow(t, dbURL, `SELECT count(*), coalesce(max(convert_from(body, 'UTF8')::jsonb->>'text'), '')
		FROM inbox WHERE delivery_key = $1 AND headers->>$2 = $3`,
		[]any{event.ReplanCommand(transcriptTask, move, "").DeliveryKey(), store.SyntheticHeader,
			store.SyntheticReplan}, &n, &text)
	return n, text
}

// TestMoveSupersedesAPendingRequestAndReplans: the move a pending
// request's Session sent (waiting, or planning on its Session) moves the
// task, supersedes the request (moved) and queues Gordon's re-plan once,
// with the owner's text; the Session's late reply is archived as
// superseded, changing no status and notifying nothing, and the move
// made again queues no second re-plan.
func TestMoveSupersedesAPendingRequestAndReplans(t *testing.T) {
	for _, state := range route.PlanningPending {
		t.Run(state, func(t *testing.T) {
			owner, ws, dbURL := planningWorld(t)
			requestPlanWith(t, owner, "r1", replanText)
			if state == route.PlanningActive {
				if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
					t.Fatal(err)
				}
			}
			linkMove(t, owner, "m1", "r1", replanMoveKey)
			makeMove(t, ws, replanMoveKey)
			if project, err := ws.TaskProject(ctx, transcriptTask); err != nil || project != "dummy" {
				t.Fatalf("project %q, %v; want dummy", project, err)
			}
			expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonMoved)
			if n, text := replans(t, dbURL, replanMoveKey); n != 1 || text != replanText {
				t.Fatalf("re-plans %d, text %q; want one with %q", n, text, replanText)
			}
			planReply(t, ws, "r1", true)
			if got := replyDetail(t, dbURL, planReplyKey("r1")); got != store.SupersededDetail {
				t.Errorf("reply detail %q, want %q", got, store.SupersededDetail)
			}
			expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonMoved)
			if got := statusOf(t, ws); got != store.StatusBacklog {
				t.Errorf("status %q, want backlog", got)
			}
			if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
				t.Errorf("notifications %v, want none", got)
			}
			makeMove(t, ws, replanMoveKey)
			if n, _ := replans(t, dbURL, replanMoveKey); n != 1 {
				t.Errorf("re-plans %d after the move made again, want one", n)
			}
		})
	}
}

// TestMoveOfAnAnsweredRequestReplans: a request its Session answered
// before the move was made is left answered (the re-plan replaces it,
// taking the task back to the backlog), and the re-plan is queued.
func TestMoveOfAnAnsweredRequestReplans(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlanWith(t, owner, "r1", replanText)
	linkMove(t, owner, "m1", "r1", replanMoveKey)
	planReply(t, ws, "r1", true)
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	makeMove(t, ws, replanMoveKey)
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	if n, text := replans(t, dbURL, replanMoveKey); n != 1 || text != replanText {
		t.Errorf("re-plans %d, text %q; want one with %q", n, text, replanText)
	}
}

// TestMoveReplansOnlyItsLinkedOpenRequest: a move re-plans nothing when
// no request is linked to it (no planning Session sent it, or another
// move's link), when the owner ended the linked request, or when a newer
// request replaced it (which clears the link): the planning is left as
// it is.
func TestMoveReplansOnlyItsLinkedOpenRequest(t *testing.T) {
	for _, c := range []struct {
		name           string
		setup          func(t *testing.T, owner *store.Store)
		request, state string
		reason         string
	}{
		{"no link", func(*testing.T, *store.Store) {}, "r1", route.PlanningWaiting, ""},
		{"another move's link", func(t *testing.T, owner *store.Store) {
			linkMove(t, owner, "m1", "r1", otherMoveKey)
		}, "r1", route.PlanningWaiting, ""},
		{"cancelled", func(t *testing.T, owner *store.Store) {
			linkMove(t, owner, "m1", "r1", replanMoveKey)
			complete(t, owner, "c1", planningDecision("c1", route.Act,
				&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled}))
		}, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled},
		{"replaced", func(t *testing.T, owner *store.Store) {
			linkMove(t, owner, "m1", "r1", replanMoveKey)
			requestPlanWith(t, owner, "r2", "")
		}, "r2", route.PlanningWaiting, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner, ws, dbURL := planningWorld(t)
			requestPlanWith(t, owner, "r1", replanText)
			c.setup(t, owner)
			makeMove(t, ws, replanMoveKey)
			expectPlanning(t, ws, c.request, c.state, c.reason)
			if n, _ := replans(t, dbURL, replanMoveKey); n != 0 {
				t.Errorf("re-plans %d, want none", n)
			}
		})
	}
}

// TestLinkSkipsAnEndedRequest: a move's link to a request no longer
// open (the owner cancelled it before the move's decision wrote) is not
// written: the move re-plans nothing.
func TestLinkSkipsAnEndedRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlanWith(t, owner, "r1", replanText)
	complete(t, owner, "c1", planningDecision("c1", route.Act,
		&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled}))
	linkMove(t, owner, "m1", "r1", replanMoveKey)
	var link string
	storetest.QueryRow(t, dbURL, `SELECT move_action FROM task_planning WHERE task_id = $1`,
		[]any{int64(transcriptTask)}, &link)
	if link != "" {
		t.Errorf("link %q, want none on a cancelled request", link)
	}
	makeMove(t, ws, replanMoveKey)
	if n, _ := replans(t, dbURL, replanMoveKey); n != 0 {
		t.Errorf("re-plans %d, want none", n)
	}
}

package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// queueLog records the actions queued per inbox row; HoldNotices
// counts its hold notices as the store does, one per key.
type queueLog struct {
	calls     []queuedCall
	err       error
	noticeErr error
}

type queuedCall struct {
	inbox   int64
	family  run.Family
	project string
	actions []action.Action
}

func (q *queueLog) QueueRunActions(_ context.Context, inboxID int64, family run.Family, project string, actions []action.Action) error {
	q.calls = append(q.calls, queuedCall{inboxID, family, project, actions})
	return q.err
}

func (q *queueLog) HoldNotices(_ context.Context, inboxID int64, name, kind string) (int, string, error) {
	keys, last := map[string]bool{}, ""
	for _, c := range q.calls {
		for _, a := range c.actions {
			if c.inbox == inboxID && a.Kind == action.PostNotice && a.Value == kind &&
				strings.HasPrefix(a.Detail, name+":") && !keys[a.Key] {
				keys[a.Key], last = true, a.Detail
			}
		}
	}
	return len(keys), last, q.noticeErr
}

var limitHold = notice.Hold{Run: runName, Reason: notice.HoldLimit, Variant: "claude-opus", Running: 2, Limit: 2}

func TestHoldsQueueTheHoldOnItsRun(t *testing.T) {
	q := &queueLog{}
	h := &Holds{Store: q}
	r := store.SubmitRun{Name: runName, InboxID: 9, Family: run.VikunjaFollowUp, Project: "hollingsworth", TaskID: 5,
		CommentID: 7}
	if err := h.Held(ctx, r, limitHold); err != nil {
		t.Fatal(err)
	}
	want := []queuedCall{{9, run.VikunjaQueued, "hollingsworth", route.HoldActions(5, 7, limitHold, 0)}}
	if acts := want[0].actions; acts[len(acts)-1].Kind != action.React {
		t.Fatalf("a held follow-up's actions end with %+v, want its request's ⏳", acts[len(acts)-1])
	}
	if !reflect.DeepEqual(q.calls, want) {
		t.Fatalf("queued %+v, want %+v", q.calls, want)
	}
	q.err = errors.New("store down")
	if err := h.Held(ctx, r, limitHold); !errors.Is(err, q.err) {
		t.Fatalf("a failed queue: %v, want the store's error", err)
	}
	q.noticeErr = errors.New("read refused")
	if err := h.Held(ctx, r, limitHold); !errors.Is(err, q.noticeErr) || len(q.calls) != 2 {
		t.Fatalf("a failed notice count: %v after %d queues, want the store's error and no queue", err, len(q.calls))
	}
}

var branchHold = notice.Hold{Run: runName, Reason: notice.HoldBranch, Branch: "kelos/vikunja-5", Holder: "other-1"}

// TestHoldsNumberEachChangedHold: the same hold again keeps its notice's
// seq; a new reason, back to an earlier one included, takes the next.
func TestHoldsNumberEachChangedHold(t *testing.T) {
	q := &queueLog{}
	h := &Holds{Store: q}
	r := store.SubmitRun{Name: runName, InboxID: 9, Family: run.VikunjaImplement, Project: "hollingsworth", TaskID: 5}
	busier := limitHold
	busier.Running = 3
	steps := []struct {
		hold notice.Hold
		seq  int
	}{{limitHold, 0}, {busier, 0}, {branchHold, 1}, {branchHold, 1}, {limitHold, 2}}
	for i, s := range steps {
		if err := h.Held(ctx, r, s.hold); err != nil {
			t.Fatal(err)
		}
		if got, want := q.calls[i].actions, route.HoldActions(5, 0, s.hold, s.seq); !reflect.DeepEqual(got, want) {
			t.Fatalf("deferral %d queued\n%+v\nwant\n%+v", i, got, want)
		}
	}
}

// TestChangedHoldPostsANewNotice: limit, branch, then limit again post
// three hold notices, the newest saying why the run waits now; the same
// hold again posts none.
func TestChangedHoldPostsANewNotice(t *testing.T) {
	q := &queueLog{}
	h := &Holds{Store: q}
	ex, f := heldExecutor(t, store.RunSubmitting)
	r := store.SubmitRun{Name: runName, InboxID: 9, Family: run.VikunjaImplement, TaskID: 5}
	var notes []action.Action
	for _, hold := range []notice.Hold{limitHold, branchHold, branchHold, limitHold} {
		if err := h.Held(ctx, r, hold); err != nil {
			t.Fatal(err)
		}
		note := q.calls[len(q.calls)-1].actions[0]
		if err := ex.Execute(ctx, note); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, note)
	}
	want := []string{
		notice.QueuedText("", limitHold),
		notice.QueuedText("", branchHold),
		notice.QueuedText("", limitHold),
	}
	var got []string
	for _, c := range f.comments[5] {
		got = append(got, c.Comment)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("hold notices\n%q\nwant\n%q", got, want)
	}
	if notes[2] != notes[1] || notes[3].Key == notes[0].Key {
		t.Fatalf("notice keys %q, want the repeated branch hold's the same and the limit's again a new one", notes)
	}
}

// TestHoldsSkipRunsOfNoTask: a run of no Vikunja task (a review, or one
// with no task id) queues nothing.
func TestHoldsSkipRunsOfNoTask(t *testing.T) {
	q := &queueLog{}
	runs := []store.SubmitRun{
		{Name: "review", InboxID: 9, Family: run.PRReview, TaskID: 5},
		{Name: runName, InboxID: 9, Family: run.VikunjaImplement},
	}
	for _, r := range runs {
		if err := (&Holds{Store: q}).Held(ctx, r, limitHold); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.calls) != 0 {
		t.Fatalf("queued %+v for runs of no task, want nothing", q.calls)
	}
}

// heldExecutor is the Vikunja executor with task 5 open and the run in
// state.
func heldExecutor(t *testing.T, state string) (*Executor, *fakeVikunja) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	rs := runs{}
	if state != "" {
		rs[runName] = store.RunInfo{Name: runName, Family: run.VikunjaImplement, State: state}
	}
	return executor(f, rs), f
}

func TestHeldNoticeOnlyWhileTheRunIsHeld(t *testing.T) {
	note := route.HoldActions(5, 0, limitHold, 0)[0]
	ex, f := heldExecutor(t, store.RunSubmitting)
	if err := ex.Execute(ctx, note); err != nil {
		t.Fatal(err)
	}
	want := notice.QueuedText("", limitHold)
	if cs := f.comments[5]; len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want the one hold notice %q", cs, want)
	}
	if err := ex.Execute(ctx, note); err != nil || len(f.comments[5]) != 1 {
		t.Fatalf("a repeated hold notice: %v, %d comments; want still one", err, len(f.comments[5]))
	}
	for _, state := range []string{"active", store.RunFinished, ""} { // "": a run Gordon does not know
		gone, f := heldExecutor(t, state)
		if err := gone.Execute(ctx, note); err != nil || len(f.comments[5]) != 0 {
			t.Fatalf("the notice of a run %q: %v, %d comments; want none", state, err, len(f.comments[5]))
		}
	}
	bad := note
	bad.Key, bad.Detail = note.Key+":bad", "nonsense"
	if err := ex.Execute(ctx, bad); !worker.IsPermanent(err) || !strings.Contains(err.Error(), "bad hold detail") {
		t.Fatalf("a bad hold detail: %v, want a permanent refusal", err)
	}
}

// TestHeldFollowUpNoticeNamesTheRetractComment: a follow-up held behind
// its task's run posts the notice naming the owner's trigger and the
// retract word.
func TestHeldFollowUpNoticeNamesTheRetractComment(t *testing.T) {
	hold := notice.Hold{Run: runName, Reason: notice.HoldTask, Holder: "vik-5-gordon-impl-opus", Retractable: true}
	note := route.HoldActions(5, 7, hold, 0)[0]
	ex, f := heldExecutor(t, store.RunSubmitting)
	ex.Policy.Trigger = "@bot"
	if err := ex.Execute(ctx, note); err != nil {
		t.Fatal(err)
	}
	want := "<p>HOLD YOUR HORSES. KELOS TASK <code>" + runName + "</code> WAITS IN LINE: THIS TASK IS ANSWERED BY " +
		"KELOS TASK <code>vik-5-gordon-impl-opus</code> FIRST. IT STARTS BY ITSELF ONCE THAT CLEARS. " +
		"<code>@bot retract</code> TAKES IT BACK UNTIL THEN.</p>"
	if cs := f.comments[5]; len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want the one hold notice %q", cs, want)
	}
}

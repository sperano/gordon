package asklane

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// askRunning and askWaiting are the status changes an ask makes on ask
// task 2077: running when it starts, waiting on the owner once answered.
// idle are the statuses in which an answer that leaves 2077's status as
// it stands notifies the owner.
var (
	askRunning = route.StatusChange{TaskID: 2077, Status: route.StatusRunning,
		From: []string{route.StatusBacklog, route.StatusWaitingOnYou}}
	askWaiting = route.StatusChange{TaskID: 2077, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusRunning, route.StatusBacklog}}
	idle = []store.TaskStatus{store.StatusBacklog, store.StatusQueued, store.StatusWaitingOnYou,
		store.StatusReview, store.StatusReadyToMerge}
)

func expectAnswers(t *testing.T, s *fakeStore, want ...store.AskAnswer) {
	t.Helper()
	if !reflect.DeepEqual(s.answers, want) {
		t.Errorf("answers %+v\nwant %+v", s.answers, want)
	}
}

func expectStatuses(t *testing.T, s *fakeStore, want ...route.StatusChange) {
	t.Helper()
	if !reflect.DeepEqual(s.statuses, want) {
		t.Errorf("statuses %+v\nwant %+v", s.statuses, want)
	}
}

// askTaskHarness is a harness whose task 2077 is in ask mode.
func askTaskHarness(rt *fakeRuntime) *harness {
	h := newHarness(readySession(), rt)
	h.store.modes = map[int64]store.TaskMode{2077: store.ModeAsk}
	return h
}

// TestAskTaskRunsUntilAnswered: an ask on an ask task makes it running
// from the backlog or waiting on the owner, and its reply, recorded with
// the change, leaves it waiting on the owner.
func TestAskTaskRunsUntilAnswered(t *testing.T) {
	h := askTaskHarness(&fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
	expectStatuses(t, h.store, askRunning, askWaiting)
	expectAnswers(t, h.store, store.AskAnswer{Change: &askWaiting, Notify: idle})
}

// TestAskTaskHeldStaysRunning: an ask held back by its Session makes
// the ask task running, and nothing leaves it waiting before the reply.
func TestAskTaskHeldStaysRunning(t *testing.T) {
	h := askTaskHarness(&fakeRuntime{})
	h.kelos.session = idleSession()
	err := h.ex.Execute(context.Background(), askAction(t))
	expectDeferred(t, err, errResuming, LimitSession)
	expectStatuses(t, h.store, askRunning)
}

// TestAskTaskStatusFailureRetries: a failed running write fails the
// attempt, retried, before anything is posted.
func TestAskTaskStatusFailureRetries(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := askTaskHarness(rt)
	h.store.statusErr = errDown
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errDown) || err.Error() != "marking task 2077 running: down" {
		t.Fatalf("err %v, want marking task 2077 running: down", err)
	}
	if len(rt.requests) != 0 || len(h.dialed) != 0 {
		t.Errorf("requests %+v, dialed %v; want none", rt.requests, h.dialed)
	}
}

// TestAskTaskReplyRecordedChangesNothing: an ask whose reply is recorded
// already (a retry after a lost answer) changes no status again.
func TestAskTaskReplyRecordedChangesNothing(t *testing.T) {
	h := askTaskHarness(&fakeRuntime{})
	h.store.recorded = map[string]bool{replyKey: true}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectStatuses(t, h.store)
	expectAnswers(t, h.store)
}

// TestOtherModeAskNotifiesWhenIdle: an ask on a task in any other mode
// (a question on a do task) changes no status, which its runs own, and
// its reply notifies the owner while the task has no live run.
func TestOtherModeAskNotifiesWhenIdle(t *testing.T) {
	for _, mode := range []store.TaskMode{store.ModeDo, store.ModeOps} {
		t.Run(string(mode), func(t *testing.T) {
			h := newHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
			h.store.modes = map[int64]store.TaskMode{2077: mode}
			if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
				t.Fatal(err)
			}
			expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
			expectStatuses(t, h.store)
			expectAnswers(t, h.store, store.AskAnswer{Notify: idle})
		})
	}
}

// TestGlobalChatKeepsStatus: a chat on the global chat task changes no
// status, whatever the task's mode.
func TestGlobalChatKeepsStatus(t *testing.T) {
	h := globalHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	h.store.modes = map[int64]store.TaskMode{globalID: store.ModeAsk}
	if err := h.ex.Execute(context.Background(), chatAction(t, globalID, "what changed?", taskedValue)); err != nil {
		t.Fatal(err)
	}
	expectStatuses(t, h.store)
	expectAnswers(t, h.store)
}

package asklane

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
)

// TestAskResumesAnIdleSession: an idle-suspended Session is asked to
// resume, once, and the ask waits for it; nothing is dialed.
func TestAskResumesAnIdleSession(t *testing.T) {
	h := newHarness(idleSession(), &fakeRuntime{})
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	if !reflect.DeepEqual(h.kelos.resumes, []string{"resume-1"}) {
		t.Errorf("resumes %v, want one", h.kelos.resumes)
	}
	requested := idleSession()
	requested.Metadata.Annotations = map[string]string{kelos.ResumeRequestAnnotation: "resume-0"}
	h.kelos.session = requested
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	if len(h.kelos.resumes) != 1 || len(h.dialed) != 0 {
		t.Errorf("resumes %v, dialed %v; want no second request, nothing dialed", h.kelos.resumes, h.dialed)
	}
}

// TestAskResumesAgainAfterAnAcknowledgedResume: the request and its
// acknowledgement of an earlier resume stay on the Session; its next
// idle suspension gets a request of its own.
func TestAskResumesAgainAfterAnAcknowledgedResume(t *testing.T) {
	s := idleSession()
	s.Metadata.Annotations = map[string]string{kelos.ResumeRequestAnnotation: "resume-0",
		kelos.ResumeAckAnnotation: "resume-0"}
	h := newHarness(s, &fakeRuntime{})
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	if !reflect.DeepEqual(h.kelos.resumes, []string{"resume-1"}) || len(h.dialed) != 0 {
		t.Errorf("resumes %v, dialed %v; want a new request, nothing dialed", h.kelos.resumes, h.dialed)
	}
}

// TestAskResumeRace: a resume write that lost a race with another write
// to the Session (a Conflict) defers the ask, to read it again.
func TestAskResumeRace(t *testing.T) {
	unacked := readySession()
	unacked.Metadata.Annotations = map[string]string{kelos.ResumeRequestAnnotation: "r"}
	conflict := &kelos.Error{Op: "patch-session", Status: http.StatusConflict, Reason: "Conflict"}
	for name, s := range map[string]kelos.Session{"request": idleSession(), "acknowledgement": unacked} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(s, &fakeRuntime{})
			h.kelos.patchErr = conflict
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
			if len(h.kelos.resumes)+h.kelos.acks != 1 || len(h.dialed) != 0 {
				t.Errorf("resumes %v, acks %d, dialed %v; want one write, nothing dialed", h.kelos.resumes,
					h.kelos.acks, h.dialed)
			}
		})
	}
}

// TestAskAcknowledgesTheResume: the first ask on a resumed Session
// acknowledges its resume request (which starts its idle period), then
// posts.
func TestAskAcknowledgesTheResume(t *testing.T) {
	s := readySession()
	s.Metadata.Annotations = map[string]string{kelos.ResumeRequestAnnotation: "resume-1"}
	h := newHarness(s, &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if h.kelos.acks != 1 || len(h.store.entries) != 1 {
		t.Errorf("acks %d, entries %d; want 1, 1", h.kelos.acks, len(h.store.entries))
	}
	s.Metadata.Annotations[kelos.ResumeAckAnnotation] = "resume-1"
	h = newHarness(s, &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil || h.kelos.acks != 0 {
		t.Errorf("acknowledged request: err %v, acks %d; want none", err, h.kelos.acks)
	}
}

func TestAskSessionNotReady(t *testing.T) {
	for name, edit := range map[string]func(*kelos.Session){
		"pending":   func(s *kelos.Session) { s.Status.Phase = kelos.SessionPending },
		"no phase":  func(s *kelos.Session) { s.Status.Phase = "" },
		"no pod":    func(s *kelos.Session) { s.Status.PodName = "" },
		"suspended": func(s *kelos.Session) { s.Status.Phase = kelos.SessionSuspended },
	} {
		t.Run(name, func(t *testing.T) {
			s := readySession()
			edit(&s)
			h := newHarness(s, &fakeRuntime{})
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNotReady, LimitSession)
			if len(h.dialed) != 0 || len(h.kelos.resumes) != 0 {
				t.Errorf("dialed %v, resumes %v", h.dialed, h.kelos.resumes)
			}
		})
	}
}

// TestAskSessionErrors: a Session missing, failed or suspended by its
// owner, and failed reads and writes, are retried (attempts counted),
// with what went wrong.
func TestAskSessionErrors(t *testing.T) {
	yes := true
	failed := readySession()
	failed.Status.Phase, failed.Status.Message = kelos.SessionFailed, "image pull failed"
	bySpec := idleSession()
	bySpec.Spec.Suspend = &yes
	unacked := readySession()
	unacked.Metadata.Annotations = map[string]string{kelos.ResumeRequestAnnotation: "r"}
	notFound := &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	cases := map[string]struct {
		s        kelos.Session
		getErr   error
		patchErr error
		want     string
	}{
		"not found":      {readySession(), notFound, nil, "session ask-gordon not found"},
		"read failed":    {readySession(), errDown, nil, "down"},
		"failed":         {failed, nil, nil, "session ask-gordon failed: image pull failed"},
		"suspended":      {bySpec, nil, nil, "session ask-gordon is suspended by its spec"},
		"resume refused": {idleSession(), nil, errDown, "requesting session ask-gordon resume: down"},
		"ack refused":    {unacked, nil, errDown, "acknowledging session ask-gordon resume: down"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(c.s, &fakeRuntime{})
			h.kelos.getErr, h.kelos.patchErr = c.getErr, c.patchErr
			err := h.ex.Execute(context.Background(), askAction(t))
			if err == nil || err.Error() != c.want || outcome.IsPermanent(err) {
				t.Fatalf("err %v, want %q, retried", err, c.want)
			}
			if len(h.dialed) != 0 {
				t.Errorf("dialed %v", h.dialed)
			}
		})
	}
}

func TestAskDialFails(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.ex.Dial = func(context.Context, string) (Stream, error) { return nil, errDown }
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errDown) || err.Error() != "connecting to session ask-gordon: down" {
		t.Fatalf("err %v", err)
	}
}

func TestAskRecordFails(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	h.store.recordErr = errDown
	if err := h.ex.Execute(context.Background(), askAction(t)); !errors.Is(err, errDown) {
		t.Fatalf("err %v, want the store's", err)
	}
}

// TestAskMalformed: an action that names no Session, task or value, or
// whose detail is no ask, is refused for good.
func TestAskMalformed(t *testing.T) {
	good := askAction(t)
	cases := map[string]func(*action.Action){
		"bad detail": func(a *action.Action) { a.Detail = "{" },
		"no task":    func(a *action.Action) { a.Detail = `{"text":"x"}` },
		"no session": func(a *action.Action) { a.Target = "kelos-session/kelos-agents" },
		"empty name": func(a *action.Action) { a.Target = "kelos-session/kelos-agents/" },
		"no value":   func(a *action.Action) { a.Value = "" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			a := good
			edit(&a)
			h := newHarness(readySession(), &fakeRuntime{})
			if err := h.ex.Execute(context.Background(), a); !outcome.IsPermanent(err) {
				t.Errorf("Execute: %v, want permanent", err)
			}
			if _, err := h.ex.Recover(context.Background(), a); !outcome.IsPermanent(err) {
				t.Errorf("Recover: %v, want permanent", err)
			}
		})
	}
}

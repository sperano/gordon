package sessionrestart_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/sessionrestart"
	"github.com/sperano/gordon/internal/store"
)

const (
	session = "ask-gordon"
	pod     = "ask-gordon-0"
	task    = 42
	value   = "42/web-k1"
	author  = "gordon"
	key     = "session-restart/ask-gordon/42/web-k1"
)

// requested is when the restart's command was received.
var requested = time.Date(2026, 12, 30, 4, 30, 0, 500_000_000, time.UTC)

// fakeKelos is the Session and its pod as the API server holds them; a
// delete removes the pod, as the API server does (a UID that is no
// longer the pod's is a Conflict, a pod gone a NotFound).
type fakeKelos struct {
	session    kelos.Session
	sessionErr error
	pod        *kelos.Pod
	podErr     error
	deleteErr  error
	deleted    []string
}

func (f *fakeKelos) GetSession(context.Context, string) (kelos.Session, error) {
	return f.session, f.sessionErr
}

func (f *fakeKelos) GetPod(context.Context, string) (kelos.Pod, error) {
	if f.podErr != nil {
		return kelos.Pod{}, f.podErr
	}
	if f.pod == nil {
		return kelos.Pod{}, &kelos.Error{Op: "get-pod", Status: http.StatusNotFound}
	}
	return *f.pod, nil
}

func (f *fakeKelos) DeletePod(_ context.Context, name, uid string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if f.pod == nil {
		return &kelos.Error{Op: "delete-pod", Status: http.StatusNotFound}
	}
	if f.pod.Metadata.UID != uid {
		return &kelos.Error{Op: "delete-pod", Status: http.StatusConflict}
	}
	f.deleted = append(f.deleted, name+"/"+uid)
	f.pod = nil
	return nil
}

// fakeStore records keyed entries once per key, as the store does.
type fakeStore struct {
	entries []store.TranscriptEntry
	err     error
}

func (f *fakeStore) RecordKeyedEntry(_ context.Context, e store.TranscriptEntry) error {
	if f.err != nil {
		return f.err
	}
	if !slices.ContainsFunc(f.entries, func(x store.TranscriptEntry) bool { return x.Key == e.Key }) {
		f.entries = append(f.entries, e)
	}
	return nil
}

func readySession() kelos.Session {
	var s kelos.Session
	s.Metadata.Name, s.Status.Phase, s.Status.PodName = session, kelos.SessionReady, pod
	return s
}

func podCreated(uid, at string) *kelos.Pod {
	return &kelos.Pod{Metadata: kelos.Metadata{Name: pod, UID: uid, CreationTimestamp: at}}
}

func restartAction() action.Action {
	a := action.New(action.RestartSession, action.KelosSession("kelos-agents", session), value)
	a.Detail = `{"task":42,"requested_at":"2026-12-30T04:30:00.5Z"}`
	return a
}

func run(t *testing.T, k *fakeKelos, s *fakeStore) error {
	t.Helper()
	ex := &sessionrestart.Executor{Kelos: k, Store: s, Author: author}
	return ex.Execute(context.Background(), restartAction())
}

// wantNotice checks the store holds exactly one notice, the one given.
func wantNotice(t *testing.T, s *fakeStore, key, detail, body string) {
	t.Helper()
	want := store.TranscriptEntry{TaskID: task, Source: store.SourceGordon, Kind: store.KindNotice, Author: author,
		Detail: detail, Ref: session, Key: key, Body: body}
	if len(s.entries) != 1 || s.entries[0] != want {
		t.Fatalf("entries %+v, want [%+v]", s.entries, want)
	}
}

const restartedBody = "Session ask-gordon restarted: its pod ask-gordon-0 was deleted, and Kelos starts a new one. " +
	"Its workspace and this conversation are kept; a turn under way was cut off."

const replacedBody = "Session ask-gordon restarted: its pod ask-gordon-0 was already gone or being replaced, " +
	"and Kelos starts a new one. Its workspace and this conversation are kept."

const freshBody = "Session ask-gordon restarted: its pod ask-gordon-0 started after the restart was requested, " +
	"so it was left running. Its workspace and this conversation are kept."

func TestRestartDeletesThePodByUID(t *testing.T) {
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z")}
	s := &fakeStore{}
	if err := run(t, k, s); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.deleted, []string{"ask-gordon-0/p1"}) {
		t.Errorf("deleted %v", k.deleted)
	}
	wantNotice(t, s, key, sessionrestart.DetailRestarted, restartedBody)
}

func TestRestartRetriedAfterALostAnswerDeletesNoNewPod(t *testing.T) {
	// The first attempt's delete was made, its notice not recorded: the
	// pod the StatefulSet made since is younger than the request.
	k := &fakeKelos{session: readySession(), pod: podCreated("p2", "2026-12-30T04:30:05Z")}
	s := &fakeStore{}
	if err := run(t, k, s); err != nil {
		t.Fatal(err)
	}
	if len(k.deleted) != 0 {
		t.Errorf("deleted %v, want none", k.deleted)
	}
	wantNotice(t, s, key, sessionrestart.DetailRestarted, freshBody)
}

func TestRestartDeletesAPodOfTheRequestsSecond(t *testing.T) {
	// The API server's timestamps have no fraction: a pod of the same
	// second may predate the request, so it is restarted.
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-30T04:30:00Z")}
	if err := run(t, k, &fakeStore{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.deleted, []string{"ask-gordon-0/p1"}) {
		t.Errorf("deleted %v", k.deleted)
	}
}

func TestRestartWithoutARequestTimeDeletesThePod(t *testing.T) {
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-30T05:00:00Z")}
	a := restartAction()
	a.Detail = `{"task":42}`
	ex := &sessionrestart.Executor{Kelos: k, Store: &fakeStore{}, Author: author}
	if err := ex.Execute(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.deleted, []string{"ask-gordon-0/p1"}) {
		t.Errorf("deleted %v", k.deleted)
	}
}

func TestRestartOfAPodGoneOrGoingDeletesNothing(t *testing.T) {
	going := podCreated("p1", "2026-12-29T10:00:00Z")
	going.Metadata.DeletionTimestamp = "2026-12-30T04:30:01Z"
	for name, p := range map[string]*kelos.Pod{"gone": nil, "going": going} {
		t.Run(name, func(t *testing.T) {
			k := &fakeKelos{session: readySession(), pod: p}
			s := &fakeStore{}
			if err := run(t, k, s); err != nil {
				t.Fatal(err)
			}
			if len(k.deleted) != 0 {
				t.Errorf("deleted %v, want none", k.deleted)
			}
			wantNotice(t, s, key, sessionrestart.DetailRestarted, replacedBody)
		})
	}
}

func TestRestartDeleteConflictIsARestart(t *testing.T) {
	// The pod was made again between the read and the delete.
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z"),
		deleteErr: &kelos.Error{Op: "delete-pod", Status: http.StatusConflict}}
	s := &fakeStore{}
	if err := run(t, k, s); err != nil {
		t.Fatal(err)
	}
	wantNotice(t, s, key, sessionrestart.DetailRestarted, replacedBody)
}

func TestRestartPodGoneBeforeItsDeleteIsARestart(t *testing.T) {
	// The pod was read, then gone before the delete reached it.
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z"),
		deleteErr: &kelos.Error{Op: "delete-pod", Status: http.StatusNotFound}}
	s := &fakeStore{}
	if err := run(t, k, s); err != nil {
		t.Fatal(err)
	}
	wantNotice(t, s, key, sessionrestart.DetailRestarted, replacedBody)
}

func TestRestartWithNoPodWakesNothing(t *testing.T) {
	missing := &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	deleting := readySession()
	deleting.Metadata.DeletionTimestamp = "2026-12-30T04:00:00Z"
	suspended := readySession()
	suspended.Status.Phase, suspended.Status.PodName = kelos.SessionSuspended, ""
	unknown := readySession()
	unknown.Status.Phase, unknown.Status.PodName = "", ""
	for _, tc := range []struct {
		name    string
		session kelos.Session
		err     error
		body    string
	}{
		{"missing", kelos.Session{}, missing, "Session ask-gordon does not exist: nothing to restart."},
		{"deleting", deleting, nil, "Session ask-gordon is being deleted: nothing to restart."},
		{"suspended", suspended, nil,
			"Session ask-gordon has no pod to restart (phase Suspended): its next message starts it."},
		{"no phase", unknown, nil,
			"Session ask-gordon has no pod to restart (phase unknown): its next message starts it."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &fakeKelos{session: tc.session, sessionErr: tc.err, pod: podCreated("p1", "2026-12-29T10:00:00Z")}
			s := &fakeStore{}
			if err := run(t, k, s); err != nil {
				t.Fatal(err)
			}
			if len(k.deleted) != 0 {
				t.Errorf("deleted %v, want none", k.deleted)
			}
			wantNotice(t, s, key, sessionrestart.DetailSkipped, tc.body)
		})
	}
}

func TestRestartRefusedGivesUpWithANotice(t *testing.T) {
	forbidden := &kelos.Error{Op: "delete-pod", Status: http.StatusForbidden, Message: "pods is forbidden"}
	for _, tc := range []struct {
		name string
		k    *fakeKelos
		body string
	}{
		{"delete", &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z"), deleteErr: forbidden},
			"Gordon could not restart Session ask-gordon (deleting pod ask-gordon-0: kelos delete-pod: HTTP 403: " +
				"pods is forbidden): check the worker's right to delete pods."},
		{"read", &fakeKelos{session: readySession(),
			podErr: &kelos.Error{Op: "get-pod", Status: http.StatusForbidden, Message: "pods is forbidden"}},
			"Gordon could not restart Session ask-gordon (reading pod ask-gordon-0: kelos get-pod: HTTP 403: " +
				"pods is forbidden): check the worker's right to read pods."},
		{"session", &fakeKelos{sessionErr: &kelos.Error{Op: "get-session", Status: http.StatusForbidden,
			Message: "sessions is forbidden"}, pod: podCreated("p1", "2026-12-29T10:00:00Z")},
			"Gordon could not restart Session ask-gordon (reading session ask-gordon: kelos get-session: HTTP 403: " +
				"sessions is forbidden): check the worker's right to read Sessions."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{}
			err := run(t, tc.k, s)
			if !outcome.IsPermanent(err) || !kelos.IsRefused(err) {
				t.Fatalf("err %v, want a permanent refusal", err)
			}
			if len(tc.k.deleted) != 0 {
				t.Errorf("deleted %v, want none", tc.k.deleted)
			}
			wantNotice(t, s, key+sessionrestart.RefusedKeySuffix, sessionrestart.DetailRefused, tc.body)
		})
	}
}

func TestRestartRefusalQuotesTheReasonCut(t *testing.T) {
	// A multi-byte rune: a cut by bytes would split one.
	long := strings.Repeat("é", sessionrestart.MaxReason+50)
	k := &fakeKelos{session: readySession(), podErr: &kelos.Error{Op: "get-pod", Status: http.StatusForbidden, Message: long}}
	s := &fakeStore{}
	if err := run(t, k, s); !outcome.IsPermanent(err) {
		t.Fatalf("err %v, want permanent", err)
	}
	reason := []rune("reading pod ask-gordon-0: kelos get-pod: HTTP 403: " + long)
	want := "Gordon could not restart Session ask-gordon (" + string(reason[:sessionrestart.MaxReason]) +
		"…): check the worker's right to read pods."
	wantNotice(t, s, key+sessionrestart.RefusedKeySuffix, sessionrestart.DetailRefused, want)
}

func TestRestartServerErrorIsRetriedWithoutANotice(t *testing.T) {
	unavailable := &kelos.Error{Op: "get-session", Status: http.StatusServiceUnavailable}
	k := &fakeKelos{sessionErr: unavailable}
	s := &fakeStore{}
	err := run(t, k, s)
	if err == nil || outcome.IsPermanent(err) || !errors.Is(err, unavailable) {
		t.Fatalf("err %v, want a retried failure", err)
	}
	if len(s.entries) != 0 {
		t.Errorf("entries %+v, want none", s.entries)
	}
}

func TestRestartDeleteServerErrorIsRetriedWithoutANotice(t *testing.T) {
	unavailable := &kelos.Error{Op: "delete-pod", Status: http.StatusServiceUnavailable}
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z"), deleteErr: unavailable}
	s := &fakeStore{}
	err := run(t, k, s)
	if err == nil || outcome.IsPermanent(err) || !errors.Is(err, unavailable) {
		t.Fatalf("err %v, want a retried failure", err)
	}
	if len(s.entries) != 0 {
		t.Errorf("entries %+v, want none", s.entries)
	}
}

func TestRestartNoticeWriteFailureIsRetried(t *testing.T) {
	boom := errors.New("db down")
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z")}
	err := run(t, k, &fakeStore{err: boom})
	if !errors.Is(err, boom) || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want the write's, retried", err)
	}
}

func TestRestartBadActionIsPermanent(t *testing.T) {
	for name, mutate := range map[string]func(*action.Action){
		"detail":   func(a *action.Action) { a.Detail = "{" },
		"task":     func(a *action.Action) { a.Detail = `{"task":0}` },
		"target":   func(a *action.Action) { a.Target = "kelos-session/kelos-agents" },
		"no value": func(a *action.Action) { a.Value = "" },
	} {
		t.Run(name, func(t *testing.T) {
			a := restartAction()
			mutate(&a)
			k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z")}
			ex := &sessionrestart.Executor{Kelos: k, Store: &fakeStore{}, Author: author}
			if err := ex.Execute(context.Background(), a); !outcome.IsPermanent(err) {
				t.Fatalf("err %v, want permanent", err)
			}
			if len(k.deleted) != 0 {
				t.Errorf("deleted %v", k.deleted)
			}
		})
	}
}

func TestRestartRefusalWhoseNoticeFailsIsRetried(t *testing.T) {
	boom := errors.New("db down")
	forbidden := &kelos.Error{Op: "delete-pod", Status: http.StatusForbidden}
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "2026-12-29T10:00:00Z"), deleteErr: forbidden}
	err := run(t, k, &fakeStore{err: boom})
	if !errors.Is(err, boom) || !errors.Is(err, forbidden) || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want the refusal and the write's, retried", err)
	}
}

func TestRestartDeletesAPodOfAnUnreadableCreationTime(t *testing.T) {
	k := &fakeKelos{session: readySession(), pod: podCreated("p1", "not-a-time")}
	s := &fakeStore{}
	if err := run(t, k, s); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.deleted, []string{"ask-gordon-0/p1"}) {
		t.Errorf("deleted %v", k.deleted)
	}
	wantNotice(t, s, key, sessionrestart.DetailRestarted, restartedBody)
}

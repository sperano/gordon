package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const (
	task     = 5
	otherUID = "0b1c2d3e-0000-4000-8000-000000000002"
	runUID   = "0b1c2d3e-0000-4000-8000-000000000001"
	runOf5   = "vik-5-gordon-impl-opus"
	// inboxOf5 is runOf5's current generation, its pod's inbox label.
	inboxOf5 = "42"
	file     = "{\"a\":1}\n"
	// fileSHA is sha256sum of file, computed outside Go.
	fileSHA = "e346432021b04179518d9614f3560ccd71354a4ee101ddcb893d6959a9d6301c"
	// task5ID is ID(task), as TestIDIsTheTaskNameUUID pins it.
	task5ID = "7f7cff8a-386f-5c39-8d22-283d6fcd7f8f"
)

var testKey = []byte(strings.Repeat("k", mcp.MinKeyBytes))

// fakeStore keeps sessions by task and UID and, like the store, accepts
// an upload only for a UID that is a run of the uploading task (runs).
type fakeStore struct {
	runs     map[string]struct{ task int64 }
	sessions map[int64]map[string]store.Session
	latest   map[int64]string
	err      error
	// asks are the ask deliveries (fakeAsks, ask_token_test.go).
	asks fakeAsks
}

func newFakeStore() *fakeStore {
	return &fakeStore{runs: map[string]struct{ task int64 }{runUID: {task}, otherUID: {task + 1}},
		sessions: map[int64]map[string]store.Session{}, latest: map[int64]string{}}
}

func (f *fakeStore) PutSession(_ context.Context, p store.SessionPut) (store.Session, error) {
	if f.err != nil {
		return store.Session{}, f.err
	}
	if p.TaskUID == "" && p.RunName == runOf5 && strconv.FormatInt(p.InboxID, 10) == inboxOf5 {
		p.TaskUID = runUID
	}
	if r, ok := f.runs[p.TaskUID]; !ok || r.task != p.TaskID {
		return store.Session{}, store.ErrNotTaskRun
	}
	sum := sha256.Sum256(p.Body)
	s := store.Session{TaskUID: p.TaskUID, TaskID: p.TaskID, RunName: runOf5, SessionID: p.SessionID,
		Body: p.Body, Bytes: int64(len(p.Body)), SHA256: sum[:]}
	if f.sessions[p.TaskID] == nil {
		f.sessions[p.TaskID] = map[string]store.Session{}
	}
	f.sessions[p.TaskID][p.TaskUID] = s
	f.latest[p.TaskID] = p.TaskUID
	s.Body = nil
	return s, nil
}

func (f *fakeStore) SessionOf(_ context.Context, taskID int64, uid string) (store.Session, error) {
	if f.err != nil {
		return store.Session{}, f.err
	}
	s, ok := f.sessions[taskID][uid]
	if !ok {
		return store.Session{}, store.ErrNoSession
	}
	return s, nil
}

func (f *fakeStore) LatestSession(ctx context.Context, taskID int64) (store.Session, error) {
	if f.err != nil {
		return store.Session{}, f.err
	}
	uid, ok := f.latest[taskID]
	if !ok {
		return store.Session{}, store.ErrNoSession
	}
	return f.SessionOf(ctx, taskID, uid)
}

// fixture is a handler over a fresh fake store, recording what it
// observes.
type fixture struct {
	h        *Handler
	mux      *http.ServeMux
	st       *fakeStore
	keys     *mcp.Keyring
	observed []string
	// projects are the ask Sessions of each project (ProjectSessions).
	projects map[string][]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	keys, err := mcp.NewKeyring(testKey)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{st: newFakeStore(), keys: keys, mux: http.NewServeMux(), projects: projectSessions}
	f.h = New(keys, f.st, func(project string) []string { return f.projects[project] },
		func(op, result string) { f.observed = append(f.observed, op+"/"+result) }, slog.New(slog.DiscardHandler))
	f.h.Register(f.mux)
	return f
}

// do sends a request as task's agent (no token when task is 0).
func (f *fixture) do(method, path string, body io.Reader, task int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	if task > 0 {
		req.Header.Set("Authorization", "Bearer "+f.keys.Mint(task))
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

// want fails unless rec has status and body, and the handler observed
// exactly the given results.
func (f *fixture) want(t *testing.T, rec *httptest.ResponseRecorder, status int, body string, observed ...string) {
	t.Helper()
	if rec.Code != status || rec.Body.String() != body {
		t.Fatalf("answer %d %q, want %d %q", rec.Code, rec.Body.String(), status, body)
	}
	if strings.Join(f.observed, ",") != strings.Join(observed, ",") {
		t.Fatalf("observed %v, want %v", f.observed, observed)
	}
}

func TestPutStoresTheFileUnderTheTaskSessionID(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task)
	f.want(t, rec, http.StatusOK, `{"task_uid":"`+runUID+`","run_name":"`+runOf5+`","session_id":"`+task5ID+
		`","bytes":8,"sha256":"`+fileSHA+`"}`+"\n", "put/ok")
	got := f.st.sessions[task][runUID]
	if string(got.Body) != file || got.SessionID != task5ID {
		t.Fatalf("stored %q under %s", got.Body, got.SessionID)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type %q", ct)
	}
}

func TestPutRefusesAnotherTasksRun(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodPut, Prefix+otherUID, strings.NewReader(file), task), http.StatusNotFound,
		errNotRun+"\n", "put/not_found")
	if len(f.st.sessions) != 0 {
		t.Fatalf("stored %v", f.st.sessions)
	}
}

// named is the by-name upload path of run name, generation inbox.
func named(name, inbox string) string {
	return Prefix + "run/" + name + "/" + inbox
}

func TestPutByNameStoresUnderTheRunsTaskUID(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodPut, named(runOf5, inboxOf5), strings.NewReader(file), task)
	if rec.Code != http.StatusOK {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
	got, ok := f.st.sessions[task][runUID]
	if !ok || string(got.Body) != file || got.SessionID != ID(task) {
		t.Fatalf("stored %+v, %v", got, ok)
	}
}

// TestPutByNameRefusesARunOfAnotherTaskOrNone: another task's run, an
// unknown run and a replaced generation of the run are all not found.
func TestPutByNameRefusesARunOfAnotherTaskOrNone(t *testing.T) {
	for _, c := range []struct {
		path string
		task int64
	}{{named(runOf5, inboxOf5), task + 1}, {named("unknown-run", inboxOf5), task}, {named(runOf5, "41"), task}} {
		f := newFixture(t)
		f.want(t, f.do(http.MethodPut, c.path, strings.NewReader(file), c.task),
			http.StatusNotFound, errNotRun+"\n", OpPut+"/"+ResultNotFound)
	}
}

func TestPutByNameRefusesBadNames(t *testing.T) {
	for _, name := range []string{"Upper", "-lead", "trail-", "a_b", strings.Repeat("a", run.MaxNameLength+1)} {
		f := newFixture(t)
		f.want(t, f.do(http.MethodPut, named(name, inboxOf5), strings.NewReader(file), task),
			http.StatusBadRequest, errName+"\n", OpPut+"/"+ResultInvalid)
	}
}

func TestPutByNameRefusesBadGenerations(t *testing.T) {
	for _, inbox := range []string{"0", "-1", "x", "1.5", "99999999999999999999"} {
		f := newFixture(t)
		f.want(t, f.do(http.MethodPut, named(runOf5, inbox), strings.NewReader(file), task),
			http.StatusBadRequest, errInbox+"\n", OpPut+"/"+ResultInvalid)
	}
}

func TestPutRefusesBadUIDs(t *testing.T) {
	for _, uid := range []string{"ABC-1", "latest", strings.Repeat("a", maxUIDLength+1)} {
		f := newFixture(t)
		f.want(t, f.do(http.MethodPut, Prefix+uid, strings.NewReader(file), task), http.StatusBadRequest,
			errUID+"\n", "put/invalid")
	}
}

func TestPutAcceptsTheLongestUID(t *testing.T) {
	f := newFixture(t)
	uid := strings.Repeat("a", maxUIDLength)
	f.st.runs[uid] = struct{ task int64 }{task}
	if rec := f.do(http.MethodPut, Prefix+uid, strings.NewReader(file), task); rec.Code != http.StatusOK {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
}

func TestPutRefusesAnEmptyFile(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodPut, Prefix+runUID, strings.NewReader(""), task), http.StatusBadRequest,
		errEmpty+"\n", "put/invalid")
}

func TestPutRefusesAFileOverTheCap(t *testing.T) {
	f := newFixture(t)
	f.h.maxBytes = int64(len(file)) - 1
	f.want(t, f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task), http.StatusRequestEntityTooLarge,
		errTooLarge+"\n", "put/invalid")
	if len(f.st.sessions) != 0 {
		t.Fatalf("stored %v", f.st.sessions)
	}
}

func TestPutAcceptsAFileAtTheCap(t *testing.T) {
	f := newFixture(t)
	f.h.maxBytes = int64(len(file))
	if rec := f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task); rec.Code != http.StatusOK {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
}

// failingReader fails its first read, like a client gone mid-upload.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestPutRefusesAnUnreadableBody(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodPut, Prefix+runUID, failingReader{}, task), http.StatusBadRequest, errBody+"\n",
		"put/invalid")
}

func TestStoreFailuresAnswer500(t *testing.T) {
	for _, c := range []struct{ method, path, op string }{
		{http.MethodPut, Prefix + runUID, OpPut},
		{http.MethodGet, Prefix + runUID, OpGet},
		{http.MethodGet, Prefix + "latest", OpLatest},
	} {
		f := newFixture(t)
		f.st.err = errors.New("database down")
		f.want(t, f.do(c.method, c.path, strings.NewReader(file), task), http.StatusInternalServerError,
			errInternal+"\n", c.op+"/unavailable")
	}
}

func TestGetAnswersTheRunsFile(t *testing.T) {
	f := newFixture(t)
	f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task)
	f.observed = nil
	rec := f.do(http.MethodGet, Prefix+runUID, nil, task)
	f.want(t, rec, http.StatusOK, file, "get/ok")
	wantHeaders(t, rec.Header())
}

func wantHeaders(t *testing.T, h http.Header) {
	t.Helper()
	for name, want := range map[string]string{"Content-Type": contentType, "Content-Length": "8",
		"Cache-Control": "no-store", HeaderSessionID: task5ID, HeaderTaskUID: runUID, HeaderRunName: runOf5,
		HeaderSHA256: fileSHA} {
		if got := h.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestGetRefusesBadUIDs(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodGet, Prefix+"ABC", nil, task), http.StatusBadRequest, errUID+"\n", "get/invalid")
}

func TestGetOfAnotherTasksSessionIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task)
	f.observed = nil
	f.want(t, f.do(http.MethodGet, Prefix+runUID, nil, task+1), http.StatusNotFound, errNone+"\n", "get/not_found")
}

func TestLatestAnswersTheTasksLastUpload(t *testing.T) {
	f := newFixture(t)
	f.st.runs[otherUID] = struct{ task int64 }{task}
	f.do(http.MethodPut, Prefix+otherUID, strings.NewReader("old\n"), task)
	f.do(http.MethodPut, Prefix+runUID, strings.NewReader(file), task)
	f.observed = nil
	rec := f.do(http.MethodGet, Prefix+"latest", nil, task)
	f.want(t, rec, http.StatusOK, file, "latest/ok")
	wantHeaders(t, rec.Header())
}

func TestLatestWithoutASessionIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task), http.StatusNotFound, errNone+"\n",
		"latest/not_found")
}

func TestRequestsNeedAValidToken(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodGet, Prefix+"latest", nil, 0)
	f.want(t, rec, http.StatusUnauthorized, errAuth+"\n", "latest/refused")
	if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="gordon-sessions"` {
		t.Fatalf("WWW-Authenticate %q", got)
	}
	other, err := mcp.NewKeyring([]byte(strings.Repeat("x", mcp.MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	f.observed = nil
	req := httptest.NewRequest(http.MethodPut, Prefix+runUID, strings.NewReader(file))
	req.Header.Set("Authorization", "Bearer "+other.Mint(task))
	rec = httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	f.want(t, rec, http.StatusUnauthorized, errAuth+"\n", "put/refused")
	if len(f.st.sessions) != 0 {
		t.Fatalf("stored %v", f.st.sessions)
	}
}

func TestBrowserOriginsAreRefused(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, Prefix+"latest", nil)
	req.Header.Set("Authorization", "Bearer "+f.keys.Mint(task))
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	f.want(t, rec, http.StatusForbidden, errOrigin+"\n", "latest/refused")
}

func TestRequestsPastTheSlotsAnswerBusy(t *testing.T) {
	f := newFixture(t)
	for range maxRequests {
		f.h.slots <- struct{}{}
	}
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task), http.StatusServiceUnavailable, errBusy+"\n",
		"latest/unavailable")
	<-f.h.slots
	f.observed = nil
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task), http.StatusNotFound, errNone+"\n",
		"latest/not_found")
}

func TestATaskHoldsOneSlotAtATime(t *testing.T) {
	f := newFixture(t)
	if !f.h.acquire(task) {
		t.Fatal("the first slot was refused")
	}
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task), http.StatusServiceUnavailable, errBusy+"\n",
		"latest/unavailable")
	f.observed = nil
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task+1), http.StatusNotFound, errNone+"\n",
		"latest/not_found")
	f.h.release(task)
	f.observed = nil
	f.want(t, f.do(http.MethodGet, Prefix+"latest", nil, task), http.StatusNotFound, errNone+"\n",
		"latest/not_found")
	if len(f.h.inFlight) != 0 || len(f.h.slots) != 0 {
		t.Fatalf("in flight %v with %d slots taken after every request ended, want none", f.h.inFlight,
			len(f.h.slots))
	}
}

func TestAFullSharedPoolTakesNoTaskSlot(t *testing.T) {
	f := newFixture(t)
	for range maxRequests {
		f.h.slots <- struct{}{}
	}
	if f.h.acquire(task) {
		t.Fatal("acquired a slot past the shared pool")
	}
	if n := f.h.inFlight[task]; n != 0 {
		t.Fatalf("task holds %d slots after a refusal, want 0", n)
	}
}

// deadlineStore records the deadline of the context a read gets.
type deadlineStore struct {
	*fakeStore
	deadline time.Time
}

func (d *deadlineStore) LatestSession(ctx context.Context, taskID int64) (store.Session, error) {
	d.deadline, _ = ctx.Deadline()
	return d.fakeStore.LatestSession(ctx, taskID)
}

// deadlineRecorder records the connection deadlines a handler sets
// through http.ResponseController.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.read = t
	return nil
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.write = t
	return nil
}

func TestRequestsRunWithinTheTransferTimeout(t *testing.T) {
	keys, err := mcp.NewKeyring(testKey)
	if err != nil {
		t.Fatal(err)
	}
	st := &deadlineStore{fakeStore: newFakeStore()}
	mux := http.NewServeMux()
	New(keys, st, nil, nil, slog.New(slog.DiscardHandler)).Register(mux)
	req := httptest.NewRequest(http.MethodGet, Prefix+"latest", nil)
	req.Header.Set("Authorization", "Bearer "+keys.Mint(task))
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	before := time.Now()
	mux.ServeHTTP(rec, req)
	if st.deadline.Before(before.Add(TransferTimeout)) || st.deadline.After(time.Now().Add(TransferTimeout)) {
		t.Fatalf("deadline %v, want %v after the request", st.deadline, TransferTimeout)
	}
	if !rec.read.Equal(st.deadline) || !rec.write.Equal(st.deadline) {
		t.Fatalf("connection deadlines read %v write %v, want both the request's %v", rec.read, rec.write,
			st.deadline)
	}
}

// TestBearerSchemeIsCaseInsensitiveAndSingle: the token is read from
// exactly one Authorization header, its scheme in any case (RFC 6750);
// two headers are refused even when both carry the token.
func TestBearerSchemeIsCaseInsensitiveAndSingle(t *testing.T) {
	for name, tc := range map[string]struct {
		schemes  []string
		status   int
		body     string
		observed string
	}{
		"lower case scheme": {[]string{"bearer "}, http.StatusNotFound, errNone + "\n", "latest/not_found"},
		"two headers":       {[]string{"Bearer ", "Bearer "}, http.StatusUnauthorized, errAuth + "\n", "latest/refused"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			req := httptest.NewRequest(http.MethodGet, Prefix+"latest", nil)
			for _, s := range tc.schemes {
				req.Header.Add("Authorization", s+f.keys.Mint(task))
			}
			rec := httptest.NewRecorder()
			f.mux.ServeHTTP(rec, req)
			f.want(t, rec, tc.status, tc.body, tc.observed)
		})
	}
}

func (f *fakeStore) PutAskSession(_ context.Context, taskID int64, sessionID string, body []byte) (store.Session,
	error) {
	if f.err != nil {
		return store.Session{}, f.err
	}
	for other, stored := range f.sessions {
		if _, ok := stored[sessionID]; ok && other != taskID {
			return store.Session{}, store.ErrNotTaskRun
		}
	}
	sum := sha256.Sum256(body)
	s := store.Session{TaskUID: sessionID, TaskID: taskID, RunName: store.AskRunName, SessionID: sessionID,
		Body: body, Bytes: int64(len(body)), SHA256: sum[:]}
	if f.sessions[taskID] == nil {
		f.sessions[taskID] = map[string]store.Session{}
	}
	f.sessions[taskID][sessionID] = s
	f.latest[taskID] = sessionID
	s.Body = nil
	return s, nil
}

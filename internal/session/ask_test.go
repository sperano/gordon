package session

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// doAsk sends a request with token as its bearer token (none when
// empty).
func (f *fixture) doAsk(t *testing.T, method, path string, body io.Reader, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

func TestAskPutStoresTheTasksConversation(t *testing.T) {
	f := newFixture(t)
	rec := f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), f.keys.MintAsk(task))
	f.want(t, rec, http.StatusOK, `{"task_uid":"`+task5ID+`","run_name":"`+store.AskRunName+`","session_id":"`+
		task5ID+`","bytes":8,"sha256":"`+fileSHA+`"}`+"\n", "ask_put/ok")
	if got := f.st.sessions[task][task5ID]; string(got.Body) != file || got.SessionID != task5ID {
		t.Fatalf("stored %+v", got)
	}
}

// TestAskLatestIsTheTasksLatest: an ask resumes what the task's run
// stored last, and a run what the ask stored last.
func TestAskLatestIsTheTasksLatest(t *testing.T) {
	f := newFixture(t)
	ask := f.keys.MintAsk(task)
	f.do(http.MethodPut, Prefix+runUID, strings.NewReader("run\n"), task)
	f.observed = nil
	f.want(t, f.doAsk(t, http.MethodGet, pathAskLatest, nil, ask), http.StatusOK, "run\n", "ask_latest/ok")
	f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), ask)
	f.observed = nil
	rec := f.do(http.MethodGet, pathLatest, nil, task)
	f.want(t, rec, http.StatusOK, file, "latest/ok")
	if got := rec.Header().Get(HeaderTaskUID); got != task5ID {
		t.Fatalf("%s = %q, want the ask row's %q", HeaderTaskUID, got, task5ID)
	}
	if got := rec.Header().Get(HeaderRunName); got != store.AskRunName {
		t.Fatalf("%s = %q, want %q", HeaderRunName, got, store.AskRunName)
	}
}

func TestAskLatestWithoutASessionIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.want(t, f.doAsk(t, http.MethodGet, pathAskLatest, nil, f.keys.MintAsk(task)), http.StatusNotFound,
		errNone+"\n", "ask_latest/not_found")
}

func TestAskRoutesTakeAnAskTokenNamingItsAgent(t *testing.T) {
	f := newFixture(t)
	token, err := f.keys.MintAskAs(task, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	if rec := f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), token); rec.Code != http.StatusOK {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
}

// TestAskRoutesRefuseATaskToken: a run's token never writes the ask
// row, and an ask token never reaches a run's routes.
func TestAskRoutesRefuseATaskToken(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ method, path, observed string }{
		{http.MethodPut, pathAsk, "ask_put/refused"},
		{http.MethodGet, pathAskLatest, "ask_latest/refused"},
	} {
		f.observed = nil
		rec := f.doAsk(t, c.method, c.path, strings.NewReader(file), f.keys.Mint(task))
		f.want(t, rec, http.StatusUnauthorized, errAskAuth+"\n", c.observed)
		if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="gordon-sessions"` {
			t.Fatalf("WWW-Authenticate %q", got)
		}
	}
	f.observed = nil
	f.want(t, f.doAsk(t, http.MethodGet, pathLatest, nil, f.keys.MintAsk(task)), http.StatusUnauthorized,
		errAuth+"\n", "latest/refused")
	f.observed = nil
	f.want(t, f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), ""), http.StatusUnauthorized,
		errAskAuth+"\n", "ask_put/refused")
	if len(f.st.sessions) != 0 {
		t.Fatalf("stored %v", f.st.sessions)
	}
}

func TestAskPutRefusesAnEmptyFileAndOneOverTheCap(t *testing.T) {
	f := newFixture(t)
	ask := f.keys.MintAsk(task)
	f.want(t, f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(""), ask), http.StatusBadRequest,
		errEmpty+"\n", "ask_put/invalid")
	f.observed = nil
	f.h.maxBytes = int64(len(file)) - 1
	f.want(t, f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), ask), http.StatusRequestEntityTooLarge,
		errTooLarge+"\n", "ask_put/invalid")
	if len(f.st.sessions) != 0 {
		t.Fatalf("stored %v", f.st.sessions)
	}
}

func TestTooLargeNamesTheCap(t *testing.T) {
	if want := "session file too large: past the 64 MiB cap, start a fresh conversation"; errTooLarge != want {
		t.Fatalf("errTooLarge = %q, want %q", errTooLarge, want)
	}
}

func TestAskPutOfAnotherTasksKeyIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.st.sessions[task+1] = map[string]store.Session{task5ID: {}}
	f.want(t, f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), f.keys.MintAsk(task)),
		http.StatusNotFound, errNotRun+"\n", "ask_put/not_found")
}

func TestAskStoreFailuresAnswer500(t *testing.T) {
	for _, c := range []struct{ method, path, op string }{
		{http.MethodPut, pathAsk, OpAskPut},
		{http.MethodGet, pathAskLatest, OpAskLatest},
	} {
		f := newFixture(t)
		f.st.err = errors.New("database down")
		f.want(t, f.doAsk(t, c.method, c.path, strings.NewReader(file), f.keys.MintAsk(task)),
			http.StatusInternalServerError, errInternal+"\n", c.op+"/unavailable")
	}
}

// TestAskRequestsShareTheTasksSlot: an ask's transfer and a run's on the
// same task do not run at once.
func TestAskRequestsShareTheTasksSlot(t *testing.T) {
	f := newFixture(t)
	if !f.h.acquire(task) {
		t.Fatal("the first slot was refused")
	}
	defer f.h.release(task)
	f.want(t, f.doAsk(t, http.MethodGet, pathAskLatest, nil, f.keys.MintAsk(task)), http.StatusServiceUnavailable,
		errBusy+"\n", "ask_latest/unavailable")
}

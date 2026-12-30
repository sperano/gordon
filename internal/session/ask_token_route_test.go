package session

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// pullBody is the ask-token route's body for task's ask k1.
const pullBody = `{"task_id":5,"request_key":"k1"}`

// pull posts body to the ask-token route with token as the bearer token
// (none when empty), and origin as Origin when not empty.
func (f *fixture) pull(t *testing.T, token, body, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, pathAskToken, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

// credential is project's Session credential.
func (f *fixture) credential(t *testing.T, project string) string {
	t.Helper()
	return must(t)(f.keys.MintSession(project))
}

// TestAskTokenAnswersTheTurnsToken: the credential of the project whose
// Session the ask is delivered to gets the token the turn's message
// carries: the ask's own, naming the Session's variant (no agent for a
// variant that is no agent name), or a planning request's planning
// token; a Session shared with another project answers that project's
// asks too.
func TestAskTokenAnswersTheTurnsToken(t *testing.T) {
	f := newFixture(t)
	planning := delivered
	planning.Planning = true
	noAgent := delivered
	noAgent.Variant = "claude opus"
	shared := delivered
	shared.Session = "session-hollingsworth"
	for _, c := range []struct {
		name, project string
		d             store.AskDelivery
		want          string
	}{
		{"ask", "gordon", delivered, must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))},
		{"no agent name", "gordon", noAgent, must(t)(f.keys.MintAskFor(task, "", "k1"))},
		{"planning", "gordon", planning, must(t)(f.keys.MintPlan(task, "claude-opus", "k1"))},
		{"shared Session", "hollingsworth", shared, must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.st.asks = fakeAsks{deliveries: []store.AskDelivery{c.d}}
			rec := f.pull(t, f.credential(t, c.project), pullBody, "")
			f.want(t, rec, http.StatusOK, `{"token":"`+c.want+`"}`+"\n", "ask_token/ok")
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("headers %v, want uncached JSON", rec.Header())
			}
		})
	}
}

// TestAskTokenRefusesAnotherCredential: no token, a task, ask or
// identity token, another key's credential or a browser origin gets no
// token.
func TestAskTokenRefusesAnotherCredential(t *testing.T) {
	f := newFixture(t)
	identity := must(t)(f.keys.MintIdentity("global-chat"))
	ask := must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))
	forged := f.credential(t, "gordon")
	forged = forged[:len(forged)-1] + "A"
	for name, token := range map[string]string{"none": "", "task token": f.keys.Mint(task),
		"ask token": ask, "identity token": identity, "forged": forged} {
		f := newFixture(t)
		f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}}
		rec := f.pull(t, token, pullBody, "")
		f.want(t, rec, http.StatusUnauthorized, errSessionAuth+"\n", "ask_token/refused")
		if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="gordon-sessions"` {
			t.Errorf("%s: WWW-Authenticate %q", name, got)
		}
	}
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}}
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, "https://evil.example"), http.StatusForbidden,
		errOrigin+"\n", "ask_token/refused")
}

// TestAskTokenRefusesABadBody: a body that is not one object of the
// route's fields, with a positive task id, a command key and a Session
// name when it names one, is refused before anything is read.
func TestAskTokenRefusesABadBody(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":              `task_id=5`,
		"empty":                 ``,
		"unknown field":         `{"task_id":5,"request_key":"k1","token":"x"}`,
		"no task":               `{"request_key":"k1"}`,
		"zero task":             `{"task_id":0,"request_key":"k1"}`,
		"negative task":         `{"task_id":-5,"request_key":"k1"}`,
		"no request key":        `{"task_id":5}`,
		"bad request key":       `{"task_id":5,"request_key":"a b"}`,
		"long request key":      `{"task_id":5,"request_key":"` + strings.Repeat("k", 129) + `"}`,
		"bad session":           `{"task_id":5,"request_key":"k1","session":"Session Gordon"}`,
		"two objects":           pullBody + pullBody,
		"too large":             `{"task_id":5,"request_key":"k1","session":"` + strings.Repeat("a", maxAskTokenBody) + `"}`,
		"padded past the bound": pullBody + strings.Repeat(" ", maxAskTokenBody),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.st.asks = fakeAsks{err: errors.New("read")}
			f.want(t, f.pull(t, f.credential(t, "gordon"), body, ""), http.StatusBadRequest, errAskBody+"\n",
				"ask_token/invalid")
		})
	}
}

// TestAskTokenAnswersOnlyADeliveredUnansweredAsk: no token for an ask not
// delivered, answered (whatever the grace), delivered to another
// project's Session, or for a project with no ask Session or not
// configured, nor for a Session the body names that is not the
// project's.
func TestAskTokenAnswersOnlyADeliveredUnansweredAsk(t *testing.T) {
	other := delivered
	other.Session = "session-hollingsworth"
	for _, c := range []struct {
		name, project, body string
		asks                fakeAsks
	}{
		{"not delivered", "gordon", pullBody, fakeAsks{}},
		{"answered", "gordon", pullBody, fakeAsks{deliveries: []store.AskDelivery{delivered},
			answered: map[string]time.Duration{delivered.Key: time.Second}}},
		{"another request", "gordon", `{"task_id":5,"request_key":"k2"}`,
			fakeAsks{deliveries: []store.AskDelivery{delivered}}},
		{"another task", "gordon", `{"task_id":6,"request_key":"k1"}`,
			fakeAsks{deliveries: []store.AskDelivery{delivered}}},
		{"another project's Session", "gordon", pullBody, fakeAsks{deliveries: []store.AskDelivery{other}}},
		{"no ask Session", "no-ask-session", pullBody, fakeAsks{deliveries: []store.AskDelivery{delivered}}},
		{"unknown project", "elsewhere", pullBody, fakeAsks{deliveries: []store.AskDelivery{delivered}}},
		{"named Session not the project's", "hollingsworth",
			`{"task_id":5,"request_key":"k1","session":"session-gordon"}`,
			fakeAsks{deliveries: []store.AskDelivery{delivered}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.st.asks = c.asks
			f.want(t, f.pull(t, f.credential(t, c.project), c.body, ""), http.StatusNotFound, errNoAsk+"\n",
				"ask_token/not_found")
		})
	}
}

// TestAskTokenOfAFanOut: an ask delivered to two of the project's
// Sessions is refused until the body names the Session asking, which then
// gets its own variant's token.
func TestAskTokenOfAFanOut(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered, gptDelivery}}
	credential := f.credential(t, "gordon")
	f.want(t, f.pull(t, credential, pullBody, ""), http.StatusConflict, errSeveralAsks+"\n", "ask_token/refused")
	f.observed = nil
	want := must(t)(f.keys.MintAskFor(task, "gpt-sol", "k1"))
	f.want(t, f.pull(t, credential, `{"task_id":5,"request_key":"k1","session":"session-gordon-gpt"}`, ""),
		http.StatusOK, `{"token":"`+want+`"}`+"\n", "ask_token/ok")
}

// TestAskTokenFailures: a store that cannot be read answers 500; a turn
// whose token cannot be minted (a planning request of a variant that is
// no agent name, whose message carries none) answers 404.
func TestAskTokenFailures(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{err: errors.New("down")}
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, ""), http.StatusInternalServerError,
		errInternal+"\n", "ask_token/unavailable")
	f = newFixture(t)
	planning := delivered
	planning.Planning, planning.Variant = true, "claude opus"
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{planning}}
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, ""), http.StatusNotFound, errNoTurnToken+"\n",
		"ask_token/not_found")
}

// TestAskTokenIsPostOnly: a GET of the route's path is no pull: it is a
// run's file by UID, which refuses the Session credential as no task
// token.
func TestAskTokenIsPostOnly(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}}
	f.want(t, f.doAsk(t, http.MethodGet, pathAskToken, nil, f.credential(t, "gordon")), http.StatusUnauthorized,
		errAuth+"\n", "get/refused")
}

// TestAskTokenBusyWhenEverySlotIsTaken: with every one of the route's
// slots taken, a pull answers busy before anything is read; one answered
// frees its slot. The file transfers' slots all taken leave the route
// answering.
func TestAskTokenBusyWhenEverySlotIsTaken(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{err: errors.New("read")}
	for range maxAskTokenRequests {
		f.h.tokenSlots <- struct{}{}
	}
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, ""), http.StatusServiceUnavailable, errBusy+"\n",
		"ask_token/unavailable")
	for range maxAskTokenRequests {
		<-f.h.tokenSlots
	}
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}}
	f.observed = nil
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, ""), http.StatusOK,
		`{"token":"`+must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))+`"}`+"\n", "ask_token/ok")
	if len(f.h.tokenSlots) != 0 {
		t.Errorf("%d slots still taken, want none", len(f.h.tokenSlots))
	}
	for range maxRequests {
		f.h.slots <- struct{}{}
	}
	defer func() {
		for range maxRequests {
			<-f.h.slots
		}
	}()
	f.observed = nil
	f.want(t, f.pull(t, f.credential(t, "gordon"), pullBody, ""), http.StatusOK,
		`{"token":"`+must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))+`"}`+"\n", "ask_token/ok")
}

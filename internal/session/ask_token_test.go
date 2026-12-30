package session

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/store"
)

// projectSessions are the fixture's projects' ask Sessions: gordon's
// two (an ask session and a fan-out one), portal's the one it shares
// with hollingsworth.
var projectSessions = map[string][]string{
	"gordon":         {"session-gordon", "session-gordon-gpt"},
	"hollingsworth":  {"session-hollingsworth"},
	"portal":         {"session-hollingsworth"},
	"no-ask-session": nil,
}

// delivered is an ask on task under request key k1, delivered to
// gordon's ask Session, whose variant is claude-opus.
var delivered = store.AskDelivery{Key: "ask/session-gordon/5/k1", TaskID: task, Request: "k1",
	Session: "session-gordon", Variant: "claude-opus"}

// fakeAsks holds ask deliveries as the store does: open, or answered
// some time ago (answered, by key; the time stands still).
type fakeAsks struct {
	deliveries []store.AskDelivery
	answered   map[string]time.Duration
	err        error
	// claims and graces are what AskTokenLive was asked, in order, and
	// bounded whether each was asked within a deadline.
	claims  []store.AskTokenClaim
	graces  []time.Duration
	bounded []bool
}

// open reports whether delivery d is unanswered, or answered less than
// grace ago.
func (f *fakeAsks) open(d store.AskDelivery, grace time.Duration) bool {
	ago, answered := f.answered[d.Key]
	return !answered || ago < grace
}

func (f *fakeStore) AskTokenLive(ctx context.Context, c store.AskTokenClaim, grace time.Duration) (bool, error) {
	a := &f.asks
	_, bounded := ctx.Deadline()
	a.claims, a.graces, a.bounded = append(a.claims, c), append(a.graces, grace), append(a.bounded, bounded)
	if a.err != nil {
		return false, a.err
	}
	return slices.ContainsFunc(a.deliveries, func(d store.AskDelivery) bool {
		return d.TaskID == c.Task && d.Request == c.Request && store.AskTokenAgent(d.Variant) == c.Agent &&
			a.open(d, grace)
	}), nil
}

func (f *fakeStore) OpenAskDeliveries(_ context.Context, task int64, request string,
	sessions []string) ([]store.AskDelivery, error) {
	a := &f.asks
	if a.err != nil {
		return nil, a.err
	}
	var out []store.AskDelivery
	for _, d := range a.deliveries {
		if d.TaskID == task && d.Request == request && slices.Contains(sessions, d.Session) && a.open(d, 0) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(x, y store.AskDelivery) int { return strings.Compare(x.Session, y.Session) })
	return out, nil
}

// must returns a function that is its token, failing the test on its
// error.
func must(t *testing.T) func(token string, err error) string {
	t.Helper()
	return func(token string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
}

// TestAskRoutesTakeALiveAsksToken: an ask token tied to its ask reaches
// the ask routes while its ask is delivered and unanswered, or answered
// less than the upload grace ago (the upload comes after the turn's
// result), asked with the token's task, request and agent, within the
// state read's deadline.
func TestAskRoutesTakeALiveAsksToken(t *testing.T) {
	for name, answered := range map[string]map[string]time.Duration{
		"unanswered":            nil,
		"answered in the grace": {delivered.Key: store.AskUploadGrace - time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}, answered: answered}
			token := must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))
			rec := f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), token)
			if rec.Code != http.StatusOK {
				t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
			}
			want := []store.AskTokenClaim{{Task: task, Request: "k1", Agent: "claude-opus"}}
			if !reflect.DeepEqual(f.st.asks.claims, want) ||
				!reflect.DeepEqual(f.st.asks.graces, []time.Duration{store.AskUploadGrace}) ||
				!reflect.DeepEqual(f.st.asks.bounded, []bool{true}) {
				t.Errorf("asked %+v, graces %v, within a deadline %v; want %+v with the upload grace, "+
					"within one", f.st.asks.claims, f.st.asks.graces, f.st.asks.bounded, want)
			}
		})
	}
}

// TestAskRoutesRefuseAnAskNotUnderWay: an ask token tied to an ask not
// delivered, answered past the grace, or of another agent or request, is
// refused as no ask token; a store that cannot be read answers 503.
func TestAskRoutesRefuseAnAskNotUnderWay(t *testing.T) {
	for _, c := range []struct {
		name   string
		asks   fakeAsks
		token  func(k *mcp.Keyring) (string, error)
		status int
		body   string
		result string
	}{
		{"not delivered", fakeAsks{}, askFor("claude-opus", "k1"), http.StatusUnauthorized, errAskAuth,
			"ask_latest/refused"},
		{"answered past the grace", fakeAsks{deliveries: []store.AskDelivery{delivered},
			answered: map[string]time.Duration{delivered.Key: store.AskUploadGrace}}, askFor("claude-opus", "k1"),
			http.StatusUnauthorized, errAskAuth, "ask_latest/refused"},
		{"another agent's", fakeAsks{deliveries: []store.AskDelivery{delivered}}, askFor("codex", "k1"),
			http.StatusUnauthorized, errAskAuth, "ask_latest/refused"},
		{"another request's", fakeAsks{deliveries: []store.AskDelivery{delivered}}, askFor("claude-opus", "k2"),
			http.StatusUnauthorized, errAskAuth, "ask_latest/refused"},
		{"naming no agent, of an agent's ask", fakeAsks{deliveries: []store.AskDelivery{delivered}}, askFor("", "k1"),
			http.StatusUnauthorized, errAskAuth, "ask_latest/refused"},
		{"naming no agent, answered while a fan-out sibling is open", fakeAsks{
			deliveries: []store.AskDelivery{noAgentDelivery, gptDelivery},
			answered:   map[string]time.Duration{noAgentDelivery.Key: store.AskUploadGrace}}, askFor("", "k1"),
			http.StatusUnauthorized, errAskAuth, "ask_latest/refused"},
		{"store down", fakeAsks{err: errors.New("down")}, askFor("claude-opus", "k1"),
			http.StatusServiceUnavailable, errInternal, "ask_latest/unavailable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.st.asks = c.asks
			rec := f.doAsk(t, http.MethodGet, pathAskLatest, nil, must(t)(c.token(f.keys)))
			f.want(t, rec, c.status, c.body+"\n", c.result)
		})
	}
}

// noAgentDelivery is delivered's ask to a Session whose variant is no
// agent name, and gptDelivery the same ask to gordon's fan-out Session.
var (
	noAgentDelivery = store.AskDelivery{Key: delivered.Key, TaskID: task, Request: "k1", Session: delivered.Session,
		Variant: "claude opus"}
	gptDelivery = store.AskDelivery{Key: "ask/session-gordon-gpt/5/k1", TaskID: task, Request: "k1",
		Session: "session-gordon-gpt", Variant: "gpt-sol"}
)

// TestAskRoutesTakeANoAgentTokenOfItsAsk: a token naming no agent is
// taken for an ask to a Session whose variant is no agent name.
func TestAskRoutesTakeANoAgentTokenOfItsAsk(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{noAgentDelivery}}
	rec := f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), must(t)(f.keys.MintAskFor(task, "", "k1")))
	if rec.Code != http.StatusOK {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
}

// TestAskStateReadInTheTasksSlot: an ask token tied to its ask, on a task
// whose slot is taken, is answered busy before its ask's state is read.
func TestAskStateReadInTheTasksSlot(t *testing.T) {
	f := newFixture(t)
	f.st.asks = fakeAsks{deliveries: []store.AskDelivery{delivered}}
	if !f.h.acquire(task) {
		t.Fatal("the first slot was refused")
	}
	defer f.h.release(task)
	f.want(t, f.doAsk(t, http.MethodGet, pathAskLatest, nil, must(t)(f.keys.MintAskFor(task, "claude-opus", "k1"))),
		http.StatusServiceUnavailable, errBusy+"\n", "ask_latest/unavailable")
	if len(f.st.asks.claims) != 0 {
		t.Errorf("asked %+v, want nothing", f.st.asks.claims)
	}
}

// askFor mints the ask token of task's ask under request for agent.
func askFor(agent, request string) func(k *mcp.Keyring) (string, error) {
	return func(k *mcp.Keyring) (string, error) { return k.MintAskFor(task, agent, request) }
}

// TestAskRoutesTakeOtherAskTokensUnchecked: an ask token not tied to an
// ask and a planning token reach the ask routes without the store being
// asked.
func TestAskRoutesTakeOtherAskTokensUnchecked(t *testing.T) {
	f := newFixture(t)
	for name, token := range map[string]string{"ask": f.keys.MintAsk(task),
		"planning": must(t)(f.keys.MintPlan(task, "claude-opus", "k1"))} {
		if rec := f.doAsk(t, http.MethodPut, pathAsk, strings.NewReader(file), token); rec.Code != http.StatusOK {
			t.Errorf("%s: answer %d %q", name, rec.Code, rec.Body.String())
		}
	}
	if len(f.st.asks.claims) != 0 {
		t.Errorf("asked %+v, want nothing", f.st.asks.claims)
	}
}

// TestSessionCredentialReachesNoFileRoute: the Session credential reads
// and writes no conversation, a run's or an ask's.
func TestSessionCredentialReachesNoFileRoute(t *testing.T) {
	f := newFixture(t)
	credential := must(t)(f.keys.MintSession("gordon"))
	for _, c := range []struct{ method, path, body, observed string }{
		{http.MethodPut, pathAsk, errAskAuth, "ask_put/refused"},
		{http.MethodGet, pathAskLatest, errAskAuth, "ask_latest/refused"},
		{http.MethodGet, pathLatest, errAuth, "latest/refused"},
		{http.MethodPut, Prefix + runUID, errAuth, "put/refused"},
	} {
		f.observed = nil
		f.want(t, f.doAsk(t, c.method, c.path, strings.NewReader(file), credential), http.StatusUnauthorized,
			c.body+"\n", c.observed)
	}
}

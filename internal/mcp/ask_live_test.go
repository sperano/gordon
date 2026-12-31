package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// fakeAsks answers live (or err) for every claim and records each it is
// asked about, with its grace.
type fakeAsks struct {
	live   bool
	err    error
	claims []store.AskTokenClaim
	graces []time.Duration
}

func (f *fakeAsks) AskTokenLive(_ context.Context, c store.AskTokenClaim, grace time.Duration) (bool, error) {
	f.claims, f.graces = append(f.claims, c), append(f.graces, grace)
	return f.live, f.err
}

// listTools is a tools/list request.
const listTools = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

// TestAskTokenOfALiveAskIsServed: an ask token tied to its ask is served
// while the store reports the ask delivered and unanswered, asked with
// the token's task, request and agent and no grace; it lists the ask's
// tools.
func TestAskTokenOfALiveAskIsServed(t *testing.T) {
	f := newFixture(t)
	asks := &fakeAsks{live: true}
	f.server.reads.Asks = asks
	token, err := keyring(t).MintAskFor(ownTask, "claude-opus", "k1")
	if err != nil {
		t.Fatal(err)
	}
	code, body := f.postAs(token, strings.NewReader(listTools))
	if code != http.StatusOK || !strings.Contains(body, `"name":"`+ToolSendDo+`"`) {
		t.Fatalf("%d %s; want the ask's tools", code, body)
	}
	want := []store.AskTokenClaim{{Task: ownTask, Request: "k1", Agent: "claude-opus"}}
	if !reflect.DeepEqual(asks.claims, want) || !reflect.DeepEqual(asks.graces, []time.Duration{0}) {
		t.Errorf("asked %+v with graces %v; want %+v with no grace", asks.claims, asks.graces, want)
	}
}

// TestAskTokenRefusedOnceItsAskIsOver: an ask not under way (not
// delivered, answered or failed), or no store to tell, refuses the token
// as unauthorized; a store that cannot be read answers unavailable.
func TestAskTokenRefusedOnceItsAskIsOver(t *testing.T) {
	token, err := keyring(t).MintAskFor(ownTask, "", "k1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		asks   AskStates
		status int
		body   string
		realm  string
	}{
		{"not under way", &fakeAsks{}, http.StatusUnauthorized, errAskOver, `Bearer realm="gordon-mcp"`},
		{"no store", nil, http.StatusUnauthorized, errAskOver, `Bearer realm="gordon-mcp"`},
		{"store down", &fakeAsks{err: errors.New("down")}, http.StatusServiceUnavailable, errAskState, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.server.reads.Asks = c.asks
			req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(listTools))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			f.server.Handler().ServeHTTP(rec, req)
			if rec.Code != c.status || strings.TrimSpace(rec.Body.String()) != c.body ||
				rec.Header().Get("WWW-Authenticate") != c.realm {
				t.Errorf("%d %q %q; want %d %q %q", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body,
					c.status, c.realm, c.body)
			}
		})
	}
}

// TestOtherTokensAskNoAskState: a task token and a planning token are
// served without the store being asked.
func TestOtherTokensAskNoAskState(t *testing.T) {
	k := keyring(t)
	plan, err := k.MintPlan(ownTask, "claude-opus", "k1")
	if err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{"task": k.Mint(ownTask), "planning": plan} {
		f := newFixture(t)
		asks := &fakeAsks{}
		f.server.reads.Asks = asks
		if code, body := f.postAs(token, strings.NewReader(listTools)); code != http.StatusOK || len(asks.claims) != 0 {
			t.Errorf("%s: %d %s, asked %+v; want served, the store not asked", name, code, body, asks.claims)
		}
	}
}

// TestAskStateReadInTheSlot: with every slot taken, an ask token tied to
// its ask is answered busy before its ask's state is read; one refused as
// over frees the slot it took.
func TestAskStateReadInTheSlot(t *testing.T) {
	token, err := keyring(t).MintAskFor(ownTask, "claude-opus", "k1")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	asks := &fakeAsks{}
	f.server.reads.Asks = asks
	for range maxRequests {
		f.server.slots <- struct{}{}
	}
	code, body := f.postAs(token, strings.NewReader(listTools))
	if code != http.StatusServiceUnavailable || strings.TrimSpace(body) != errBusy || len(asks.claims) != 0 {
		t.Fatalf("%d %q, asked %+v; want busy, the store not asked", code, body, asks.claims)
	}
	for range maxRequests {
		<-f.server.slots
	}
	code, body = f.postAs(token, strings.NewReader(listTools))
	if code != http.StatusUnauthorized || strings.TrimSpace(body) != errAskOver {
		t.Fatalf("%d %q; want the ask over", code, body)
	}
	if len(f.server.slots) != 0 || len(f.server.inFlight) != 0 {
		t.Errorf("slot not freed: %d shared, %v per token", len(f.server.slots), f.server.inFlight)
	}
}

// TestDeterministicAskTokensRefused: the MCP server answers the ask
// tokens Gordon minted before they were tied to their ask, and the
// version 2 planning tokens, unauthorized, whatever the ask states say,
// without asking them.
func TestDeterministicAskTokensRefused(t *testing.T) {
	id := strconv.FormatInt(ownTask, 10)
	for name, token := range map[string]string{"ask": legacyAskOf(id), "agent-bound ask": legacyAskAsOf(id),
		"v2 planning": legacyPlanOf(id)} {
		f := newFixture(t)
		asks := liveAsks()
		f.server.reads.Asks = asks
		code, body := f.postAs(token, strings.NewReader(listTools))
		if code != http.StatusUnauthorized || strings.TrimSpace(body) != errAuth || len(asks.claims) != 0 {
			t.Errorf("%s: %d %q, asked %+v; want unauthorized, the store not asked", name, code, body, asks.claims)
		}
	}
}

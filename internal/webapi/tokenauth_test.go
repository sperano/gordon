package webapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/apitoken"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// clock is a settable time for the failure limiter.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// tokenAPI is an API with tokens on, over a store holding a live token
// of the owner (whose secret it returns) and one of mallory, logging into
// log (discarded when nil).
func tokenAPI(t *testing.T, s *graphtest.Store, log *bytes.Buffer) (*API, string, *clock) {
	t.Helper()
	secret := addToken(t, s, owner, "laptop")
	addToken(t, s, "mallory", "hers")
	l := slog.New(slog.DiscardHandler)
	if log != nil {
		l = slog.New(slog.NewTextHandler(log, nil))
	}
	c := &clock{t: stamp}
	return New(Config{Store: s, Owner: owner, Routing: testRouting(), TokensEnabled: true, Now: c.now, Log: l}), secret, c
}

// addToken stores a live token of who named name and returns its secret.
func addToken(t *testing.T, s *graphtest.Store, who, name string) string {
	t.Helper()
	tok, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MintAPIToken(t.Context(), who, name, tok.Hash, apitoken.DefaultLifetime); err != nil {
		t.Fatal(err)
	}
	return tok.Secret
}

// testClient is the client address of call's requests.
const testClient = "192.0.2.10:4000"

// call sends a request with headers hdr ("Name: value" each) to h.
func call(h http.Handler, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	return request(testClient, h, method, target, body, hdr...)
}

// callAt posts the projects query to h from client address remote.
func callAt(remote string, h http.Handler, hdr ...string) *httptest.ResponseRecorder {
	return request(remote, h, http.MethodPost, PathGraphQL, query("{ projects }"), hdr...)
}

func request(remote string, h http.Handler, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.RemoteAddr = remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, kv := range hdr {
		k, v, _ := strings.Cut(kv, ": ")
		req.Header.Add(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func bearerOf(secret string) string { return "Authorization: Bearer " + secret }

func TestTokenListenerServesTheAPIToAToken(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	a, secret, _ := tokenAPI(t, s, nil)
	rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"data":{"projects":["gordon"]}}` {
		t.Fatalf("token query = %d %q", rec.Code, rec.Body.String())
	}
	for _, scheme := range []string{"bearer", "BEARER"} {
		rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), "Authorization: "+scheme+" "+secret)
		if rec.Code != http.StatusOK {
			t.Errorf("scheme %q = %d, want 200", scheme, rec.Code)
		}
	}
	if s.Tokens[0].LastUsedAt == nil {
		t.Error("the token's last use was not recorded")
	}
}

func TestTokenRequestLogsItsTokenIDOnly(t *testing.T) {
	s := &graphtest.Store{}
	var log bytes.Buffer
	a, secret, _ := tokenAPI(t, s, &log)
	rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL+"?q="+secret, query("{ projects }"), bearerOf(secret))
	if rec.Code != http.StatusOK {
		t.Fatalf("token query = %d %q", rec.Code, rec.Body.String())
	}
	got := log.String()
	want := `level=INFO msg="API token request" token_id=1 method=POST path=` + PathGraphQL
	if strings.Count(got, "API token request") != 1 || !strings.Contains(got, want) {
		t.Fatalf("log %q, want one line %q", got, want)
	}
	for _, leak := range []string{secret, fmt.Sprintf("%x", apitoken.Hash(secret)), "Bearer"} {
		if strings.Contains(got, leak) {
			t.Fatalf("the log holds %q", leak)
		}
	}
}

func TestTokenListenerRefusesBadTokens(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	revoked := addToken(t, s, owner, "revoked")
	if _, err := s.RevokeAPIToken(t.Context(), owner, 3); err != nil {
		t.Fatal(err)
	}
	expired := addToken(t, s, owner, "expired")
	s.Tokens[3].ExpiresAt = stamp.Add(-time.Second)
	s.Now = stamp
	unknown, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	for name, hdr := range map[string][]string{
		"none":                   nil,
		"forward-auth header":    {OwnerHeader + ": " + owner},
		"empty bearer":           {"Authorization: Bearer "},
		"basic":                  {"Authorization: Basic " + secret},
		"token alone":            {"Authorization: " + secret},
		"two headers":            {bearerOf(secret), bearerOf(secret)},
		"malformed":              {bearerOf(secret[:len(secret)-1])},
		"unknown":                {bearerOf(unknown.Secret)},
		"revoked":                {bearerOf(revoked)},
		"expired":                {bearerOf(expired)},
		"another owner's":        {bearerOf(addToken(t, s, "mallory", "second"))},
		"header and a bad token": {OwnerHeader + ": " + owner, bearerOf(unknown.Secret)},
	} {
		a.failures = newFailureLimiter(func() time.Time { return stamp })
		rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), hdr...)
		if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != `{"error":"`+ErrBadToken+`"}` {
			t.Errorf("%s: answer %d %q, want 401", name, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="gordon"` {
			t.Errorf("%s: WWW-Authenticate %q", name, got)
		}
	}
	rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL+"?access_token="+secret, query("{ projects }"))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("token in the query string = %d, want 401: a token is read from Authorization only", rec.Code)
	}
}

func TestMalformedTokensAreRefusedWithoutALookup(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf("ghp_"+secret))
	call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"))
	if n := s.Reads["AuthenticateAPIToken"]; n != 0 {
		t.Fatalf("%d lookups for malformed or missing tokens, want 0", n)
	}
}

// TestForwardAuthListenerNeverTakesAToken: Handler reads no
// Authorization header, so a valid token alone is unauthenticated there.
func TestForwardAuthListenerNeverTakesAToken(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	rec := call(a.Handler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret))
	wantRefusal(t, rec, http.StatusUnauthorized, ErrUnauthenticated)
	if s.Reads["AuthenticateAPIToken"] != 0 {
		t.Fatal("the forward-auth listener looked a token up")
	}
	rec = call(a.Handler(), http.MethodPost, PathGraphQL, query("{ apiTokens { tokens { name } } }"),
		OwnerHeader+": "+owner, bearerOf(secret))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"laptop"`) {
		t.Fatalf("owner's token list = %d %q", rec.Code, rec.Body.String())
	}
}

// TestTokenListenerIgnoresTheForwardAuthHeaders: the forward auth's
// headers are deleted before anything reads them, whatever their case.
func TestTokenListenerIgnoresTheForwardAuthHeaders(t *testing.T) {
	h := http.Header{}
	for _, k := range []string{OwnerHeader, "x-authentik-groups", "X-AUTHENTIK-EMAIL", "X-Authentik-Jwt"} {
		h[k] = []string{"forged"}
	}
	h.Set("Authorization", "Bearer x")
	dropAuthentik(h)
	if len(h) != 1 || h.Get("Authorization") == "" {
		t.Fatalf("headers left %v, want only Authorization", h)
	}
}

// TestTokenCannotMintItsSuccessor: through the token listener, every
// token field is refused and nothing is stored or revoked, even with a
// forged forward-auth header beside the token.
func TestTokenCannotMintItsSuccessor(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	for _, q := range []string{`mutation { mintApiToken(name: "successor") { secret } }`,
		`mutation { revokeApiToken(id: 2) { id } }`, `{ apiTokens { tokens { id } } }`} {
		rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL, query(q), bearerOf(secret), OwnerHeader+": "+owner)
		var got struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Errors) != 1 || got.Errors[0].Message != graph.ErrForwardAuthOnly.Error() || string(got.Data) != "null" {
			t.Errorf("%s = %d %s, want the refusal and no data", q, rec.Code, rec.Body.String())
		}
	}
	if len(s.Tokens) != 2 || s.Tokens[1].RevokedAt != nil {
		t.Fatalf("tokens %+v, want the two first, none revoked", s.Tokens)
	}
}

func TestTokenListenerRefusesBrowsers(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	for _, hdr := range []string{"Origin: https://gordon.spe.quebec", "Origin: null", "Sec-Fetch-Site: cross-site",
		"Sec-Fetch-Mode: cors", "Sec-Fetch-Dest: empty"} {
		rec := call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret), hdr)
		wantRefusal(t, rec, http.StatusForbidden, ErrBrowser)
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: a CORS header was sent", hdr)
		}
	}
	rec := call(a.TokenHandler(), http.MethodOptions, PathGraphQL, "", "Origin: https://evil.example",
		"Access-Control-Request-Method: POST")
	wantRefusal(t, rec, http.StatusForbidden, ErrBrowser)
	if s.Reads["AuthenticateAPIToken"] != 0 {
		t.Fatal("a browser request was authenticated")
	}
}

func TestTokenListenerServesNoOwnerWhileUnconfigured(t *testing.T) {
	s := &graphtest.Store{}
	_, secret, _ := tokenAPI(t, s, nil)
	a := New(Config{Store: s, TokensEnabled: true})
	wantRefusal(t, call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret)),
		http.StatusServiceUnavailable, ErrNotConfigured)
}

func TestTokenLookupFailureIsUnavailable(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	s.Fail = map[string]error{"AuthenticateAPIToken": errSQL}
	wantRefusal(t, call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret)),
		http.StatusServiceUnavailable, ErrUnavailable)
}

// TestTokenStreamEndsOnRevocation: a stream a token opened checks the
// token every tokenTicks polls and ends at the first check after it is
// revoked.
func TestTokenStreamEndsOnRevocation(t *testing.T) {
	s := streamStore(3)
	var log bytes.Buffer
	a, secret, _ := tokenAPI(t, s, &log)
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+secret)
	d := openOn(t, a, a.TokenHandler(), "/api/tasks/1/events", hdr)
	if !d.idle() || d.rec.Code != http.StatusOK {
		t.Fatalf("stream ended before its first tick: %d %q", d.rec.Code, d.rec.Body.String())
	}
	for range tokenTicks {
		if !d.tick() {
			t.Fatal("stream ended while its token holds")
		}
	}
	s.Lock()
	got := s.Reads["AuthenticateAPIToken"]
	s.Unlock()
	if got != 2 {
		t.Fatalf("%d token reads after the opening and one check, want 2", got)
	}
	if _, err := s.RevokeAPIToken(t.Context(), owner, 1); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < tokenTicks; i++ {
		if !d.tick() {
			t.Fatalf("stream ended %d polls after the revocation, before its next check", i)
		}
	}
	if d.tick() {
		t.Fatal("stream went on after its token check found it revoked")
	}
	// The idle polls before the end each kept the stream alive.
	keepalives := strings.Repeat(": keepalive\n\n", (2*tokenTicks-1)/keepaliveTicks)
	if got, want := d.ended(), retry+taskEvent("RUNNING")+entryEvent(3)+keepalives; got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if !strings.Contains(log.String(), "its API token no longer holds") || strings.Contains(log.String(), secret) {
		t.Fatalf("log %q", log.String())
	}
	rec := call(a.TokenHandler(), http.MethodGet, "/api/tasks/1/events", "", bearerOf(secret))
	wantRefusal(t, rec, http.StatusUnauthorized, ErrBadToken)
}

func TestForwardAuthStreamIsNotChecked(t *testing.T) {
	s := streamStore(3)
	a, _, _ := tokenAPI(t, s, nil)
	d := open(t, a, "/api/tasks/1/events", "")
	d.idle()
	d.tick()
	d.close()
	if s.Reads["AuthenticateAPIToken"] != 0 {
		t.Fatal("a forward-auth stream looked a token up")
	}
}

// TestTokenLookupsAreBoundedInFlight: with every authentication slot
// held, a request is refused busy before its token is looked up, so a
// burst of bad tokens cannot all pass the failure budget at once.
func TestTokenLookupsAreBoundedInFlight(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	for range maxAuthentications {
		a.authSlots <- struct{}{}
	}
	wantRefusal(t, call(a.TokenHandler(), http.MethodPost, PathGraphQL, query("{ projects }"), bearerOf(secret)),
		http.StatusServiceUnavailable, ErrBusy)
	if n := s.Reads["AuthenticateAPIToken"]; n != 0 {
		t.Fatalf("lookups while busy = %d, want 0", n)
	}
}

// TestTokenRequestsReleaseTheirSlot: a failed, a blocked and an accepted
// authentication each give their slot back.
func TestTokenRequestsReleaseTheirSlot(t *testing.T) {
	s := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, s, nil)
	h := a.TokenHandler()
	for range MaxAuthFailures + maxAuthentications {
		call(h, http.MethodPost, PathGraphQL, query("{ projects }"))
	}
	wantRefusal(t, call(h, http.MethodPost, PathGraphQL, query("{ projects }")),
		http.StatusTooManyRequests, ErrTooMany)
	for range maxAuthentications {
		if rec := callAt("192.0.2.20:4000", h, bearerOf(secret)); rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
		}
	}
	if n := len(a.authSlots); n != 0 {
		t.Fatalf("slots held after the requests = %d, want 0", n)
	}
}

// deadlineStore records the deadline of each token lookup's context.
type deadlineStore struct {
	*graphtest.Store
	deadlines []time.Time
}

func (s *deadlineStore) AuthenticateAPIToken(ctx context.Context, hash []byte, touchEvery time.Duration) (store.APITokenAuth, error) {
	dl, _ := ctx.Deadline() // zero without one
	s.deadlines = append(s.deadlines, dl)
	return s.Store.AuthenticateAPIToken(ctx, hash, touchEvery)
}

// wantAuthTimeout is the bound a token lookup must have, written out
// here so a changed authTimeout fails the test instead of moving it.
const wantAuthTimeout = 5 * time.Second

// TestTokenLookupIsBounded: the lookup holding a slot runs under
// authTimeout, not the request's own (here an hour later) deadline, so a
// stalled database gives the slot back.
func TestTokenLookupIsBounded(t *testing.T) {
	inner := &graphtest.Store{}
	a, secret, _ := tokenAPI(t, inner, nil)
	s := &deadlineStore{Store: inner}
	a.cfg.Store = s
	parent := time.Now().Add(authTimeout + time.Hour)
	ctx, cancel := context.WithDeadline(t.Context(), parent)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, PathGraphQL, strings.NewReader(query("{ projects }")))
	req.RemoteAddr = testClient
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	before := time.Now()
	a.TokenHandler().ServeHTTP(rec, req)
	after := time.Now()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	if len(s.deadlines) == 0 {
		t.Fatal("no token lookup")
	}
	// The deadline is the lookup's own start plus authTimeout: between
	// the bounds the request's start and end give.
	dl := s.deadlines[0]
	if dl.IsZero() {
		t.Fatal("lookup has no deadline")
	}
	if dl.Before(before.Add(wantAuthTimeout)) || dl.After(after.Add(wantAuthTimeout)) {
		t.Fatalf("lookup deadline = %v, want within [%v, %v] (wantAuthTimeout after the lookup started)",
			dl, before.Add(wantAuthTimeout), after.Add(wantAuthTimeout))
	}
}

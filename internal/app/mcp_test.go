package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/inject"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/session"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

var mcpKey = []byte(strings.Repeat("m", mcp.MinKeyBytes))

func TestMCPKeyringOnlyWithAKey(t *testing.T) {
	if k, err := mcpKeyring(config.Worker{}); k != nil || err != nil {
		t.Fatalf("no key: %v, %v", k, err)
	}
	k, err := mcpKeyring(config.Worker{MCP: config.MCP{Key: mcpKey}})
	if err != nil || k == nil {
		t.Fatalf("key: %v, %v", k, err)
	}
	if task, err := k.Verify(k.Mint(5)); err != nil || task != 5 {
		t.Fatalf("Verify = %d, %v", task, err)
	}
}

// preparer is the processor's Task preparer.
func preparer(t *testing.T, keys *mcp.Keyring) dispatch.Preparer {
	t.Helper()
	cfg := config.Worker{Kelos: &config.Kelos{}}
	p := processor(cfg, nil, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, keys)
	prep, ok := p.Tasks.(dispatch.Preparer)
	if !ok {
		t.Fatalf("Tasks %T", p.Tasks)
	}
	return prep
}

func TestProcessorMintsTokensWithAKeyring(t *testing.T) {
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := preparer(t, k).Builder.MCPTokens; got != k {
		t.Fatalf("MCPTokens %v, want the keyring", got)
	}
	if got := preparer(t, nil).Builder.MCPTokens; got != nil {
		t.Fatalf("MCPTokens %#v without a keyring, want nil", got)
	}
}

func TestStartMCPServesAndCountsCalls(t *testing.T) {
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	m := metrics.New()
	g := newGroup(context.Background())
	var addr net.Addr
	cfg := config.Worker{MCP: config.MCP{ListenAddr: "127.0.0.1:0", Key: mcpKey}, ShutdownGrace: testGrace}
	err = startMCP(g, slog.New(slog.DiscardHandler), cfg, mcp.Reads{}, sessionStub{}, nil, k, m, func(name string, a net.Addr) {
		if name == ServerMCP {
			addr = a
		}
	})
	if err != nil || addr == nil {
		t.Fatalf("startMCP: %v, addr %v", err, addr)
	}
	defer func() {
		g.cancel()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	}()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr.String()+mcp.Path,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nope"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+k.Mint(5))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"message":"unknown tool: nope"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if got := testutil.ToFloat64(m.MCPCalls.WithLabelValues(metrics.Other, mcp.ResultInvalid)); got != 1 {
		t.Fatalf("mcp_tool_calls_total{other,invalid} = %v", got)
	}
	latestSessionServed(t, addr, k, m)
}

// sessionStub holds one session of task 5.
type sessionStub struct{}

func (sessionStub) PutSession(context.Context, store.SessionPut) (store.Session, error) {
	return store.Session{}, store.ErrNotTaskRun
}

func (sessionStub) PutAskSession(context.Context, int64, string, []byte) (store.Session, error) {
	return store.Session{}, store.ErrNotTaskRun
}

func (sessionStub) SessionOf(context.Context, int64, string) (store.Session, error) {
	return store.Session{}, store.ErrNoSession
}

// AskTokenLive reports no ask under way.
func (sessionStub) AskTokenLive(context.Context, store.AskTokenClaim, time.Duration) (bool, error) {
	return false, nil
}

// OpenAskDeliveries holds task 5's ask k1, delivered to Session
// ask-gordon.
func (sessionStub) OpenAskDeliveries(_ context.Context, task int64, request string,
	sessions []string) ([]store.AskDelivery, error) {
	if task != 5 || request != "k1" || !slices.Contains(sessions, "ask-gordon") {
		return nil, nil
	}
	return []store.AskDelivery{{Key: "ask/ask-gordon/5/k1", TaskID: 5, Request: "k1", Session: "ask-gordon",
		Variant: "claude-opus"}}, nil
}

func (sessionStub) LatestSession(_ context.Context, task int64) (store.Session, error) {
	if task != 5 {
		return store.Session{}, store.ErrNoSession
	}
	return store.Session{TaskUID: "ab-1", SessionID: session.ID(5), Body: []byte("{}\n")}, nil
}

// latestSessionServed checks the agent listener serves the session store
// beside the MCP endpoint and counts its requests.
func latestSessionServed(t *testing.T, addr net.Addr, k *mcp.Keyring, m *metrics.Metrics) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+addr.String()+session.Prefix+"latest", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+k.Mint(5))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "{}\n" || resp.Header.Get(session.HeaderSessionID) != session.ID(5) {
		t.Fatalf("latest session: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if got := testutil.ToFloat64(m.SessionRequests.WithLabelValues(session.OpLatest, session.ResultOK)); got != 1 {
		t.Fatalf("agent_session_requests_total{latest,ok} = %v", got)
	}
}

func TestStartMCPWithoutListenerServesNothing(t *testing.T) {
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	g := newGroup(context.Background())
	listened := false
	err = startMCP(g, slog.New(slog.DiscardHandler), config.Worker{MCP: config.MCP{Key: mcpKey}}, mcp.Reads{}, sessionStub{}, nil, k,
		metrics.New(), func(string, net.Addr) { listened = true })
	g.cancel()
	if err != nil || listened || g.Wait() != nil {
		t.Fatalf("err %v, listened %v", err, listened)
	}
}

func TestStartMCPReportsABusyAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	g := newGroup(context.Background())
	defer g.cancel()
	cfg := config.Worker{MCP: config.MCP{ListenAddr: ln.Addr().String(), Key: mcpKey}}
	err = startMCP(g, slog.New(slog.DiscardHandler), cfg, mcp.Reads{}, sessionStub{}, nil, k, metrics.New(), nil)
	if err == nil || !strings.HasPrefix(err.Error(), "mcp listener: ") {
		t.Fatalf("err %v", err)
	}
}

// messagesStub answers one delivery to every live run.
type messagesStub struct{}

func (messagesStub) Messages(context.Context, int64, string, int64, int64) ([]store.InjectedMessage, error) {
	return []store.InjectedMessage{{ID: 1, QueuedRun: "fu", Source: store.SourceGordon, Body: "hi"}}, nil
}

// postMessages asks h for run vik-5's messages with task 5's token.
func postMessages(t *testing.T, h http.Handler, k *mcp.Keyring) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v2/runs/vik-5/42/messages", nil)
	req.Header.Set("Authorization", "Bearer "+k.Mint(5))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAgentHandlerServesMessagesWithASource(t *testing.T) {
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	m := metrics.New()
	w := postMessages(t, agentHandler(slog.New(slog.DiscardHandler), mcp.Reads{}, sessionStub{}, nil, messagesStub{}, k, m), k)
	want := `{"messages":[{"id":1,"run":"fu","source":"gordon","ref":"","body":"hi","delivered_at":"0001-01-01T00:00:00Z"}]}` + "\n"
	if w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	if got := testutil.ToFloat64(m.MessageRequests.WithLabelValues(inject.ResultOK)); got != 1 {
		t.Fatalf("agent_message_requests_total{ok} = %v", got)
	}
	w = postMessages(t, agentHandler(slog.New(slog.DiscardHandler), mcp.Reads{}, sessionStub{}, nil, nil, k, m), k)
	if w.Code != http.StatusNotFound {
		t.Fatalf("without a source: %d, want 404", w.Code)
	}
}

func TestMessageSourceNeedsKelos(t *testing.T) {
	if got := messageSource(nil, nil); got != nil {
		t.Fatalf("messageSource without Kelos = %#v, want nil", got)
	}
	s, k := &store.Store{}, &kelos.Client{}
	d, ok := messageSource(s, k).(*inject.Deliverer)
	if !ok || d.Store != s || d.Kelos != k {
		t.Fatalf("messageSource = %#v, want a Deliverer over the store and Kelos", d)
	}
}

// askRouting is a routing file whose gordon project has an ask session
// and a fan-out one, and whose docs project has none.
var askRouting = profile.Config{Projects: []profile.Project{
	{Name: "gordon", AskSession: &profile.AskSession{Name: "ask-gordon", Variant: "claude-opus"},
		FanOutSessions: []profile.AskSession{{Name: "ask-gordon-gpt", Variant: "gpt-sol"}}},
	{Name: "docs"},
}}

// TestAskSessionsAreEachProjectsFanOut: a project's ask Sessions are its
// ask session then its fan-out ones; a project without one, or not
// configured, has none.
func TestAskSessionsAreEachProjectsFanOut(t *testing.T) {
	sessions := askSessions(config.Worker{Routing: askRouting})
	for project, want := range map[string][]string{"gordon": {"ask-gordon", "ask-gordon-gpt"}, "docs": nil,
		"elsewhere": nil} {
		if got := sessions(project); !reflect.DeepEqual(got, want) {
			t.Errorf("askSessions(%q) = %v, want %v", project, got, want)
		}
	}
}

// TestAgentListenerAnswersAProjectSessionsAskToken: the agent listener's
// ask-token route reads the project's Sessions from the routing file:
// gordon's credential gets the token of the ask delivered to ask-gordon,
// the docs project's none.
func TestAgentListenerAnswersAProjectSessionsAskToken(t *testing.T) {
	k, err := mcp.NewKeyring(mcpKey)
	if err != nil {
		t.Fatal(err)
	}
	h := agentHandler(slog.New(slog.DiscardHandler), mcp.Reads{}, sessionStub{},
		askSessions(config.Worker{Routing: askRouting}), nil, k, metrics.New())
	pull := func(project string) *httptest.ResponseRecorder {
		credential, err := k.MintSession(project)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, session.Prefix+"ask-token",
			strings.NewReader(`{"task_id":5,"request_key":"k1"}`))
		req.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	token, err := k.MintAskFor(5, "claude-opus", "k1")
	if err != nil {
		t.Fatal(err)
	}
	if w := pull("gordon"); w.Code != http.StatusOK || w.Body.String() != `{"token":"`+token+`"}`+"\n" {
		t.Errorf("gordon: %d %q", w.Code, w.Body.String())
	}
	if w := pull("docs"); w.Code != http.StatusNotFound {
		t.Errorf("docs: %d %q, want 404", w.Code, w.Body.String())
	}
}

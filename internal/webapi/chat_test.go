package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

type fakeWebChat struct {
	entries []store.GlobalChatEntry
	command event.Command
	dup     bool
}

func (f *fakeWebChat) GlobalChatEntries(context.Context, int64, int) ([]store.GlobalChatEntry, error) {
	return f.entries, nil
}

func (f *fakeWebChat) AcceptWebCommand(_ context.Context, c event.Command, _ int64) (string, bool, error) {
	f.command = c
	return c.DeliveryKey(), f.dup, nil
}

func TestWebChatReadsAndSends(t *testing.T) {
	f := &fakeWebChat{entries: []store.GlobalChatEntry{{ID: 4, Role: store.GlobalChatAssistant,
		Author: "claude-opus", Body: "answer"}}}
	a := webChatAPI(f)
	rec := serve(a.Handler(), http.MethodGet, PathChat, owner, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"body":"answer"`) {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body.String())
	}
	reqBody := `{"text":"question"}`
	req := serveChat(a.Handler(), reqBody)
	if req.Code != http.StatusAccepted || f.command.Key != "web-chat-1" || f.command.Name != event.CommandChat ||
		f.command.Text != "question" {
		t.Fatalf("POST = %d %s, command %+v", req.Code, req.Body.String(), f.command)
	}
}

func webChatAPI(f *fakeWebChat) *API {
	routing := testRouting()
	routing.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	return New(Config{Store: &graphtest.Store{}, Chat: f, Owner: owner, Routing: routing})
}

func TestWebChatRefusesPostsWhenGlobalSessionIsOff(t *testing.T) {
	f := &fakeWebChat{}
	a := New(Config{Store: &graphtest.Store{}, Chat: f, Owner: owner, Routing: testRouting()})
	rec := serveChat(a.Handler(), `{"text":"question"}`)
	wantRefusal(t, rec, http.StatusServiceUnavailable, ErrNotConfigured)
	if f.command.Name != "" {
		t.Fatalf("command %+v, want none", f.command)
	}
}

func TestWebChatDuplicateIsReported(t *testing.T) {
	f := &fakeWebChat{dup: true}
	rec := serveChat(webChatAPI(f).Handler(), `{"text":"question"}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Fatalf("POST = %d %s, want duplicate", rec.Code, rec.Body.String())
	}
}

func serveChat(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, PathChat, strings.NewReader(body))
	req.Header.Set(OwnerHeader, owner)
	req.Header.Set("Idempotency-Key", "chat-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

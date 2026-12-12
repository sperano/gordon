package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

type fakeWebChat struct {
	entries []store.GlobalChatEntry
	command event.Command
}

func (f *fakeWebChat) GlobalChatEntries(context.Context, int64, int) ([]store.GlobalChatEntry, error) {
	return f.entries, nil
}

func (f *fakeWebChat) AcceptWebCommand(_ context.Context, c event.Command, _ int64) (string, bool, error) {
	f.command = c
	return c.DeliveryKey(), false, nil
}

func TestWebChatReadsAndSends(t *testing.T) {
	f := &fakeWebChat{entries: []store.GlobalChatEntry{{ID: 4, Role: store.GlobalChatAssistant,
		Author: "claude-opus", Body: "answer"}}}
	a := New(Config{Store: &graphtest.Store{}, Chat: f, Owner: owner, Routing: testRouting()})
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

func serveChat(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, PathChat, strings.NewReader(body))
	req.Header.Set(OwnerHeader, owner)
	req.Header.Set("Idempotency-Key", "chat-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

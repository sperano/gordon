package apiv2

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

type fakeChat struct {
	entries []store.GlobalChatEntry
	d       store.Delivery
	dup     bool
}

func (f *fakeChat) GlobalChatEntries(_ context.Context, after int64, limit int) ([]store.GlobalChatEntry, error) {
	if after == -1 && limit == 200 {
		return f.entries, nil
	}
	return nil, nil
}

func (f *fakeChat) Accept(_ context.Context, d store.Delivery) (int64, bool, error) {
	f.d = d
	return 1, f.dup, nil
}

func chatAPI(f *fakeChat) http.Handler {
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithChat(ChatConfig{Store: f, Enabled: true}).Handler()
}

func TestChatReadsLatestSnapshot(t *testing.T) {
	f := &fakeChat{entries: []store.GlobalChatEntry{{ID: 7, Role: store.GlobalChatOwner, Body: "hi"}}}
	req := httptest.NewRequest(http.MethodGet, PathChat, nil)
	req.Header.Set(HeaderUsername, testOwner)
	rec := httptest.NewRecorder()
	chatAPI(f).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":7`) ||
		!strings.Contains(rec.Body.String(), `"body":"hi"`) {
		t.Fatalf("answer %d %s, want latest chat", rec.Code, rec.Body.String())
	}
}

func TestChatStoresGlobalCommand(t *testing.T) {
	f := &fakeChat{}
	req := httptest.NewRequest(http.MethodPost, PathChat, strings.NewReader(`{"text":"what changed?"}`))
	req.Header.Set(HeaderUsername, testOwner)
	req.Header.Set(IdempotencyKeyHeader, "chat-1")
	rec := httptest.NewRecorder()
	chatAPI(f).ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || f.d.Kind != "command/global" || f.d.DeliveryKey != "command/global/chat-1" {
		t.Fatalf("answer %d %s, delivery %+v", rec.Code, rec.Body.String(), f.d)
	}
	var body map[string]any
	if err := json.Unmarshal(f.d.Body, &body); err != nil || body["command"] != "chat" || body["text"] != "what changed?" {
		t.Fatalf("body %s, %v", f.d.Body, err)
	}
}

func TestChatRefusesPostsWhenGlobalSessionIsOff(t *testing.T) {
	f := &fakeChat{}
	h := New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithChat(ChatConfig{Store: f}).Handler()
	req := httptest.NewRequest(http.MethodPost, PathChat, strings.NewReader(`{"text":"what changed?"}`))
	req.Header.Set(HeaderUsername, testOwner)
	req.Header.Set(IdempotencyKeyHeader, "chat-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "global chat is not configured") || f.d.DeliveryKey != "" {
		t.Fatalf("answer %d %s, delivery %+v", rec.Code, rec.Body.String(), f.d)
	}
}

func TestChatDuplicateReturnsNoCommand(t *testing.T) {
	f := &fakeChat{dup: true}
	req := httptest.NewRequest(http.MethodPost, PathChat, strings.NewReader(`{"text":"what changed?"}`))
	req.Header.Set(HeaderUsername, testOwner)
	req.Header.Set(IdempotencyKeyHeader, "chat-1")
	rec := httptest.NewRecorder()
	chatAPI(f).ServeHTTP(rec, req)
	want := `{"delivery_key":"command/global/chat-1","duplicate":true}`
	if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("answer %d %s, want 202 %s", rec.Code, rec.Body.String(), want)
	}
}

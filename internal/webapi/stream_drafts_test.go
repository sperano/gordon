package webapi

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// streamKey is the Gordon id of streamStore's task.
const streamKey = 2001

func askDraft(key, body string) store.AskDraft {
	return store.AskDraft{TaskID: streamKey, Key: key, Author: "claude-opus", Body: body, At: stamp}
}

func draftEvent(key, body string) string {
	return "event: draft\ndata: {\"key\":\"" + key + "\",\"author\":\"claude-opus\",\"body\":\"" + body +
		"\",\"at\":\"2026-12-06T12:00:00Z\"}\n\n"
}

// TestStreamSendsAskDrafts: the stream sends each draft of its task
// after the entries, again whenever its body changes, nothing for an
// unchanged one, and a draft written again after it went.
func TestStreamSendsAskDrafts(t *testing.T) {
	s := streamStore(3)
	s.Drafts = map[int64][]store.AskDraft{streamKey: {askDraft("ask/a/1", "Fir"), askDraft("ask/b/1", "Oth")},
		streamKey + 1: {askDraft("ask/a/9", "not this task")}}
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	d.tick() // unchanged: nothing sent
	s.Lock()
	s.Drafts[streamKey] = []store.AskDraft{askDraft("ask/a/1", "First"), askDraft("ask/b/1", "Oth")}
	s.Unlock()
	d.tick()
	s.Lock()
	s.Drafts[streamKey] = nil
	s.Unlock()
	d.tick()
	s.Lock()
	s.Drafts[streamKey] = []store.AskDraft{askDraft("ask/a/1", "First")}
	s.Unlock()
	d.tick()
	want := retry + taskEvent("RUNNING") + entryEvent(3) + draftEvent("ask/a/1", "Fir") + draftEvent("ask/b/1", "Oth") +
		draftEvent("ask/a/1", "First") + draftEvent("ask/a/1", "First")
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

// TestStreamClosesOnAFailedDraftRead: a failed draft read ends the
// stream, logged, as any read does.
func TestStreamClosesOnAFailedDraftRead(t *testing.T) {
	var logs bytes.Buffer
	s := streamStore()
	d := open(t, newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))),
		"/api/tasks/1/events", "")
	d.idle()
	s.Lock()
	s.Fail = map[string]error{"AskDrafts": errors.New("connection reset")}
	s.Unlock()
	if d.tick() {
		t.Fatal("stream still open after a failed draft read")
	}
	if got, want := d.ended(), retry+taskEvent("RUNNING"); got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if want := "level=WARN msg=\"event stream read failed\" error=\"connection reset\"\n"; logs.String() != want {
		t.Fatalf("log %q, want %q", logs.String(), want)
	}
}

// TestStreamClosesOnAFailedFirstDraftRead: a draft read failing on the
// stream's first read ends it after the task, logged.
func TestStreamClosesOnAFailedFirstDraftRead(t *testing.T) {
	var logs bytes.Buffer
	s := streamStore()
	s.Fail = map[string]error{"AskDrafts": errors.New("connection reset")}
	d := open(t, newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))),
		"/api/tasks/1/events", "")
	if got, want := d.ended(), retry+taskEvent("RUNNING"); got != want {
		t.Fatalf("stream %q, want %q", got, want)
	}
	if want := "level=WARN msg=\"event stream read failed\" error=\"connection reset\"\n"; logs.String() != want {
		t.Fatalf("log %q, want %q", logs.String(), want)
	}
}

package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

const (
	changesBefore = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	changesAfter  = "4f2a9c1e0b7d3a5c8e6f1a2b3c4d5e6f7a8b9c0d"
	// leakedToken is a credential logging.Scrub masks.
	leakedToken = "Bearer abcdefghij123"
)

// changesEvent is a push to sperano/app's main from changesBefore.
func changesEvent(t *testing.T) event.Event {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"ref": "refs/heads/main", "before": changesBefore, "after": changesAfter,
		"repository": map[string]any{"full_name": "sperano/app"}})
	ev, err := event.Parse(event.Delivery{Source: event.SourceGitHub,
		Headers: map[string]string{event.GitHubEventHeader: "push", event.GitHubDeliveryHeader: "p1"}, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// changesReader reads for a router whose one image, of sperano/app's
// main, has file patterns.
func changesReader(t *testing.T, changes PushChangeReader, log *bytes.Buffer) StateReader {
	t.Helper()
	cat, err := buildcatalog.Load([]byte(`{"app": {"repository": "sperano/app", "environment": "prod",
		"branches": ["main"], "platforms": ["linux/amd64"],
		"onPush": {"branches": ["main"], "filePatterns": {"include": ["web/**"]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return StateReader{Config: profiletest.Defaults(), Builds: cat, Changes: changes,
		Log: slog.New(slog.NewTextHandler(log, nil))}
}

func TestReadPushChanges(t *testing.T) {
	var log bytes.Buffer
	changes := &fakeChanges{changes: &route.PushChanges{Files: []string{"web/a.html"}}}
	st, err := changesReader(t, changes, &log).Read(context.Background(), changesEvent(t), replay.Ledger{})
	if err != nil || st.PushChanges == nil || !slices.Equal(st.PushChanges.Files, []string{"web/a.html"}) {
		t.Fatalf("state %+v, %v", st.PushChanges, err)
	}
	if want := []string{"sperano/app:" + changesBefore + "..." + changesAfter}; !slices.Equal(changes.reads, want) {
		t.Fatalf("reads %v, want %v", changes.reads, want)
	}
	if log.Len() != 0 {
		t.Fatalf("log = %q", log.String())
	}
}

// TestReadPushChangesFailureIsUnknown: a failed read is no read error
// (the push is decided, not retried): the change is unknown, with why.
func TestReadPushChangesFailureIsUnknown(t *testing.T) {
	cases := map[string]struct {
		changes PushChangeReader
		want    string
	}{
		"read failed": {&fakeChanges{changes: &route.PushChanges{Unknown: "the comparison lists GitHub's maximum"}},
			"the comparison lists GitHub's maximum"},
		"no reader": {nil, errNoChanges.Error()},
		"credential in the error": {&fakeChanges{changes: &route.PushChanges{Unknown: "compare: " + leakedToken + " refused"}},
			"compare: " + logging.Redacted + " refused"},
	}
	for name, tc := range cases {
		var log bytes.Buffer
		st, err := changesReader(t, tc.changes, &log).Read(context.Background(), changesEvent(t), replay.Ledger{})
		if err != nil || st.PushChanges == nil || st.PushChanges.Unknown != tc.want || st.PushChanges.Files != nil {
			t.Errorf("%s: state %+v, %v; want unknown %q", name, st.PushChanges, err, tc.want)
		}
		if !strings.Contains(log.String(), `msg="the push's changed files are unknown: every image of its branch is queued"`) ||
			!strings.Contains(log.String(), "repository=sperano/app") || strings.Contains(log.String(), leakedToken) ||
			!strings.Contains(log.String(), strconv.Quote(tc.want)) {
			t.Errorf("%s: log = %q", name, log.String())
		}
	}
}

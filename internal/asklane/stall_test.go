package asklane

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// fakeStallStore serves stalled asks and ages, and records entries.
type fakeStallStore struct {
	asks      []store.StalledAsk
	ages      map[string]time.Duration
	asksErr   error
	agesErr   error
	recordErr error
	// read is StalledAsks' arguments.
	olderThan, lookback time.Duration
	limit               int
	entries             []store.TranscriptEntry
}

func (f *fakeStallStore) StalledAsks(_ context.Context, olderThan, lookback time.Duration, limit int) (
	[]store.StalledAsk, error) {
	f.olderThan, f.lookback, f.limit = olderThan, lookback, limit
	return f.asks, f.asksErr
}

func (f *fakeStallStore) OldestOpenAsks(context.Context) (map[string]time.Duration, error) {
	return f.ages, f.agesErr
}

// AddKeyedEntry adds e unless an entry of its key is recorded, as the
// store does.
func (f *fakeStallStore) AddKeyedEntry(_ context.Context, e store.TranscriptEntry) (bool, error) {
	if f.recordErr != nil {
		return false, f.recordErr
	}
	if slices.ContainsFunc(f.entries, func(r store.TranscriptEntry) bool { return r.Key == e.Key }) {
		return false, nil
	}
	f.entries = append(f.entries, e)
	return true, nil
}

var sentAt = time.Date(2026, 12, 12, 5, 34, 36, 0, time.UTC)

func newStallWatch(s *fakeStallStore) *StallWatch {
	return &StallWatch{Store: s, Author: "gordon-cole", Metrics: metrics.New(),
		Now: func() time.Time { return sentAt.Add(17*time.Minute + 30*time.Second) },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// TestStallNoticeRecorded: an ask still tried past the threshold gets
// one notice on its task, keyed by its Session and value, naming its
// last reason; the counter counts it.
func TestStallNoticeRecorded(t *testing.T) {
	s := &fakeStallStore{asks: []store.StalledAsk{{Session: "session-hollingsworth", Value: "2445/k1",
		State: store.ActionPending, LastError: "session busy with another turn: turn turn-7 (running)",
		CreatedAt: sentAt}}}
	w := newStallWatch(s)
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.olderThan != DefaultStallAfter || s.lookback != StallLookback || s.limit != MaxStallNoticesPerPass {
		t.Errorf("read (%s, %s, %d), want the defaults", s.olderThan, s.lookback, s.limit)
	}
	want := []store.TranscriptEntry{{TaskID: 2445, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: "gordon-cole", Detail: "ask-stalled", Key: "ask-stalled/session-hollingsworth/2445/k1",
		Body: "No reply yet to the ask sent at 2026-12-12 05:34 UTC, after 17 min: Gordon is still trying " +
			"Session session-hollingsworth (0 failed attempts so far). Last reason: session busy with another " +
			"turn: turn turn-7 (running)."}}
	if !reflect.DeepEqual(s.entries, want) {
		t.Errorf("entries %+v\nwant %+v", s.entries, want)
	}
	if got := testutil.ToFloat64(w.Metrics.AsksStalled); got != 1 {
		t.Errorf("stall notices %v, want 1", got)
	}
}

// TestStallNoticeRecordedAlready: a notice another replica recorded
// meanwhile is neither counted nor logged again.
func TestStallNoticeRecordedAlready(t *testing.T) {
	a := store.StalledAsk{Session: "session-hollingsworth", Value: "2445/k1", State: store.ActionPending,
		CreatedAt: sentAt}
	recorded := store.TranscriptEntry{TaskID: 2445, Key: store.AskStallKey(a.Session, a.Value), Body: "by another replica"}
	s := &fakeStallStore{asks: []store.StalledAsk{a}, entries: []store.TranscriptEntry{recorded}}
	w := newStallWatch(s)
	var logged bytes.Buffer
	w.Log = slog.New(slog.NewTextHandler(&logged, nil))
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.entries, []store.TranscriptEntry{recorded}) {
		t.Errorf("entries %+v, want the other replica's only", s.entries)
	}
	if got := testutil.ToFloat64(w.Metrics.AsksStalled); got != 0 {
		t.Errorf("stall notices %v, want none counted", got)
	}
	if logged.Len() != 0 {
		t.Errorf("logged %q, want nothing", logged.String())
	}
}

// TestStallAfterConfigured: a set threshold replaces the default.
func TestStallAfterConfigured(t *testing.T) {
	s := &fakeStallStore{}
	w := newStallWatch(s)
	w.After = 3 * time.Minute
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.olderThan != 3*time.Minute {
		t.Errorf("threshold %s, want 3m", s.olderThan)
	}
}

// TestStallNoticeText: a dead-lettered ask says Gordon gave up; an ask
// without a last error has no reason sentence; Markdown in the reason is
// escaped.
func TestStallNoticeText(t *testing.T) {
	now := sentAt.Add(time.Hour)
	for name, c := range map[string]struct {
		ask  store.StalledAsk
		want string
	}{
		"dead-lettered": {store.StalledAsk{Session: "ask-gordon", State: store.ActionFailed, Attempts: 20,
			LastError: "session ask-gordon not found", CreatedAt: sentAt},
			"No reply to the ask sent at 2026-12-12 05:34 UTC: Gordon gave up on Session ask-gordon after 20 " +
				"failed attempts. Last reason: session ask-gordon not found."},
		"no reason": {store.StalledAsk{Session: "ask-gordon", State: store.ActionRunning, Attempts: 2,
			CreatedAt: sentAt},
			"No reply yet to the ask sent at 2026-12-12 05:34 UTC, after 60 min: Gordon is still trying " +
				"Session ask-gordon (2 failed attempts so far)."},
		"markdown escaped": {store.StalledAsk{Session: "ask-gordon", State: store.ActionAmbiguous,
			LastError: "turn *x* failed.", CreatedAt: sentAt},
			"No reply yet to the ask sent at 2026-12-12 05:34 UTC, after 60 min: Gordon is still trying " +
				"Session ask-gordon (0 failed attempts so far). Last reason: turn \\*x\\* failed."},
	} {
		t.Run(name, func(t *testing.T) {
			if got := StallNotice(c.ask, now); got != c.want {
				t.Errorf("notice %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestStallGauge: the gauge holds each kind's oldest open ask, zero for
// a kind with none.
func TestStallGauge(t *testing.T) {
	s := &fakeStallStore{ages: map[string]time.Duration{string(action.AskSession): 90 * time.Second}}
	w := newStallWatch(s)
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(w.Metrics.AskOldest.WithLabelValues(string(action.AskSession))); got != 90 {
		t.Errorf("ask-session age %v, want 90", got)
	}
	if got := testutil.ToFloat64(w.Metrics.AskOldest.WithLabelValues(string(action.ChatSession))); got != 0 {
		t.Errorf("chat-session age %v, want 0", got)
	}
}

// TestStallErrors: a failed age read still records the notices, a
// failed notice read still sets the gauge, and a malformed value or a
// failed write is reported without stopping the others.
func TestStallErrors(t *testing.T) {
	boom := errors.New("boom")
	s := &fakeStallStore{agesErr: boom, asks: []store.StalledAsk{{Session: "a", Value: "nope", CreatedAt: sentAt},
		{Session: "a", Value: "7/k", CreatedAt: sentAt}}}
	w := newStallWatch(s)
	err := w.Once(context.Background())
	if !errors.Is(err, boom) || len(s.entries) != 1 || s.entries[0].TaskID != 7 {
		t.Fatalf("err %v, entries %+v; want the age error and task 7's notice", err, s.entries)
	}
	if want := `ask "nope" on session a: no task in its value`; !slices.Contains(strings.Split(err.Error(), "\n"), want) {
		t.Errorf("err %q, want the malformed value %q", err, want)
	}

	s = &fakeStallStore{asksErr: boom, ages: map[string]time.Duration{string(action.ChatSession): time.Minute}}
	w = newStallWatch(s)
	if err := w.Once(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err %v, want the read's", err)
	}
	if got := testutil.ToFloat64(w.Metrics.AskOldest.WithLabelValues(string(action.ChatSession))); got != 60 {
		t.Errorf("chat-session age %v, want 60", got)
	}

	s = &fakeStallStore{recordErr: boom, asks: []store.StalledAsk{{Session: "a", Value: "7/k", CreatedAt: sentAt}}}
	w = newStallWatch(s)
	if err := w.Once(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err %v, want the write's", err)
	}
	if got := testutil.ToFloat64(w.Metrics.AsksStalled); got != 0 {
		t.Errorf("stall notices %v, want none counted", got)
	}
}

// TestAskTask: an ask value's task is its leading positive id.
func TestAskTask(t *testing.T) {
	for value, want := range map[string]int64{"2445/k1": 2445, "12/a/b": 12, "x/k": 0, "0/k": 0, "-3/k": 0, "2445": 0} {
		got, ok := askTask(value)
		if got != want && ok || ok != (want > 0) {
			t.Errorf("askTask(%q) = %d, %v; want %d", value, got, ok, want)
		}
	}
}

package alerttriage

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakeStore plans on snap and answers with done (or err), recording the
// pass's arguments and plan.
type fakeStore struct {
	snap   store.AlertSnapshot
	done   store.AlertPassed
	err    error
	now    time.Time
	labels store.AlertLabels
	author string
	plan   store.AlertPlan
}

func (f *fakeStore) AlertPass(_ context.Context, now time.Time, labels store.AlertLabels, author string,
	plan func(store.AlertSnapshot) store.AlertPlan) (store.AlertPassed, error) {
	f.now, f.labels, f.author = now, labels, author
	if f.err != nil {
		return store.AlertPassed{}, f.err
	}
	f.plan = plan(f.snap)
	return f.done, nil
}

func pass(f *fakeStore) (*Pass, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	return &Pass{Store: f, Settings: settings(), Author: "gordon", Now: func() time.Time { return now },
		Metrics: metrics.New(), Log: logging.New(logs, slog.LevelDebug)}, logs
}

func TestPassQueuesABatchAndCountsIt(t *testing.T) {
	snap := snapshot()
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-time.Hour))}
	f := &fakeStore{snap: snap, done: store.AlertPassed{Batch: 41, Task: 900}}
	p, logs := pass(f)
	p.Settings.NoAgentLabel = "no-agent"
	if err := p.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantLabels := store.AlertLabels{Triage: route.ClusterTriageLabel, NoAgent: "no-agent"}
	if f.labels != wantLabels || f.author != "gordon" || !f.now.Equal(now) || f.plan.Batch == nil {
		t.Fatalf("pass called with %+v %q %s, plan %+v", f.labels, f.author, f.now, f.plan)
	}
	m := p.Metrics
	if got := testutil.ToFloat64(m.AlertTriageRuns); got != 1 {
		t.Errorf("runs dispatched %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.AlertTriagePasses.WithLabelValues(metrics.AlertPassOK)); got != 1 {
		t.Errorf("passes ok %v, want 1", got)
	}
	if !strings.Contains(logs.String(), "alert batch queued") {
		t.Errorf("logs %s", logs)
	}
}

func TestPassCountsDeferralsCommentsAndTheQueue(t *testing.T) {
	snap := snapshot()
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-time.Hour))}
	snap.RunsToday, snap.LastBatch, snap.LastBatchTask = 12, 40, 880
	limit := store.AlertNotice{Task: 880, Kind: notice.AlertLimit, Key: "gordon/alert-limit/40"}
	f := &fakeStore{snap: snap, done: store.AlertPassed{Notices: []store.AlertNotice{limit}, Waiting: 1}}
	p, _ := pass(f)
	if err := p.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := p.Metrics
	for name, c := range map[string]struct{ got, want float64 }{
		"deferrals":      {testutil.ToFloat64(m.AlertTriageDeferrals), 1},
		"limit comments": {testutil.ToFloat64(m.AlertComments.WithLabelValues(notice.AlertLimit)), 1},
		"queued":         {testutil.ToFloat64(m.AlertCausesQueued), 1},
		"runs":           {testutil.ToFloat64(m.AlertTriageRuns), 0},
	} {
		if c.got != c.want {
			t.Errorf("%s %v, want %v", name, c.got, c.want)
		}
	}
}

func TestPassFailure(t *testing.T) {
	boom := errors.New("boom")
	p, _ := pass(&fakeStore{err: boom})
	if err := p.Once(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err %v, want boom", err)
	}
	if got := testutil.ToFloat64(p.Metrics.AlertTriagePasses.WithLabelValues(metrics.AlertPassError)); got != 1 {
		t.Errorf("passes failed %v, want 1", got)
	}
}

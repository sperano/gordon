package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/podlog/contract"
	"github.com/sperano/gordon/internal/podlog/kube"
	podstream "github.com/sperano/gordon/internal/podlog/stream"
	"github.com/sperano/gordon/internal/podlog/stream/streamtest"
	"github.com/sperano/gordon/internal/store"
)

// testPoll is how often a test hub reads its run again; testSettle bounds
// a first snapshot's wait for its finished attempts' logs.
const (
	testPoll   = time.Millisecond
	testSettle = 10 * time.Second
)

// newPods reads src through a real hub; options change its config.
func newPods(t *testing.T, src *streamtest.Source, options ...func(*podstream.Config)) (*Pods, *podstream.Hub) {
	t.Helper()
	cfg := podstream.Config{Source: src, Logger: slog.New(slog.DiscardHandler), PollInterval: testPoll,
		RereadDelay: time.Millisecond, IdleTimeout: time.Hour, SettleTimeout: testSettle}
	for _, o := range options {
		o(&cfg)
	}
	h, err := podstream.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return &Pods{Hub: h, Cluster: streamtest.Cluster, Namespace: streamtest.Namespace}, h
}

// finishedRun is the fabricated run, succeeded, its one attempt's log the
// lines numbered 1 to count, read to its end.
func finishedRun(count int64) *streamtest.Source {
	src := streamtest.NewSource(contract.PhaseSucceeded, contract.RunnerUnknown)
	src.SetAttempts(streamtest.Attempt(streamtest.PodUID, 0, contract.ContainerTerminated))
	src.AddReads(attemptID(), streamtest.Deliver(streamtest.Origin("log"), streamtest.Lines(1, count), kube.EndComplete, ""))
	return src
}

// runningRun is the fabricated run, running, its one attempt's log
// followed as the test sends lines.
func runningRun(lines <-chan string) *streamtest.Source {
	src := streamtest.NewSource(contract.PhaseRunning, contract.RunnerUnknown)
	src.SetAttempts(streamtest.Attempt(streamtest.PodUID, 0, contract.ContainerRunning))
	src.AddReads(attemptID(), streamtest.Follow(streamtest.Origin("log"), lines))
	return src
}

func attemptID() string {
	return contract.AttemptKey{PodUID: streamtest.PodUID, Container: kube.AgentContainer}.ID()
}

// eventID is the id of line's event in the fabricated attempt's log.
func eventID(line int64) string {
	return fmt.Sprintf("%s:%s:%d:0", attemptID(), streamtest.Origin("log"), line)
}

// TestFollowReadsARunFromItsPods follows a finished run through the hub
// to its end: every line's event stored once, in order, and the end.
func TestFollowReadsARunFromItsPods(t *testing.T) {
	const lines = 5
	pods, _ := newPods(t, finishedRun(lines))
	rs := store.RunStream{StreamLease: store.StreamLease{TaskUID: streamtest.TaskUID, Token: "t1"}}
	st := newFakeStore(rs)
	if err := newFollower(pods, st).Follow(ctx(t), rs); err != nil {
		t.Fatalf("Follow = %v, want nil", err)
	}
	var ids []string
	for _, u := range st.updates {
		for _, e := range u.Events {
			ids = append(ids, e.ID)
		}
	}
	want := []string{eventID(1), eventID(2), eventID(3), eventID(4), eventID(5)}
	if !slices.Equal(ids, want) {
		t.Fatalf("events %v, want %v", ids, want)
	}
	if last := st.updates[len(st.updates)-1]; last.Ended != store.StreamRunFinished {
		t.Fatalf("last update %+v, want the run_finished end", last)
	}
	if got := st.updates[0].Epoch; got == "" {
		t.Fatal("the snapshot stored no epoch")
	}
}

func TestPodsSnapshot(t *testing.T) {
	pods, _ := newPods(t, finishedRun(2))
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	var run contract.Run
	if err := json.Unmarshal(s.Run, &run); err != nil {
		t.Fatal(err)
	}
	if run.Key != streamtest.Key || run.Phase != contract.PhaseSucceeded {
		t.Fatalf("run %+v, want the fabricated run, succeeded", run)
	}
	if len(s.Attempts) != 1 || len(s.Events) != 2 || s.Stream.Epoch == "" || s.Stream.LastSeq < 2 {
		t.Fatalf("snapshot: %d attempts, %d events, stream %+v; want 1, 2 and a position", len(s.Attempts),
			len(s.Events), s.Stream)
	}
}

func TestPodsRunNotFound(t *testing.T) {
	pods, _ := newPods(t, finishedRun(1))
	other := streamtest.RetryPodUID // a UID the source holds no Task for
	if _, err := pods.Snapshot(ctx(t), other); !errors.Is(err, ErrRunNotFound) || !errors.Is(err, kube.ErrRunNotFound) {
		t.Fatalf("Snapshot = %v, want ErrRunNotFound", err)
	}
	if _, err := pods.Events(ctx(t), other, "e", 1); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Events = %v, want ErrRunNotFound", err)
	}
}

func TestPodsPassesOtherErrorsOn(t *testing.T) {
	src := finishedRun(1)
	forbidden := fmt.Errorf("%w: rbac", kube.ErrForbidden)
	src.SetRunError(forbidden)
	pods, _ := newPods(t, src)
	if _, err := pods.Snapshot(ctx(t), streamtest.TaskUID); !errors.Is(err, kube.ErrForbidden) || errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Snapshot = %v, want ErrForbidden", err)
	}
	if _, err := pods.Events(ctx(t), streamtest.TaskUID, "e", 1); !errors.Is(err, kube.ErrForbidden) {
		t.Fatalf("Events = %v, want ErrForbidden", err)
	}
}

// TestPodsEventsOfAnotherEpoch: a cursor of an epoch the hub does not
// hold gets its reset, then nothing.
func TestPodsEventsOfAnotherEpoch(t *testing.T) {
	pods, _ := newPods(t, finishedRun(1))
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, "gone", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	fr, err := frames.Next(ctx(t))
	if err != nil || fr.Event != contract.SSEReset || fr.ID != "" {
		t.Fatalf("Next = %+v, %v; want a reset", fr, err)
	}
	var reset contract.Reset
	if err := json.Unmarshal([]byte(fr.Data), &reset); err != nil || reset.Reason != contract.ResetEpochChanged {
		t.Fatalf("reset %s (%v), want epoch_changed", fr.Data, err)
	}
	if _, err := frames.Next(ctx(t)); !errors.Is(err, errStreamEnded) {
		t.Fatalf("Next after the reset = %v, want errStreamEnded", err)
	}
}

// TestPodsEventsAfterTheEnd: a cursor at the end update is closed; one
// before it replays the end.
func TestPodsEventsAfterTheEnd(t *testing.T) {
	pods, _ := newPods(t, finishedRun(1))
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, s.Stream.LastSeq)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	var end Frame
	for end.Event != contract.SSEEnd {
		if end, err = frames.Next(ctx(t)); err != nil {
			t.Fatalf("Next = %v before the end", err)
		}
	}
	_, seq, _ := splitID(end.ID)
	if _, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, seq); !errors.Is(err, ErrStreamClosed) {
		t.Fatalf("Events at the end = %v, want ErrStreamClosed", err)
	}
}

// TestPodsEventsLive: an update published after the subscription comes
// through.
func TestPodsEventsLive(t *testing.T) {
	lines := make(chan string)
	pods, _ := newPods(t, runningRun(lines))
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, s.Stream.LastSeq)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	lines <- `{"n":1}`
	for {
		fr, err := frames.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if fr.Event != contract.SSETranscript {
			continue
		}
		if e, err := event(json.RawMessage(fr.Data)); err != nil || e.ID != eventID(1) {
			t.Fatalf("transcript %+v (%v), want line 1's event", e, err)
		}
		return
	}
}

// TestPodsEventsTooSlow: a subscriber that falls behind the hub's queue
// gets the client_too_slow reset, then nothing.
func TestPodsEventsTooSlow(t *testing.T) {
	lines := make(chan string)
	pods, _ := newPods(t, runningRun(lines), func(c *podstream.Config) { c.Bounds.ClientQueue = 1 })
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, s.Stream.LastSeq)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	skipReplay(t, frames)
	sub := frames.(*subscription).sub
	for n := 1; ; n++ {
		select {
		case lines <- fmt.Sprintf(`{"n":%d}`, n):
			continue
		case <-sub.Done():
		}
		break
	}
	fr, err := frames.Next(ctx(t))
	if err != nil || fr.Event != contract.SSEReset {
		t.Fatalf("Next = %+v, %v; want the reset", fr, err)
	}
	var reset contract.Reset
	if err := json.Unmarshal([]byte(fr.Data), &reset); err != nil || reset.Reason != contract.ResetClientTooSlow {
		t.Fatalf("reset %s (%v), want client_too_slow", fr.Data, err)
	}
	if _, err := frames.Next(ctx(t)); !errors.Is(err, errStreamEnded) {
		t.Fatalf("Next after the reset = %v, want errStreamEnded", err)
	}
}

// skipReplay reads the updates a subscription replays: those published
// between the snapshot and the subscription.
func skipReplay(t *testing.T, frames Frames) {
	t.Helper()
	sub := frames.(*subscription)
	for sub.replay < len(sub.sub.Replay) {
		if _, err := frames.Next(ctx(t)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPodsEventsHubClosed: a hub that stops following ends the stream
// without an end update.
func TestPodsEventsHubClosed(t *testing.T) {
	pods, h := newPods(t, runningRun(make(chan string)))
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, s.Stream.LastSeq)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	skipReplay(t, frames)
	h.Close()
	if _, err := frames.Next(ctx(t)); !errors.Is(err, errStreamEnded) {
		t.Fatalf("Next = %v, want errStreamEnded", err)
	}
}

func TestPodsEventsStopWithTheirContext(t *testing.T) {
	pods, _ := newPods(t, runningRun(make(chan string)))
	s, err := pods.Snapshot(ctx(t), streamtest.TaskUID)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := pods.Events(ctx(t), streamtest.TaskUID, s.Stream.Epoch, s.Stream.LastSeq)
	if err != nil {
		t.Fatal(err)
	}
	defer frames.Close()
	skipReplay(t, frames)
	c, cancel := context.WithCancel(context.Background())
	cancel()
	// An update already queued may come first; the canceled context ends
	// the stream once none is.
	for {
		_, err := frames.Next(c)
		if err == nil {
			continue
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Next = %v, want context.Canceled", err)
		}
		return
	}
}

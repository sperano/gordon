package webapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

func TestParseCursor(t *testing.T) {
	nine := "5"
	for i := range MaxFollowedRuns + 1 {
		nine += fmt.Sprintf(",%x:1", i+10)
	}
	ok := map[string]cursor{
		"":            {runs: map[string]int64{}},
		"5":           {entry: 5, runs: map[string]int64{}},
		"0,ab-1:3":    {runs: map[string]int64{"ab-1": 3}},
		"7,cd:0,ab:2": {entry: 7, runs: map[string]int64{"ab": 2, "cd": 0}},
	}
	for s, want := range ok {
		got, valid := parseCursor(s)
		if !valid || got.entry != want.entry || fmt.Sprint(got.runs) != fmt.Sprint(want.runs) {
			t.Errorf("parseCursor(%q) = %+v, %v; want %+v", s, got, valid, want)
		}
	}
	for _, s := range []string{"0", "-1", "x", "5,", "5,ab", "5,ab:-1", "5,ab:x", "5,AB:1", "5,ab:1,ab:2",
		"5,:1", nine, ",ab:1"} {
		if got, valid := parseCursor(s); valid {
			t.Errorf("parseCursor(%q) = %+v, want refused", s, got)
		}
	}
}

func TestCursorStringSortsTheRuns(t *testing.T) {
	c := cursor{entry: 4, runs: map[string]int64{"cd": 0, "ab": 9}}
	if got := c.String(); got != "4,ab:9,cd:0" {
		t.Fatalf("String = %q, want 4,ab:9,cd:0", got)
	}
	if got := (cursor{entry: 4}).String(); got != "4" {
		t.Fatalf("String without runs = %q, want 4", got)
	}
}

// runStore is a stream store with task 1's run streams (Vikunja task
// 2001) and their events.
func runStore(streams ...store.RunStreamView) *graphtest.Store {
	s := streamStore()
	s.Streams = map[int64][]store.RunStreamView{2001: streams}
	s.Events = map[string][]store.StoredRunEvent{}
	return s
}

func runStream(uid, ended string, events int) store.RunStreamView {
	return store.RunStreamView{TaskUID: uid, RunName: "vik-2001", VikunjaID: 2001, Ended: ended, Events: events,
		CreatedAt: stamp, UpdatedAt: stamp}
}

func addRunEvents(s *graphtest.Store, uid string, positions ...int64) {
	s.Lock()
	defer s.Unlock()
	for _, p := range positions {
		s.Events[uid] = append(s.Events[uid], store.StoredRunEvent{Pos: p,
			RunEvent: store.RunEvent{Body: json.RawMessage(fmt.Sprintf(`{"id":"e%d"}`, p))}})
	}
}

func setStream(s *graphtest.Store, i int, v store.RunStreamView) {
	s.Lock()
	defer s.Unlock()
	s.Streams[2001][i] = v
}

func headerEvent(v store.RunStreamView) string {
	return fmt.Sprintf("event: run\ndata: {\"taskUid\":%q,\"runName\":\"vik-2001\",\"attempts\":[],\"events\":%d,"+
		"\"dropped\":0,\"sourceDropped\":0,\"ended\":%q,\"createdAt\":\"2026-12-06T12:00:00Z\","+
		"\"updatedAt\":\"2026-12-06T12:00:00Z\"}\n\n", v.TaskUID, v.Events, v.Ended)
}

func runEvent(id, uid string, pos int64) string {
	return fmt.Sprintf("id: %s\nevent: run-event\ndata: {\"taskUid\":%q,\"pos\":\"%d\",\"event\":{\"id\":\"e%d\"}}\n\n",
		id, uid, pos, pos)
}

func TestStreamFollowsALiveRunUntilItEnds(t *testing.T) {
	live := runStream("bb", "", 2)
	s := runStore(runStream("aa", store.StreamRunFinished, 1), live)
	addRunEvents(s, "aa", 1)
	addRunEvents(s, "bb", 2, 3)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	d.tick() // nothing new: nothing sent
	addRunEvents(s, "bb", 7)
	live.Events = 3
	setStream(s, 1, live)
	d.tick()
	s.Lock()
	s.Entries[1] = append(s.Entries[1], entry(4))
	s.Unlock()
	addRunEvents(s, "bb", 8)
	ended := live
	ended.Events, ended.Ended = 4, store.StreamRunFinished
	setStream(s, 1, ended)
	d.tick()
	s.Lock()
	s.Entries[1] = append(s.Entries[1], entry(6))
	s.Unlock()
	addRunEvents(s, "bb", 9) // after its end: not followed any more
	d.tick()
	want := retry + taskEvent("RUNNING") + headerEvent(runStream("bb", "", 2)) + runEvent("0,bb:2", "bb", 2) +
		runEvent("0,bb:3", "bb", 3) + headerEvent(live) + runEvent("0,bb:7", "bb", 7) +
		"id: 4,bb:7\n" + strings.TrimPrefix(entryEvent(4), "id: 4\n") + headerEvent(ended) +
		runEvent("4,bb:8", "bb", 8) + entryEvent(6)
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

func TestStreamResumesTheRunsOfItsCursor(t *testing.T) {
	for name, c := range map[string]struct{ target, lastID string }{
		"after":         {"/api/tasks/1/events?after=3,aa:2,cc:9", ""},
		"Last-Event-ID": {"/api/tasks/1/events", "3,aa:2,cc:9"},
	} {
		// aa ended after the cursor's position; cc is not listed any more.
		s := runStore(runStream("aa", store.StreamRunFinished, 3), runStream("bb", "", 1))
		addRunEvents(s, "aa", 1, 2, 5)
		addRunEvents(s, "bb", 4)
		d := open(t, newAPI(s, nil), c.target, c.lastID)
		d.idle()
		d.tick()
		addRunEvents(s, "bb", 6)
		d.tick()
		want := retry + taskEvent("RUNNING") + headerEvent(runStream("aa", store.StreamRunFinished, 3)) +
			runEvent("3,aa:5,bb:0", "aa", 5) + headerEvent(runStream("bb", "", 1)) + runEvent("3,bb:4", "bb", 4) +
			runEvent("3,bb:6", "bb", 6)
		if got := d.close(); got != want {
			t.Fatalf("%s: stream\n%q\nwant\n%q", name, got, want)
		}
	}
}

func TestStreamFollowsTheNewestLiveRunsUpToTheBound(t *testing.T) {
	var streams []store.RunStreamView
	for i := range MaxFollowedRuns + 1 {
		streams = append(streams, runStream(fmt.Sprintf("%d", i+10), "", 0))
	}
	s := runStore(streams...)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	out := d.close()
	if n := strings.Count(out, "event: run\n"); n != MaxFollowedRuns || strings.Contains(out, `"taskUid":"10"`) {
		t.Fatalf("%d runs followed in %q; want the %d newest, not the oldest", n, out, MaxFollowedRuns)
	}
	if !strings.Contains(out, `"taskUid":"11"`) || !strings.Contains(out, `"taskUid":"18"`) {
		t.Fatalf("stream %q, want runs 11 to 18", out)
	}
}

func TestStreamPagesThroughEveryRunEvent(t *testing.T) {
	s := runStore(runStream("aa", "", 2*runEventPage+1))
	positions := make([]int64, 2*runEventPage+1)
	for i := range positions {
		positions[i] = int64(i + 1)
	}
	addRunEvents(s, "aa", positions...)
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	out := d.close()
	last := int64(len(positions))
	if n := strings.Count(out, "event: run-event\n"); n != len(positions) ||
		!strings.HasSuffix(out, runEvent(fmt.Sprintf("0,aa:%d", last), "aa", last)) {
		t.Fatalf("%d run events sent; want %d ending with the last", n, len(positions))
	}
	if s.Reads["RunEvents"] != 3 {
		t.Errorf("%d run event reads, want 3 (two full pages and a short one)", s.Reads["RunEvents"])
	}
}

func TestStreamRunEventsResetTheIdleCount(t *testing.T) {
	s := runStore(runStream("aa", "", 0))
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	for range keepaliveTicks - 1 {
		d.tick()
	}
	addRunEvents(s, "aa", 1)
	d.tick()
	for range keepaliveTicks - 1 {
		d.tick()
	}
	want := retry + taskEvent("RUNNING") + headerEvent(runStream("aa", "", 0)) + runEvent("0,aa:1", "aa", 1)
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q (no keepalive)", got, want)
	}
}

func TestStreamClosesOnAFailedRunRead(t *testing.T) {
	for _, method := range []string{"TaskRunStreams", "RunEvents"} {
		var logs bytes.Buffer
		s := runStore(runStream("aa", "", 0))
		d := open(t, newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))),
			"/api/tasks/1/events", "")
		d.idle()
		s.Lock()
		s.Fail = map[string]error{method: errors.New("connection reset")}
		s.Unlock()
		if d.tick() {
			t.Fatalf("%s: stream still open after a failed read", method)
		}
		if want := "level=WARN msg=\"event stream read failed\" error=\"connection reset\"\n"; logs.String() != want {
			t.Fatalf("%s: log %q, want %q", method, logs.String(), want)
		}
	}
}

func TestStreamRefusesABadCursor(t *testing.T) {
	h := newAPI(runStore(), nil).Handler()
	for _, after := range []string{"5,AB:1", "5,ab:-1", "0"} {
		wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/1/events?after="+after, owner, ""),
			http.StatusBadRequest, ErrBadAfter)
	}
}

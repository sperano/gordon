package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// streamUID is the Task UID of followedRun's run.
const streamUID = "3f8e2a4c-1b2d-4e5f-8a9b-0c1d2e3f4a5b"

// streamTTL is the lease the run event tests claim and renew.
const streamTTL = time.Minute

var wideCaps = store.RunEventCaps{Events: 1000, Bytes: 1 << 20}

// followedRun records a run of task 5 and its Task's UID.
func followedRun(t *testing.T, s *store.Store) {
	t.Helper()
	id := recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	if err := s.RunSubmitted(ctx, runName, id, streamUID, kelos.PhaseRunning); err != nil {
		t.Fatal(err)
	}
}

// claimAll claims at most limit streams of any class.
func claimAll(limit int) store.StreamClaim {
	return store.StreamClaim{Owner: "w", Limit: limit, Others: limit, TTL: streamTTL}
}

// claimStream claims the one stream there is.
func claimStream(t *testing.T, s *store.Store) store.RunStream {
	t.Helper()
	got, err := s.ClaimRunStreams(ctx, claimAll(10))
	if err != nil || len(got) != 1 {
		t.Fatalf("ClaimRunStreams = %+v, %v; want one stream", got, err)
	}
	return got[0]
}

// noStream fails unless nothing is claimable.
func noStream(t *testing.T, s *store.Store, why string) {
	t.Helper()
	if got, err := s.ClaimRunStreams(ctx, claimAll(10)); err != nil || len(got) != 0 {
		t.Fatalf("ClaimRunStreams %s = %+v, %v; want none", why, got, err)
	}
}

func ev(id string) store.RunEvent {
	return store.RunEvent{ID: id, Kind: "message", Attempt: "a1",
		Body: json.RawMessage(fmt.Sprintf(`{"id":%q,"kind":"message"}`, id))}
}

func eventIDs(t *testing.T, s *store.Store, after int64, limit int) []string {
	t.Helper()
	got, err := s.RunEvents(ctx, streamUID, after, limit)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	return ids
}

func record(t *testing.T, s *store.Store, l store.StreamLease, u store.RunStreamUpdate, caps store.RunEventCaps) {
	t.Helper()
	if err := s.RecordRunStream(ctx, l, u, streamTTL, caps); err != nil {
		t.Fatalf("RecordRunStream: %v", err)
	}
}

func TestClaimRunStreams(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	noStream(t, s, "of a run with no Task yet")
	storetest.Exec(t, dbURL, `UPDATE runs SET task_uid = 'Not-A-UID', state = 'active'`)
	noStream(t, s, "of a run whose UID is not one")
	storetest.Exec(t, dbURL, `UPDATE runs SET task_uid = $1, state = 'finished', task_exists = false`, streamUID)
	noStream(t, s, "of a finished run whose Task is gone, never followed")
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'active', task_exists = true`)
	first := claimStream(t, s)
	want := store.RunStream{StreamLease: store.StreamLease{TaskUID: streamUID, Token: first.Token},
		RunName: runName, VikunjaID: transcriptTask}
	if first.Token == "" || first != want {
		t.Fatalf("claimed %+v, want %+v", first, want)
	}
	noStream(t, s, "of a leased stream")
	if err := s.ReleaseRunStream(ctx, first.StreamLease, 0); err != nil {
		t.Fatal(err)
	}
	second := claimStream(t, s)
	if second.Token == first.Token {
		t.Fatal("a claim after the release reused the token")
	}
	if err := s.RenewRunStream(ctx, first.StreamLease, streamTTL); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("RenewRunStream of a released lease = %v, want ErrLeaseLost", err)
	}
	if err := s.ReleaseRunStream(ctx, first.StreamLease, 0); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("ReleaseRunStream of a released lease = %v, want ErrLeaseLost", err)
	}
	if err := s.RenewRunStream(ctx, second.StreamLease, streamTTL); err != nil {
		t.Fatalf("RenewRunStream: %v", err)
	}
	if err := s.ReleaseRunStream(ctx, second.StreamLease, time.Hour); err != nil {
		t.Fatal(err)
	}
	noStream(t, s, "during its retry wait")
	storetest.Exec(t, dbURL, `UPDATE run_streams SET lease_until = now() - interval '1 second'`)
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished', task_exists = false`)
	third := claimStream(t, s)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET lease_until = now() - interval '1 second'`)
	fourth := claimStream(t, s)
	if fourth.Token == third.Token {
		t.Fatal("a claim of an expired lease reused its token")
	}
	if err := s.RecordRunStream(ctx, third.StreamLease, store.RunStreamUpdate{Epoch: "e", LastSeq: 1,
		SourceDropped: -1}, streamTTL, wideCaps); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("RecordRunStream with an expired lease = %v, want ErrLeaseLost", err)
	}
	if err := s.RecordRunStream(ctx, fourth.StreamLease, store.RunStreamUpdate{Epoch: "e", LastSeq: 1,
		SourceDropped: -1}, streamTTL, wideCaps); err != nil {
		t.Fatalf("RecordRunStream with the new lease: %v", err)
	}
}

// TestClaimRunStreamsFirstSighting pins which runs with no stream row yet
// get one: those not finished, and finished ones whose Task is present.
func TestClaimRunStreamsFirstSighting(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	for _, c := range []struct {
		name, state string
		taskExists  bool
	}{
		{"finished with its Task present", "finished", true},
		{"active with its Task gone", "active", false},
	} {
		storetest.Exec(t, dbURL, `DELETE FROM run_streams`)
		storetest.Exec(t, dbURL, `UPDATE runs SET task_uid = $1, state = $2, task_exists = $3`,
			streamUID, c.state, c.taskExists)
		got, err := s.ClaimRunStreams(ctx, claimAll(10))
		if err != nil || len(got) != 1 || got[0].TaskUID != streamUID {
			t.Fatalf("ClaimRunStreams of a run %s = %+v, %v; want its stream", c.name, got, err)
		}
	}
}

func TestRecordRunStream(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	l := claimStream(t, s).StreamLease
	record(t, s, l, store.RunStreamUpdate{Epoch: "e1", LastSeq: 4, Run: json.RawMessage(`{"phase":"running"}`),
		Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{"id":"a1","v":1}`)}},
		Events:   []store.RunEvent{ev("ev1"), ev("ev2")}, SourceDropped: 2}, wideCaps)
	// A NUL in runner text, which jsonb would refuse.
	nul := store.RunEvent{ID: "ev3", Kind: "message", Attempt: "a1", Body: json.RawMessage(`{"text":"a\u0000b"}`)}
	record(t, s, l, store.RunStreamUpdate{Epoch: "e2", LastSeq: 1, SourceDropped: -1,
		Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{"id":"a1","v":2}`)},
			{ID: "a1", Body: json.RawMessage(`{"id":"a1","v":3}`)}, {ID: "a0", Body: json.RawMessage(`{"id":"a0"}`)}},
		Events: []store.RunEvent{ev("ev2"), nul}}, wideCaps)
	v, err := s.RunStreamOf(ctx, streamUID)
	if err != nil {
		t.Fatal(err)
	}
	wantAttempts := []store.RunAttempt{{ID: "a0", Body: json.RawMessage(`{"id":"a0"}`)},
		{ID: "a1", Body: json.RawMessage(`{"id":"a1","v":3}`)}}
	if v.RunName != runName || v.VikunjaID != transcriptTask || string(v.Run) != `{"phase":"running"}` ||
		v.Events != 3 || v.Dropped != 0 || v.SourceDropped != 2 || v.Ended != "" ||
		!reflect.DeepEqual(v.Attempts, wantAttempts) {
		t.Fatalf("RunStreamOf = %+v", v)
	}
	if got := eventIDs(t, s, 0, 10); !reflect.DeepEqual(got, []string{"ev1", "ev2", "ev3"}) {
		t.Fatalf("events = %v, want ev1, ev2, ev3 once each", got)
	}
	all, err := s.RunEvents(ctx, streamUID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if string(all[2].Body) != `{"text":"a\u0000b"}` || all[2].Kind != "message" || all[2].Attempt != "a1" {
		t.Fatalf("stored %+v, want it as sent", all[2])
	}
	if got := eventIDs(t, s, all[0].Pos, 1); !reflect.DeepEqual(got, []string{"ev2"}) {
		t.Fatalf("events after the first, one = %v, want [ev2]", got)
	}
	if err := s.ReleaseRunStream(ctx, l, 0); err != nil {
		t.Fatal(err)
	}
	again := claimStream(t, s)
	if again.Epoch != "e2" || again.LastSeq != 1 {
		t.Fatalf("claimed at %s:%d, want e2:1", again.Epoch, again.LastSeq)
	}
	if err := s.RecordRunStream(ctx, l, store.RunStreamUpdate{Epoch: "e9", Events: []store.RunEvent{ev("ev9")}},
		streamTTL, wideCaps); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("RecordRunStream with a lost lease = %v, want ErrLeaseLost", err)
	}
	if got := eventIDs(t, s, 0, 10); len(got) != 3 {
		t.Fatalf("events after a lost lease's write = %v, want the 3 before", got)
	}
	record(t, s, again.StreamLease, store.RunStreamUpdate{Epoch: "e2", LastSeq: 2, SourceDropped: -1,
		Ended: store.StreamRunFinished}, wideCaps)
	if v, err := s.RunStreamOf(ctx, streamUID); err != nil || v.Ended != store.StreamRunFinished {
		t.Fatalf("RunStreamOf after the end = %+v, %v", v, err)
	}
	if err := s.RenewRunStream(ctx, again.StreamLease, streamTTL); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("RenewRunStream of an ended stream = %v, want ErrLeaseLost", err)
	}
	noStream(t, s, "of an ended stream")
	if _, err := s.RunStreamOf(ctx, "0000"); !errors.Is(err, store.ErrNoRunStream) {
		t.Fatalf("RunStreamOf of no stream = %v, want ErrNoRunStream", err)
	}
}

func TestRecordRunStreamDropsTheOldestPastItsCaps(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	l := claimStream(t, s).StreamLease
	batch := evRange
	// 11 events past a cap of 10 keep 9 (the cap less a tenth).
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 1, SourceDropped: -1, Events: batch(1, 11)},
		store.RunEventCaps{Events: 10, Bytes: 1 << 20})
	if got := eventIDs(t, s, 0, 20); !reflect.DeepEqual(got, []string{"ev03", "ev04", "ev05", "ev06", "ev07",
		"ev08", "ev09", "ev10", "ev11"}) {
		t.Fatalf("events past the count cap = %v", got)
	}
	v, err := s.RunStreamOf(ctx, streamUID)
	if err != nil || v.Events != 9 || v.Dropped != 2 {
		t.Fatalf("RunStreamOf = %+v, %v; want 9 events, 2 dropped", v, err)
	}
	size := int64(len(ev("ev01").Body))
	bytesCap := store.RunEventCaps{Events: 1000, Bytes: 10 * size}
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 2, SourceDropped: -1, Events: batch(12, 12)}, bytesCap)
	if got := eventIDs(t, s, 0, 20); len(got) != 10 {
		t.Fatalf("events at the byte cap = %v, want all 10 kept", got)
	}
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 3, SourceDropped: -1, Events: batch(13, 13)}, bytesCap)
	if got := eventIDs(t, s, 0, 20); !reflect.DeepEqual(got, []string{"ev05", "ev06", "ev07", "ev08", "ev09",
		"ev10", "ev11", "ev12", "ev13"}) {
		t.Fatalf("events past the byte cap = %v", got)
	}
	if v, err := s.RunStreamOf(ctx, streamUID); err != nil || v.Events != 9 || v.Dropped != 4 {
		t.Fatalf("RunStreamOf = %+v, %v; want 9 events, 4 dropped", v, err)
	}
}

// TestRecordRunStreamSkipsPrunedEventsOnASnapshot: a snapshot read
// again after the caps pruned the oldest events does not add them back.
func TestRecordRunStreamSkipsPrunedEventsOnASnapshot(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	l := claimStream(t, s).StreamLease
	caps := store.RunEventCaps{Events: 10, Bytes: 1 << 20}
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 1, SourceDropped: -1, Events: evRange(1, 11)}, caps)
	record(t, s, l, store.RunStreamUpdate{Epoch: "f", LastSeq: 1, SourceDropped: -1, Events: evRange(1, 12)}, caps)
	if got := eventIDs(t, s, 0, 20); !reflect.DeepEqual(got, idRange(3, 12)) {
		t.Fatalf("events after the snapshot = %v, want %v", got, idRange(3, 12))
	}
	if v, err := s.RunStreamOf(ctx, streamUID); err != nil || v.Events != 10 || v.Dropped != 2 {
		t.Fatalf("RunStreamOf = %+v, %v; want 10 events, 2 dropped", v, err)
	}
}

// evRange is the events ev<from> to ev<to>, two digits each.
func evRange(from, to int) []store.RunEvent {
	var out []store.RunEvent
	for _, id := range idRange(from, to) {
		out = append(out, ev(id))
	}
	return out
}

func idRange(from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("ev%02d", i))
	}
	return out
}

func TestPruneRunStreams(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	l := claimStream(t, s).StreamLease
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 1, SourceDropped: -1, Events: []store.RunEvent{ev("ev1")},
		Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{}`)}}}, wideCaps)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET updated_at = now() - interval '2 days'`)
	if n, err := s.PruneRunStreams(ctx, 24*time.Hour); n != 0 || err != nil {
		t.Fatalf("PruneRunStreams of a leased stream = %d, %v; want 0", n, err)
	}
	record(t, s, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 2, SourceDropped: -1, Ended: store.StreamRunDeleted},
		wideCaps)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET updated_at = now() - interval '2 days'`)
	if n, err := s.PruneRunStreams(ctx, 72*time.Hour); n != 0 || err != nil {
		t.Fatalf("PruneRunStreams within the retention = %d, %v; want 0", n, err)
	}
	if n, err := s.PruneRunStreams(ctx, 24*time.Hour); n != 1 || err != nil {
		t.Fatalf("PruneRunStreams past the retention = %d, %v; want 1", n, err)
	}
	if _, err := s.RunStreamOf(ctx, streamUID); !errors.Is(err, store.ErrNoRunStream) {
		t.Fatalf("RunStreamOf after the prune = %v, want ErrNoRunStream", err)
	}
	if n := count(t, dbURL, `SELECT (SELECT count(*) FROM run_events) + (SELECT count(*) FROM run_attempts)`); n != 0 {
		t.Fatalf("%d events and attempts left after the prune, want 0", n)
	}
}

// TestGrantRunStreams: the worker follows, records, releases and prunes
// streams but changes no stream's run or event; the web role reads them
// and writes nothing.
func TestGrantRunStreams(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	followedRun(t, owner)
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	l := claimStream(t, ws).StreamLease
	if err := ws.RenewRunStream(ctx, l, streamTTL); err != nil {
		t.Fatalf("worker RenewRunStream: %v", err)
	}
	record(t, ws, l, store.RunStreamUpdate{Epoch: "e", LastSeq: 1, Run: json.RawMessage(`{}`), SourceDropped: 0,
		Events: []store.RunEvent{ev("ev1"), ev("ev2")}, Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{}`)}}},
		store.RunEventCaps{Events: 1, Bytes: 1 << 20})
	if err := ws.ReleaseRunStream(ctx, l, 0); err != nil {
		t.Fatalf("worker ReleaseRunStream: %v", err)
	}
	if _, err := ws.PruneRunStreams(ctx, time.Hour); err != nil {
		t.Fatalf("worker PruneRunStreams: %v", err)
	}
	wconn := roleConn(t, dbURL, worker)
	for _, q := range []string{`UPDATE run_streams SET run_name = 'x'`, `UPDATE run_streams SET vikunja_id = 9`,
		`UPDATE run_events SET body = '{}'`, `UPDATE run_attempts SET attempt_id = 'x'`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	webs, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webs.Close()
	if v, err := webs.RunStreamOf(ctx, streamUID); err != nil || len(v.Attempts) != 1 || v.Events != 1 {
		t.Fatalf("web RunStreamOf = %+v, %v; want its attempt and its one event kept", v, err)
	}
	if got := eventIDs(t, webs, 0, 10); !reflect.DeepEqual(got, []string{"ev2"}) {
		t.Fatalf("web RunEvents = %v, want [ev2]", got)
	}
	nconn := roleConn(t, dbURL, web)
	for _, q := range []string{`DELETE FROM run_events`, `UPDATE run_streams SET ended = 'run_deleted'`,
		`INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES ('` + streamUID + `', 'a2', '{}')`} {
		if _, err := nconn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

package store_test

import (
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	// sessionID is the session id the tests store (any UUID).
	sessionID = "7f7cff8a-386f-5c39-8d22-283d6fcd7f8f"
	// nextUID is the Task UID of followedRun's run's next generation.
	nextUID = "3f8e2a4c-1b2d-4e5f-8a9b-0c1d2e3f4a5c"
	// sessionFile holds a NUL, which only bytea keeps.
	sessionFile = "{\"a\":1}\n\x00\n"
	// sessionFileSHA is sha256sum of sessionFile, computed outside Go.
	sessionFileSHA = "29d1f12a92f606178be55ac05342de766137b1343c4db3ae7e8beb7dfe5adfed"
	// nextSessionID is a second session id, for a replacement upload.
	nextSessionID = "0d4c1f7e-5b2a-4c3d-9e8f-1a2b3c4d5e6f"
)

func putSession(t *testing.T, s *store.Store, task int64, uid, body string) store.Session {
	t.Helper()
	got, err := s.PutSession(ctx, store.SessionPut{TaskID: task, TaskUID: uid, SessionID: sessionID,
		Body: []byte(body)})
	if err != nil {
		t.Fatalf("PutSession %s: %v", uid, err)
	}
	return got
}

func TestPutSessionStoresTheRunsFile(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	put := putSession(t, s, 5, streamUID, sessionFile)
	if put.RunName != runName || put.SessionID != sessionID || put.Bytes != int64(len(sessionFile)) ||
		hex.EncodeToString(put.SHA256) != sessionFileSHA || put.Body != nil {
		t.Fatalf("PutSession = %+v", put)
	}
	got, err := s.SessionOf(ctx, 5, streamUID)
	if err != nil || string(got.Body) != sessionFile || got.RunName != runName || got.SessionID != sessionID ||
		got.TaskID != 5 || got.TaskUID != streamUID || hex.EncodeToString(got.SHA256) != sessionFileSHA {
		t.Fatalf("SessionOf = %+v, %v", got, err)
	}
}

// runInbox is the current generation (inbox row) of followedRun's run.
func runInbox(t *testing.T, dbURL string) int64 {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `SELECT inbox_id FROM runs WHERE name = $1`, []any{runName}, &inbox)
	return inbox
}

func TestPutSessionByRunNameStoresUnderTheRunsTaskUID(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	put, err := s.PutSession(ctx, store.SessionPut{TaskID: 5, RunName: runName, InboxID: runInbox(t, dbURL),
		SessionID: sessionID, Body: []byte(sessionFile)})
	if err != nil || put.TaskUID != streamUID || put.RunName != runName {
		t.Fatalf("PutSession = %+v, %v", put, err)
	}
	if got, err := s.SessionOf(ctx, 5, streamUID); err != nil || string(got.Body) != sessionFile {
		t.Fatalf("SessionOf = %+v, %v", got, err)
	}
}

// TestPutSessionByRunNameRefusesWhatIsNoRunOfTheTask: another task's
// run, an unknown run, a run with no Task yet and another generation of
// the run (a replaced pod's upload) store nothing.
func TestPutSessionByRunNameRefusesWhatIsNoRunOfTheTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	inbox := runInbox(t, dbURL)
	notSubmitted := "vik-5-p-not-submitted"
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile)
		SELECT '`+notSubmitted+`', family, project, inbox_id, identity, profile FROM runs WHERE name = '`+runName+`'`)
	for _, c := range []struct {
		task  int64
		name  string
		inbox int64
	}{{6, runName, inbox}, {5, "vik-5-p-unknown", inbox}, {5, notSubmitted, inbox}, {5, runName, inbox + 1}} {
		_, err := s.PutSession(ctx, store.SessionPut{TaskID: c.task, RunName: c.name, InboxID: c.inbox,
			SessionID: sessionID, Body: []byte(sessionFile)})
		if !errors.Is(err, store.ErrNotTaskRun) {
			t.Errorf("PutSession task %d run %s/%d = %v, want ErrNotTaskRun", c.task, c.name, c.inbox, err)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM agent_sessions`); n != 0 {
		t.Fatalf("%d sessions stored, want none", n)
	}
}

// TestPutSessionNamesItsRunOneWay: a put naming its run both by UID and
// by name, by neither, or by a name with no generation is refused before
// anything is written.
func TestPutSessionNamesItsRunOneWay(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	inbox := runInbox(t, dbURL)
	for _, p := range []store.SessionPut{
		{TaskUID: streamUID, RunName: runName, InboxID: inbox},
		{TaskUID: streamUID, InboxID: inbox},
		{},
		{RunName: runName},
		{InboxID: inbox},
	} {
		p.TaskID, p.SessionID, p.Body = 5, sessionID, []byte(sessionFile)
		if _, err := s.PutSession(ctx, p); err == nil || errors.Is(err, store.ErrNotTaskRun) {
			t.Errorf("PutSession %q/%q/%d = %v, want an addressing error", p.TaskUID, p.RunName, p.InboxID, err)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM agent_sessions`); n != 0 {
		t.Fatalf("%d sessions stored, want none", n)
	}
}

func TestPutSessionReplacesTheRunsFile(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	first := putSession(t, s, 5, streamUID, "old\n")
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = updated_at - interval '1 hour'`)
	second, err := s.PutSession(ctx, store.SessionPut{TaskID: 5, TaskUID: streamUID, SessionID: nextSessionID,
		Body: []byte(sessionFile)})
	if err != nil {
		t.Fatal(err)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) || second.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("second put %+v after %+v: want its creation kept and its update moved", second, first)
	}
	got, err := s.SessionOf(ctx, 5, streamUID)
	if err != nil || string(got.Body) != sessionFile || got.Bytes != int64(len(sessionFile)) ||
		hex.EncodeToString(got.SHA256) != sessionFileSHA || got.SessionID != nextSessionID {
		t.Fatalf("SessionOf = %+v, %v", got, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM agent_sessions`); n != 1 {
		t.Fatalf("%d sessions, want 1", n)
	}
}

func TestPutSessionRefusesAUIDThatIsNoRunOfTheTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	for _, c := range []struct {
		task int64
		uid  string
	}{{6, streamUID}, {5, nextUID}} {
		_, err := s.PutSession(ctx, store.SessionPut{TaskID: c.task, TaskUID: c.uid, SessionID: sessionID,
			Body: []byte(sessionFile)})
		if !errors.Is(err, store.ErrNotTaskRun) {
			t.Errorf("PutSession task %d uid %s = %v, want ErrNotTaskRun", c.task, c.uid, err)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM agent_sessions`); n != 0 {
		t.Fatalf("%d sessions stored, want none", n)
	}
}

func TestSessionOfAnotherTaskIsNone(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	putSession(t, s, 5, streamUID, sessionFile)
	if _, err := s.SessionOf(ctx, 6, streamUID); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("SessionOf task 6 = %v, want ErrNoSession", err)
	}
	if _, err := s.SessionOf(ctx, 5, nextUID); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("SessionOf an unstored run = %v, want ErrNoSession", err)
	}
}

// TestLatestSessionIsTheLastWritten: a run's next generation stores its
// own session beside the first's, and the latest is the last written.
func TestLatestSessionIsTheLastWritten(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.LatestSession(ctx, 5); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("LatestSession of no session = %v, want ErrNoSession", err)
	}
	followedRun(t, s)
	putSession(t, s, 5, streamUID, "first\n")
	var inbox int64
	storetest.QueryRow(t, dbURL, `SELECT inbox_id FROM runs WHERE name = $1`, []any{runName}, &inbox)
	if err := s.RunSubmitted(ctx, runName, inbox, nextUID, kelos.PhaseRunning); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = now() - interval '1 hour'`)
	putSession(t, s, 5, nextUID, "second\n")
	if got, err := s.LatestSession(ctx, 5); err != nil || got.TaskUID != nextUID || string(got.Body) != "second\n" {
		t.Fatalf("LatestSession = %+v, %v; want the next generation's", got, err)
	}
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = now() - interval '2 hours' WHERE task_uid = $1`,
		nextUID)
	if got, err := s.LatestSession(ctx, 5); err != nil || got.TaskUID != streamUID || string(got.Body) != "first\n" {
		t.Fatalf("LatestSession = %+v, %v; want the first generation's, written last", got, err)
	}
	if _, err := s.LatestSession(ctx, 6); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("LatestSession of task 6 = %v, want ErrNoSession", err)
	}
}

// askSessionID is the session id of task 5's ask row (session.ID(5)).
const askSessionID = "7f7cff8a-386f-5c39-8d22-283d6fcd7f8f"

func TestPutAskSessionStoresAndReplacesTheTasksAskRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	first, err := s.PutAskSession(ctx, 5, askSessionID, []byte("old\n"))
	if err != nil {
		t.Fatal(err)
	}
	if first.TaskUID != askSessionID || first.RunName != store.AskRunName || first.SessionID != askSessionID ||
		first.Bytes != int64(len("old\n")) || first.Body != nil {
		t.Fatalf("PutAskSession = %+v", first)
	}
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = updated_at - interval '1 hour'`)
	second, err := s.PutAskSession(ctx, 5, askSessionID, []byte(sessionFile))
	if err != nil || !second.CreatedAt.Equal(first.CreatedAt) || second.UpdatedAt.Before(first.UpdatedAt) ||
		hex.EncodeToString(second.SHA256) != sessionFileSHA {
		t.Fatalf("second PutAskSession = %+v, %v after %+v: want the row replaced", second, err, first)
	}
	got, err := s.LatestSession(ctx, 5)
	if err != nil || string(got.Body) != sessionFile || got.TaskUID != askSessionID || got.RunName != store.AskRunName {
		t.Fatalf("LatestSession = %+v, %v", got, err)
	}
	var origin string
	storetest.QueryRow(t, dbURL, `SELECT origin FROM agent_sessions`, nil, &origin)
	if n := count(t, dbURL, `SELECT count(*) FROM agent_sessions`); n != 1 || origin != store.OriginAsk {
		t.Fatalf("%d rows of origin %q, want 1 of %q", n, origin, store.OriginAsk)
	}
}

// TestAskAndRunSessionsShareTheTasksLatest: a run resumes the ask's
// conversation and the next ask the run's: whichever wrote last.
func TestAskAndRunSessionsShareTheTasksLatest(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	putSession(t, s, 5, streamUID, "run\n")
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = now() - interval '1 hour'`)
	if _, err := s.PutAskSession(ctx, 5, askSessionID, []byte("ask\n")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LatestSession(ctx, 5); err != nil || string(got.Body) != "ask\n" {
		t.Fatalf("LatestSession after the ask = %+v, %v; want the ask's", got, err)
	}
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = now() - interval '1 hour' WHERE origin = 'ask'`)
	putSession(t, s, 5, streamUID, "run again\n")
	if got, err := s.LatestSession(ctx, 5); err != nil || string(got.Body) != "run again\n" {
		t.Fatalf("LatestSession after the run = %+v, %v; want the run's", got, err)
	}
	if _, err := s.SessionOf(ctx, 5, askSessionID); err != nil {
		t.Fatalf("SessionOf the ask row = %v", err)
	}
	var origin string
	storetest.QueryRow(t, dbURL, `SELECT origin FROM agent_sessions WHERE task_uid = $1`, []any{streamUID}, &origin)
	if origin != store.OriginRun {
		t.Fatalf("run row origin %q, want %q", origin, store.OriginRun)
	}
}

// TestPutAskSessionRefusesAnotherTasksKey: a key stored for task 5 is
// never replaced from task 6, nor a run's row by an ask.
func TestPutAskSessionRefusesAnotherTasksKey(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.PutAskSession(ctx, 5, askSessionID, []byte("five\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutAskSession(ctx, 6, askSessionID, []byte("six\n")); !errors.Is(err, store.ErrNotTaskRun) {
		t.Fatalf("PutAskSession of task 6 = %v, want ErrNotTaskRun", err)
	}
	if got, err := s.LatestSession(ctx, 5); err != nil || string(got.Body) != "five\n" {
		t.Fatalf("LatestSession = %+v, %v; want task 5's file kept", got, err)
	}
}

func TestPutAskSessionRefusesARunsRow(t *testing.T) {
	s, _ := storetest.Open(t)
	followedRun(t, s)
	putSession(t, s, 5, streamUID, "run\n")
	if _, err := s.PutAskSession(ctx, 5, streamUID, []byte("ask\n")); !errors.Is(err, store.ErrNotTaskRun) {
		t.Fatalf("PutAskSession over a run's row = %v, want ErrNotTaskRun", err)
	}
	if got, err := s.SessionOf(ctx, 5, streamUID); err != nil || string(got.Body) != "run\n" {
		t.Fatalf("SessionOf the run = %+v, %v; want its file kept", got, err)
	}
}

func TestPruneSessions(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	putSession(t, s, 5, streamUID, sessionFile)
	storetest.Exec(t, dbURL, `UPDATE agent_sessions SET updated_at = now() - interval '2 days'`)
	if n, err := s.PruneSessions(ctx, 72*time.Hour); n != 0 || err != nil {
		t.Fatalf("PruneSessions within the retention = %d, %v; want 0", n, err)
	}
	if n, err := s.PruneSessions(ctx, 24*time.Hour); n != 1 || err != nil {
		t.Fatalf("PruneSessions past the retention = %d, %v; want 1", n, err)
	}
	if _, err := s.SessionOf(ctx, 5, streamUID); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("SessionOf after the prune = %v, want ErrNoSession", err)
	}
}

// TestGrantAgentSessions: the worker stores, reads and prunes sessions
// but never moves one to another run or task; the web role has none.
func TestGrantAgentSessions(t *testing.T) {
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
	putSession(t, ws, 5, streamUID, "old\n")
	putSession(t, ws, 5, streamUID, sessionFile)
	if _, err := ws.SessionOf(ctx, 5, streamUID); err != nil {
		t.Fatalf("worker SessionOf: %v", err)
	}
	if _, err := ws.LatestSession(ctx, 5); err != nil {
		t.Fatalf("worker LatestSession: %v", err)
	}
	if _, err := ws.PutAskSession(ctx, 5, askSessionID, []byte(sessionFile)); err != nil {
		t.Fatalf("worker PutAskSession: %v", err)
	}
	if _, err := ws.PutAskSession(ctx, 5, askSessionID, []byte("next\n")); err != nil {
		t.Fatalf("worker PutAskSession again: %v", err)
	}
	if _, err := ws.PruneSessions(ctx, time.Hour); err != nil {
		t.Fatalf("worker PruneSessions: %v", err)
	}
	wconn := roleConn(t, dbURL, worker)
	for _, q := range []string{`UPDATE agent_sessions SET run_name = 'x'`, `UPDATE agent_sessions SET task_key = 9`,
		`UPDATE agent_sessions SET task_uid = 'ab'`, `UPDATE agent_sessions SET origin = 'run'`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	nconn := roleConn(t, dbURL, web)
	for _, q := range []string{`SELECT count(*) FROM agent_sessions`, `DELETE FROM agent_sessions`} {
		if _, err := nconn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

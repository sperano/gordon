package store_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// insertStream stores a stream of a Vikunja task created minutes after a
// fixed time, with attempts (their ids).
func insertStream(t *testing.T, dbURL, uid string, vikunjaID int64, minutes int, attempts ...string) {
	t.Helper()
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, vikunja_id, created_at, updated_at)
		VALUES ($1, 'run-' || $1, $2, $3, $3)`, uid, vikunjaID, at)
	for _, a := range attempts {
		storetest.Exec(t, dbURL, `INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES ($1, $2, $3)`,
			uid, a, `{"id":"`+a+`"}`)
	}
}

func streamSummary(streams []store.RunStreamView) []string {
	out := []string{}
	for _, v := range streams {
		s := v.TaskUID + ":" + v.RunName + ":" + string(v.Run)
		for _, a := range v.Attempts {
			s += ":" + a.ID + "=" + string(a.Body)
		}
		out = append(out, s)
	}
	return out
}

func TestTaskRunStreamsReadsTheMostRecentOldestFirst(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertStream(t, dbURL, "aa", 101, 2, "a2", "a1")
	insertStream(t, dbURL, "bb", 101, 1)
	insertStream(t, dbURL, "cc", 101, 3, "c1")
	insertStream(t, dbURL, "dd", 102, 4, "d1")
	storetest.Exec(t, dbURL, `UPDATE run_streams SET run = '{"phase":"running"}', events = 7, dropped = 2,
		source_dropped = 1, ended = 'run_finished' WHERE task_uid = 'cc'`)
	got, err := web.TaskRunStreams(ctx, 101, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"bb:run-bb:", `aa:run-aa::a1={"id":"a1"}:a2={"id":"a2"}`, `cc:run-cc:{"phase":"running"}:c1={"id":"c1"}`}
	if !reflect.DeepEqual(streamSummary(got), want) {
		t.Fatalf("TaskRunStreams = %q, want %q", streamSummary(got), want)
	}
	c := got[2]
	if c.VikunjaID != 101 || c.Events != 7 || c.Dropped != 2 || c.SourceDropped != 1 || c.Ended != store.StreamRunFinished ||
		!c.CreatedAt.Equal(time.Date(2026, 12, 6, 12, 3, 0, 0, time.UTC)) {
		t.Fatalf("stream cc = %+v", c)
	}
	if got[0].Run != nil {
		t.Fatalf("run before the first snapshot = %q, want nil", got[0].Run)
	}
	latest, err := web.TaskRunStreams(ctx, 101, 2)
	if err != nil {
		t.Fatal(err)
	}
	if ids := streamSummary(latest); len(ids) != 2 || ids[0] != want[1] || ids[1] != want[2] {
		t.Fatalf("TaskRunStreams limit 2 = %q, want the two most recent, oldest first", ids)
	}
	none, err := web.TaskRunStreams(ctx, 103, 10)
	if err != nil || len(none) != 0 {
		t.Fatalf("TaskRunStreams of a task without streams = %+v, %v", none, err)
	}
}

func TestTaskRunStreamsKeepsTheRunAsStored(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertStream(t, dbURL, "aa", 101, 1)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET run = '{"text":"a\u0000b"}'`)
	got, err := web.TaskRunStreams(ctx, 101, 10)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Run, json.RawMessage(`{"text":"a\u0000b"}`)) {
		t.Fatalf("TaskRunStreams = %+v, %v; want the run as stored", got, err)
	}
}

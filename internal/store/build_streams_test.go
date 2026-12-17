package store_test

import (
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// Build Task UIDs.
const (
	buildUID1 = "0b1d0000-0000-4000-8000-000000000001"
	buildUID2 = "0b1d0000-0000-4000-8000-000000000002"
)

// workerStore opens the store as a granted worker role.
func workerStore(t *testing.T, owner *store.Store, dbURL string) *store.Store {
	t.Helper()
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	return ws
}

func claimedNames(t *testing.T, s *store.Store) []string {
	t.Helper()
	got, err := s.ClaimRunStreams(ctx, claimAll(10))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, rs := range got {
		if rs.VikunjaID != 0 || rs.Token == "" {
			t.Fatalf("claimed build stream %+v, want task 0 and a token", rs)
		}
		names = append(names, rs.TaskUID+"="+rs.RunName)
	}
	sort.Strings(names)
	return names
}

// TestRecordBuildStreamsThenClaim: the worker records each build Task
// once, skipping one without a UID of the stream's form or a name, and
// claims the recorded streams until they end.
func TestRecordBuildStreamsThenClaim(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	tasks := []store.BuildTask{{UID: buildUID1, Name: "img-a-1"}, {UID: buildUID2, Name: "img-b-2"},
		{UID: "Not-A-UID", Name: "img-c-3"}, {UID: "0b1d", Name: ""}}
	if n, err := ws.RecordBuildStreams(ctx, tasks); err != nil || n != 2 {
		t.Fatalf("RecordBuildStreams = %d, %v; want 2", n, err)
	}
	if n, err := ws.RecordBuildStreams(ctx, tasks); err != nil || n != 0 {
		t.Fatalf("RecordBuildStreams again = %d, %v; want 0", n, err)
	}
	if n, err := ws.RecordBuildStreams(ctx, nil); err != nil || n != 0 {
		t.Fatalf("RecordBuildStreams of none = %d, %v; want 0", n, err)
	}
	want := []string{buildUID1 + "=img-a-1", buildUID2 + "=img-b-2"}
	if got := claimedNames(t, ws); !reflect.DeepEqual(got, want) {
		t.Fatalf("claimed %v, want %v", got, want)
	}
	noStream(t, ws, "of leased build streams")
	storetest.Exec(t, dbURL, `UPDATE run_streams SET lease_until = now() - interval '1 second'`)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET ended = 'run_finished' WHERE task_uid = $1`, buildUID1)
	if got := claimedNames(t, ws); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("claimed after an end %v, want %v", got, want[1:])
	}
}

// TestClaimRunStreamsTakesTheOldestFirstAcrossRunsAndBuilds: the
// follower slots go to the least recently updated stream, a task's run
// or a build.
func TestClaimRunStreamsTakesTheOldestFirstAcrossRunsAndBuilds(t *testing.T) {
	s, dbURL := storetest.Open(t)
	followedRun(t, s)
	storetest.Exec(t, dbURL, `UPDATE runs SET updated_at = now()`)
	if _, err := s.RecordBuildStreams(ctx, []store.BuildTask{{UID: buildUID1, Name: "img-a-1"}}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE run_streams SET updated_at = now() - interval '1 hour'`)
	got, err := s.ClaimRunStreams(ctx, claimAll(1))
	if err != nil || len(got) != 1 || got[0].TaskUID != buildUID1 {
		t.Fatalf("ClaimRunStreams(1) = %+v, %v; want the build", got, err)
	}
	got, err = s.ClaimRunStreams(ctx, claimAll(1))
	if err != nil || len(got) != 1 || got[0].TaskUID != streamUID || got[0].VikunjaID != transcriptTask {
		t.Fatalf("ClaimRunStreams(1) again = %+v, %v; want the run", got, err)
	}
}

func TestBuildRunStreamReadsTheNewestOfItsName(t *testing.T) {
	_, web, dbURL := webStore(t)
	if _, err := web.BuildRunStream(ctx, "img-a-1"); !errors.Is(err, store.ErrNoRunStream) {
		t.Fatalf("BuildRunStream with none = %v, want ErrNoRunStream", err)
	}
	insertNamedStream(t, dbURL, "aa", "img-a-1", 0, 1)
	insertNamedStream(t, dbURL, "bb", "img-a-1", 0, 2)
	insertNamedStream(t, dbURL, "cc", "img-a-1", 101, 3) // a task's run: not a build
	storetest.Exec(t, dbURL, `INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES ('bb', 'a1', '{"id":"a1"}')`)
	v, err := web.BuildRunStream(ctx, "img-a-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := streamSummary([]store.RunStreamView{v}); !reflect.DeepEqual(got, []string{`bb:img-a-1::a1={"id":"a1"}`}) ||
		v.VikunjaID != 0 {
		t.Fatalf("BuildRunStream = %v (task %d), want bb with its attempt", got, v.VikunjaID)
	}
}

// TestTaskZeroReadsNoBuildStream: a build's stream (task 0) is read by
// its name only, never as a run of task 0.
func TestTaskZeroReadsNoBuildStream(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertNamedStream(t, dbURL, "aa", "img-a-1", 0, 1)
	streams, err := web.TaskRunStreams(ctx, 0, 10)
	if err != nil || len(streams) != 0 {
		t.Fatalf("TaskRunStreams(0) = %v, %v; want none", streamSummary(streams), err)
	}
	usage, err := web.TaskUsage(ctx, 0, 10)
	if err != nil || len(usage.Streams) != 0 || usage.Total != 0 {
		t.Fatalf("TaskUsage(0) = %d streams, total %d, %v; want none", len(usage.Streams), usage.Total, err)
	}
	if v, err := web.BuildRunStream(ctx, "img-a-1"); err != nil || v.TaskUID != "aa" {
		t.Fatalf("BuildRunStream = %q, %v; want aa", v.TaskUID, err)
	}
}

// TestRunStreamsRefuseANegativeTask: the build streams' task 0 is the
// one value the constraint gained.
func TestRunStreamsRefuseANegativeTask(t *testing.T) {
	_, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `INSERT INTO run_streams (task_uid, run_name, task_key) VALUES ('aa', 'r', -1)`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != checkViolation || pgErr.ConstraintName != "run_streams_task_key_check" {
		t.Fatalf("insert of task -1 = %v, want run_streams_task_key_check violated", err)
	}
}

// TestBuildStreamsMigrations: the relaxed check ends validated and the
// build streams' partial index exists, both on task_key since
// 202612170732_task_key_columns.
func TestBuildStreamsMigrations(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var validated bool
	storetest.QueryRow(t, dbURL, `SELECT convalidated FROM pg_constraint WHERE conname = 'run_streams_task_key_check'`, nil, &validated)
	if !validated {
		t.Error("run_streams_task_key_check not validated")
	}
	var def string
	storetest.QueryRow(t, dbURL, `SELECT indexdef FROM pg_indexes WHERE indexname = 'run_streams_build_task_key'`, nil, &def)
	const want = "CREATE INDEX run_streams_build_task_key ON public.run_streams USING btree (run_name) WHERE (task_key = 0)"
	if def != want {
		t.Errorf("run_streams_build_task_key = %q, want %q", def, want)
	}
}

// insertNamedStream stores stream uid of run name for a Vikunja task (0:
// a build) created minutes after a fixed time.
func insertNamedStream(t *testing.T, dbURL, uid, name string, vikunjaID int64, minutes int) {
	t.Helper()
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, task_key, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`, uid, name, vikunjaID, at)
}

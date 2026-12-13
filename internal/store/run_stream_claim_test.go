package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// The Task UIDs of classedRuns' runs.
const (
	taskRunUID     = "7a5c0000-0000-4000-8000-000000000001"
	otherRunUID    = "7a5c0000-0000-4000-8000-000000000002"
	backfillRunUID = "7a5c0000-0000-4000-8000-000000000003"
)

// priorityFamilies are the families the claim tests rank first.
var priorityFamilies = []string{string(run.TaskImplement)}

// classedRuns records three runs of task 5, one of each class, the
// priority one the most recently updated and created: a finished
// review run whose Task remains (an hour old), a live review run (half
// an hour old) and a live implementation run (a minute old).
func classedRuns(t *testing.T, s *store.Store, dbURL string) {
	t.Helper()
	followedRun(t, s)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state,
			task_exists, task_uid, created_at, updated_at)
		SELECT n.name, n.family, project, inbox_id, identity, profile, n.state, true, n.uid, n.at, n.at
		FROM runs, (VALUES
			('impl', $1, 'active', $3, now() - interval '1 minute'),
			('review', $2, 'active', $4, now() - interval '30 minutes'),
			('old-review', $2, 'finished', $5, now() - interval '1 hour')) AS n(name, family, state, uid, at)`,
		string(run.TaskImplement), string(run.PRReview), taskRunUID, otherRunUID, backfillRunUID)
	storetest.Exec(t, dbURL, `DELETE FROM runs WHERE task_uid = $1`, streamUID)
}

// priorityClaim claims at most limit streams, others of them not of the
// task class.
func priorityClaim(limit, others int) store.StreamClaim {
	return store.StreamClaim{Owner: "w", Limit: limit, Others: others, TTL: streamTTL, Priority: priorityFamilies}
}

// claimedUIDs claims c and returns the claimed Task UIDs, each with
// whether it was a priority stream.
func claimedUIDs(t *testing.T, s *store.Store, c store.StreamClaim) []string {
	t.Helper()
	got, err := s.ClaimRunStreams(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, rs := range got {
		mark := ""
		if rs.Priority {
			mark = "!"
		}
		out = append(out, rs.TaskUID+mark)
	}
	return out
}

// TestClaimRunStreamsTakesTheOwnersRunsFirst: a live run of a priority
// family is claimed before older live runs of other families, and a
// finished run's backfill comes last.
func TestClaimRunStreamsTakesTheOwnersRunsFirst(t *testing.T) {
	s, dbURL := storetest.Open(t)
	classedRuns(t, s, dbURL)
	for i, want := range []string{taskRunUID + "!", otherRunUID, backfillRunUID} {
		if got := claimedUIDs(t, s, priorityClaim(1, 1)); !reflect.DeepEqual(got, []string{want}) {
			t.Fatalf("claim %d = %v, want [%s]", i, got, want)
		}
	}
}

// TestClaimRunStreamsCapsTheOthers: Others bounds the streams of other
// classes, never the priority ones.
func TestClaimRunStreamsCapsTheOthers(t *testing.T) {
	s, dbURL := storetest.Open(t)
	classedRuns(t, s, dbURL)
	if got := claimedUIDs(t, s, priorityClaim(3, 0)); !reflect.DeepEqual(got, []string{taskRunUID + "!"}) {
		t.Fatalf("claim with no other = %v, want the priority run alone", got)
	}
	if got := claimedUIDs(t, s, priorityClaim(3, 0)); len(got) != 0 {
		t.Fatalf("claim with no other and no priority run left = %v, want none", got)
	}
	if got := claimedUIDs(t, s, priorityClaim(3, 1)); !reflect.DeepEqual(got, []string{otherRunUID}) {
		t.Fatalf("claim with one other = %v, want the live review run", got)
	}
}

// TestWaitingRunStreams: each class counts its claimable streams and
// the wait of the oldest since its run was created, or since its lease
// expired; a leased stream does not wait, and a class with none is zero.
func TestWaitingRunStreams(t *testing.T) {
	s, dbURL := storetest.Open(t)
	classedRuns(t, s, dbURL)
	got := waiting(t, s)
	assertWait(t, got, store.StreamClassTask, 1, time.Minute)
	assertWait(t, got, store.StreamClassOther, 1, 30*time.Minute)
	assertWait(t, got, store.StreamClassBackfill, 1, time.Hour)

	claimedUIDs(t, s, priorityClaim(1, 0))
	assertWait(t, waiting(t, s), store.StreamClassTask, 0, 0)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET lease_until = now() - interval '2 minutes'`)
	assertWait(t, waiting(t, s), store.StreamClassTask, 1, 2*time.Minute)
}

func waiting(t *testing.T, s *store.Store) map[string]store.StreamWait {
	t.Helper()
	got, err := s.WaitingRunStreams(ctx, priorityFamilies)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(store.StreamClasses) {
		t.Fatalf("WaitingRunStreams = %v, want every class", got)
	}
	return got
}

// waitSlack absorbs the time between the test's now() and the read's.
const waitSlack = 10 * time.Second

func assertWait(t *testing.T, got map[string]store.StreamWait, class string, count int, oldest time.Duration) {
	t.Helper()
	w := got[class]
	if w.Count != count || w.Oldest < oldest || w.Oldest > oldest+waitSlack {
		t.Fatalf("waiting %s = %+v, want %d waiting for %v", class, w, count, oldest)
	}
}

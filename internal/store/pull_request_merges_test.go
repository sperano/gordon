package store_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestMergeCommitRecordedOnce: the worker records a link's merge commit
// with it, the first one recorded stays (a later delivery's is ignored),
// and the web role reads it with the task's pull requests; neither role
// may change or delete it.
func TestMergeCommitRecordedOnce(t *testing.T) {
	owner, web, dbURL, webName := webRole(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: webName}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	first, second := strings.Repeat("a", 40), strings.Repeat("b", 40)
	opened := store.PRLink{Repository: "sperano/gordon", Number: 52, TaskID: 101}
	merged, again := opened, opened
	merged.MergeSHA, again.MergeSHA = first, second
	other := store.PRLink{Repository: "sperano/gordon", Number: 53, TaskID: 101}
	for i, l := range [][]store.PRLink{{opened}, {merged}, {again, other}} {
		key := []string{"opened", "merged", "again"}[i]
		accept(t, owner, key)
		if _, err := ws.CompleteWith(ctx, claimOne(t, ws, "w").Lease, route.Decision{Outcome: route.Ignore},
			store.Transcript{Links: l}); err != nil {
			t.Fatalf("%s: worker CompleteWith: %v", key, err)
		}
	}
	links, err := web.TaskPullRequests(ctx, 101)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.PRLink{other, merged}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("TaskPullRequests = %+v, want %+v", links, want)
	}
	deniedAs(t, dbURL, worker, `UPDATE pull_request_merges SET merge_sha = repeat('c', 40)`,
		`DELETE FROM pull_request_merges`)
	deniedAs(t, dbURL, webName, `UPDATE pull_request_merges SET merge_sha = repeat('c', 40)`,
		`DELETE FROM pull_request_merges`,
		`INSERT INTO pull_request_merges VALUES ('sperano/gordon', 53, repeat('c', 40))`)
}

// foreignKeyViolation is the SQLSTATE of a refused foreign key.
const foreignKeyViolation = "23503"

// TestMergeCommitMustBeAFullSHA: the table refuses a merge commit that is
// not 40 lowercase hex digits, and one of a pull request with no link.
func TestMergeCommitMustBeAFullSHA(t *testing.T) {
	_, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `INSERT INTO task_pull_requests (repository, number, vikunja_id)
		VALUES ('sperano/gordon', 52, 101)`)
	for _, c := range []struct{ sql, code string }{
		{`INSERT INTO pull_request_merges VALUES ('sperano/gordon', 52, 'abc')`, checkViolation},
		{`INSERT INTO pull_request_merges VALUES ('sperano/gordon', 52, repeat('A', 40))`, checkViolation},
		{`INSERT INTO pull_request_merges VALUES ('sperano/gordon', 99, repeat('a', 40))`, foreignKeyViolation},
	} {
		var pgErr *pgconn.PgError
		if err := execErr(dbURL, c.sql); !errors.As(err, &pgErr) || pgErr.Code != c.code {
			t.Errorf("%s = %v, want SQLSTATE %s", c.sql, err, c.code)
		}
	}
}

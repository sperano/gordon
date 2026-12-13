package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestTaskTitlesReadsTheNamedTasksAsTheWebRole: the web role reads the
// titles of the tasks it names by Gordon id; an id with no task is
// absent, and no id reads nothing.
func TestTaskTitlesReadsTheNamedTasksAsTheWebRole(t *testing.T) {
	owner, web, dbURL, _ := webRole(t)
	a, b := gordonID(t, owner, 101), gordonID(t, owner, 102)
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Fix the problem X' WHERE id = $1`, a)
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Another' WHERE id = $1`, b)

	got, err := web.TaskTitles(ctx, []int64{a, b, 999999})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]string{a: "Fix the problem X", b: "Another"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskTitles = %+v; want %+v", got, want)
	}
	if got, err := web.TaskTitles(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("TaskTitles(nil) = %+v, %v; want none", got, err)
	}
}

// TestTaskTitlesLooksUpAtMostMaxIDs: past MaxTaskTitles ids, the ones
// after it are not looked up.
func TestTaskTitlesLooksUpAtMostMaxIDs(t *testing.T) {
	owner, web, _, _ := webRole(t)
	first, last := gordonID(t, owner, 101), gordonID(t, owner, 102)
	ids := make([]int64, store.MaxTaskTitles+1)
	ids[0], ids[store.MaxTaskTitles] = first, last

	got, err := web.TaskTitles(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]string{first: "T"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskTitles = %+v; want %+v (%d is past the cap)", got, want, last)
	}
}

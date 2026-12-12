package store_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedRunIdentity inserts run name with identity (JSON) on a fresh inbox
// row.
func seedRunIdentity(t *testing.T, dbURL, name, identity string) {
	t.Helper()
	inbox := seedInboxRow(t, dbURL, "seed/"+name)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile)
		VALUES ($1, $2::jsonb->>'family', 'r', $3, $2::jsonb, '{}')`, name, identity, inbox)
}

// TestRunIdentitiesReadsTheNamedRunsAsTheWebRole: the web role reads the
// identities of the runs it names, a legacy family name read as the
// current one; a name with no run is absent, and no name reads nothing.
func TestRunIdentitiesReadsTheNamedRunsAsTheWebRole(t *testing.T) {
	_, web, dbURL, _ := webRole(t)
	seedRunIdentity(t, dbURL, "grdn-7-gordon-impl-opus",
		`{"family":"task-implement","project":"gordon","variant":"claude-opus","task_id":70,"gordon_task_id":7}`)
	seedRunIdentity(t, dbURL, "vik-8-gordon-followup-cmt9",
		`{"family":"vikunja-followup","project":"gordon","task_id":8,"comment_id":9}`)
	seedRunIdentity(t, dbURL, "other", `{"family":"pr-review"}`)

	got, err := web.RunIdentities(ctx, []string{"grdn-7-gordon-impl-opus", "vik-8-gordon-followup-cmt9", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]run.Identity{
		"grdn-7-gordon-impl-opus": {Family: run.TaskImplement, Project: "gordon", Variant: "claude-opus",
			TaskID: 70, GordonTaskID: 7},
		"vik-8-gordon-followup-cmt9": {Family: run.TaskFollowUp, Project: "gordon", TaskID: 8, CommentID: 9},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunIdentities = %+v; want %+v", got, want)
	}
	if got, err := web.RunIdentities(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("RunIdentities(nil) = %+v, %v; want none", got, err)
	}
}

// TestRunIdentitiesLooksUpAtMostMaxNames: past MaxRunIdentities names,
// the ones after it are not looked up.
func TestRunIdentitiesLooksUpAtMostMaxNames(t *testing.T) {
	_, web, dbURL, _ := webRole(t)
	names := make([]string, store.MaxRunIdentities+1)
	for i := range names {
		names[i] = fmt.Sprintf("run-%d", i)
	}
	first, last := names[0], names[store.MaxRunIdentities]
	seedRunIdentity(t, dbURL, first, `{"family":"pr-review"}`)
	seedRunIdentity(t, dbURL, last, `{"family":"pr-review"}`)

	got, err := web.RunIdentities(ctx, names)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[last]; ok || len(got) != 1 {
		t.Fatalf("RunIdentities = %+v; want %s alone (%s is past the cap)", got, first, last)
	}
}

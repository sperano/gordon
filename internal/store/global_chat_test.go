package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestGlobalChatEntriesAreIdempotentAndLatestFirst(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	workerRole, webRole := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: workerRole, Web: webRole}); err != nil {
		t.Fatal(err)
	}
	worker, err := store.Open(ctx, storetest.WithUser(t, dbURL, workerRole, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	web, err := store.Open(ctx, storetest.WithUser(t, dbURL, webRole, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	empty, err := web.GlobalChatEntries(ctx, -1, 2)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty GlobalChatEntries = %+v, %v; want non-nil empty slice", empty, err)
	}
	for _, e := range []store.GlobalChatEntry{
		{Role: store.GlobalChatOwner, Body: "one", Key: "one"},
		{Role: store.GlobalChatAssistant, Author: "claude-opus", Body: "two", Key: "two"},
		{Role: store.GlobalChatOwner, Body: "three", Key: "three"},
	} {
		if err := worker.RecordGlobalChatEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.RecordGlobalChatEntry(ctx, store.GlobalChatEntry{Role: store.GlobalChatOwner,
		Body: "replacement", Key: "three"}); err != nil {
		t.Fatal(err)
	}
	latest, err := web.GlobalChatEntries(ctx, -1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := chatBodies(latest); !reflect.DeepEqual(got, []string{"two", "three"}) {
		t.Fatalf("latest bodies %v, want [two three] in display order", got)
	}
	after, err := web.GlobalChatEntries(ctx, latest[0].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := chatBodies(after); !reflect.DeepEqual(got, []string{"three"}) {
		t.Fatalf("after bodies %v, want [three]", got)
	}
	if ok, err := worker.GlobalChatKeyRecorded(ctx, "three"); err != nil || !ok {
		t.Fatalf("GlobalChatKeyRecorded = %v, %v", ok, err)
	}
}

func chatBodies(entries []store.GlobalChatEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Body
	}
	return out
}

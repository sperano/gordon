package graph_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

func commandStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), view(2, store.StatusReview, 0)}}
}

func TestStartTaskStoresAWebStart(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { startTask(id: 1, key: "drag-1") { task command duplicate } }`),
		`{"startTask":{"task":"1","command":"start","duplicate":false}}`)
	want := []event.Command{{Key: "web-drag-1", Task: 1001, Name: event.CommandStart}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

func TestCloseTaskStoresAWebClose(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { closeTask(id: "2", key: "drag-2") { task command duplicate } }`),
		`{"closeTask":{"task":"2","command":"close","duplicate":false}}`)
	want := []event.Command{{Key: "web-drag-2", Task: 1002, Name: event.CommandClose}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

func TestCompleteTaskStoresAWebComplete(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { completeTask(id: "2", key: "done-2") { task command duplicate } }`),
		`{"completeTask":{"task":"2","command":"complete","duplicate":false}}`)
	want := []event.Command{{Key: "web-done-2", Task: 1002, Name: event.CommandComplete}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

func TestCommandRecordsTheTokenItWasSentWith(t *testing.T) {
	s := commandStore()
	r := &graph.Resolver{Store: s, Routing: testRouting()}
	for _, c := range []graph.Caller{native, browser} {
		key := fmt.Sprintf("via-%d", c.Via)
		if a := runCaller(t, r, c, `mutation { cancelTask(id: 1, key: "`+key+`") { task } }`); len(a.Errors) > 0 {
			t.Fatalf("errors %q", a.messages())
		}
	}
	if want := []int64{native.TokenID, 0}; !slices.Equal(s.CommandTokens, want) {
		t.Fatalf("command tokens %v, want %v (the token's id, none for the web app)", s.CommandTokens, want)
	}
}

func TestCommandKeySentTwiceIsADuplicate(t *testing.T) {
	s := commandStore()
	run(t, s, `mutation { startTask(id: 1, key: "k") { task } }`)
	wantData(t, run(t, s, `mutation { closeTask(id: 1, key: "k") { command duplicate } }`),
		`{"closeTask":{"command":"close","duplicate":true}}`)
	if len(s.Commands) != 1 || s.Commands[0].Name != event.CommandStart {
		t.Fatalf("commands %+v, want only the start", s.Commands)
	}
}

func TestCommandKeyOfTheLongestLengthIsTaken(t *testing.T) {
	s := commandStore()
	key := strings.Repeat("a", graph.MaxCommandKeyLength)
	a := run(t, s, `mutation { startTask(id: 1, key: "`+key+`") { duplicate } }`)
	wantData(t, a, `{"startTask":{"duplicate":false}}`)
	if len(s.Commands) != 1 || s.Commands[0].Key != event.WebKeyPrefix+key {
		t.Fatalf("commands %+v, want one under %q", s.Commands, event.WebKeyPrefix+key)
	}
}

func TestBadCommandKeyIsRefused(t *testing.T) {
	for name, key := range map[string]string{"empty": "", "too long": strings.Repeat("a", graph.MaxCommandKeyLength+1),
		"space": "a b", "slash": "a/b"} {
		s := commandStore()
		wantError(t, run(t, s, `mutation { startTask(id: 1, key: "`+key+`") { task } }`),
			"key must be 1 to 124 characters of A-Z a-z 0-9 . _ : ~ -", `null`)
		if s.Reads["TaskView"] != 0 || s.Reads["AcceptWebCommand"] != 0 {
			t.Errorf("%s key: reads %v, want none", name, s.Reads)
		}
	}
}

func TestCommandOnNoTaskIsRefused(t *testing.T) {
	s := commandStore()
	wantError(t, run(t, s, `mutation { closeTask(id: 9, key: "k") { task } }`), "no such task", `null`)
	if s.Reads["AcceptWebCommand"] != 0 {
		t.Errorf("AcceptWebCommand called %d times, want 0", s.Reads["AcceptWebCommand"])
	}
}

func TestCommandStoreFailureIsAnError(t *testing.T) {
	for _, method := range []string{"TaskView", "AcceptWebCommand"} {
		s := commandStore()
		s.Fail = map[string]error{method: errors.New("connection refused")}
		wantError(t, run(t, s, `mutation { startTask(id: 1, key: "k") { task } }`), "connection refused", `null`)
		if len(s.Commands) != 0 {
			t.Errorf("%s failing: commands %+v, want none", method, s.Commands)
		}
	}
}

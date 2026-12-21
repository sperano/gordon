package graphtest

import (
	"context"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// TestAskDraftsSortedByKey: AskDrafts answers by key, bytewise, as the
// store does, whatever order the fixture set them in.
func TestAskDraftsSortedByKey(t *testing.T) {
	s := &Store{Drafts: map[int64][]store.AskDraft{7: {{TaskID: 7, Key: "ask/s/b"}, {TaskID: 7, Key: "ask/s/B"},
		{TaskID: 7, Key: "ask/s/a"}}}}
	got, err := s.AskDrafts(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.AskDraft{{TaskID: 7, Key: "ask/s/B"}, {TaskID: 7, Key: "ask/s/a"}, {TaskID: 7, Key: "ask/s/b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %+v, want %+v", got, want)
	}
	if s.Drafts[7][0].Key != "ask/s/b" {
		t.Errorf("fixture reordered: %+v", s.Drafts[7])
	}
}

package graph_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
)

// TestEditTitle: the edit writes the trimmed title as the owner and
// answers the task with it; an edit to the same title changes nothing.
func TestEditTitle(t *testing.T) {
	s := descriptionStore()
	q := `mutation { editTitle(id: 1, title: "  Renamed  ") { id title } }`
	want := `{"editTitle":{"id":"1","title":"Renamed"}}`
	wantData(t, runOwner(t, s, q), want)
	wantData(t, runOwner(t, s, q), want)
	if !reflect.DeepEqual(s.Editors, []string{"eric"}) {
		t.Fatalf("editors %v, want [eric]: one change", s.Editors)
	}
}

// TestEditTitleRefusals: an edit of no task, of an archived one, of a bad
// id, or with a blank, multi-line, over-long or NUL-holding title writes
// nothing.
func TestEditTitleRefusals(t *testing.T) {
	cases := []struct{ name, args, msg string }{
		{"no task", `id: 9, title: "x"`, graph.ErrNoTask.Error()},
		{"archived", `id: 3, title: "x"`, graph.ErrDescriptionArchived.Error()},
		{"bad id", `id: 0, title: "x"`, graph.ErrBadID.Error()},
		{"blank", `id: 1, title: "   "`, "bad command: malformed delivery: title is required"},
		{"two lines", `id: 1, title: "a\nb"`, "bad command: title must be one line"},
		{"carriage return", `id: 1, title: "a\rb"`, "bad command: title must be one line"},
		{"too long", `id: 1, title: "` + strings.Repeat("a", event.MaxSubtaskTitle+1) + `"`,
			"bad command: malformed delivery: title is over 250 bytes"},
		{"NUL", `id: 1, title: "a\u0000b"`, "bad command: malformed delivery: title must be UTF-8 text without NUL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := descriptionStore()
			wantError(t, runOwner(t, s, `mutation { editTitle(`+c.args+`) { id } }`), c.msg, "null")
			if len(s.Editors) != 0 {
				t.Fatalf("editors %v, want none", s.Editors)
			}
		})
	}
}

// TestEditTitleAtTheLimit: a title of exactly the limit is taken.
func TestEditTitleAtTheLimit(t *testing.T) {
	s := descriptionStore()
	title := strings.Repeat("a", event.MaxSubtaskTitle)
	wantData(t, runOwner(t, s, `mutation { editTitle(id: 1, title: "`+title+`") { title } }`),
		`{"editTitle":{"title":"`+title+`"}}`)
}

// TestEditTitleTrimsBeforeTheLimit: a title at the limit once its
// surrounding spaces are trimmed is taken, trimmed.
func TestEditTitleTrimsBeforeTheLimit(t *testing.T) {
	s := descriptionStore()
	title := strings.Repeat("a", event.MaxSubtaskTitle)
	wantData(t, runOwner(t, s, `mutation { editTitle(id: 1, title: "  `+title+`  ") { title } }`),
		`{"editTitle":{"title":"`+title+`"}}`)
}

// TestEditTitleStoreFailure: a failed write answers its error.
func TestEditTitleStoreFailure(t *testing.T) {
	s := descriptionStore()
	s.Fail = map[string]error{"EditTaskTitle": errors.New("db down")}
	wantError(t, runOwner(t, s, `mutation { editTitle(id: 1, title: "x") { id } }`), "db down", "null")
}

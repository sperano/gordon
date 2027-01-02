package event_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCreateTaskRequestRelations: a create-task's request relations are
// blocked_by, blocking or related, each naming a valid project and key,
// each create-task once, and count with its relations toward
// MaxNewTaskRelations.
func TestCreateTaskRequestRelations(t *testing.T) {
	rel := func(kind event.RelationKind, project, key string) event.CommandRequestRelation {
		return event.CommandRequestRelation{Kind: kind, Project: project, Key: key}
	}
	many := func(n int) []event.CommandRequestRelation {
		out := make([]event.CommandRequestRelation, n)
		for i := range out {
			out[i] = rel(event.RelationBlockedBy, "gordon", "k"+string(rune('a'+i)))
		}
		return out
	}
	cases := []struct {
		name string
		rels []event.CommandRequestRelation
		own  int
		want string // "" for valid
	}{
		{"each kind", []event.CommandRequestRelation{rel(event.RelationBlockedBy, "gordon", "a"),
			rel(event.RelationBlocking, "vigie", "a"), rel(event.RelationRelated, "gordon", "b")}, 0, ""},
		{"a parent", []event.CommandRequestRelation{rel(event.RelationParent, "gordon", "a")}, 0,
			`malformed delivery: request relation kind "parent": one of [related blocked_by blocking]`},
		{"a subtask", []event.CommandRequestRelation{rel(event.RelationSubtask, "gordon", "a")}, 0,
			`malformed delivery: request relation kind "subtask": one of [related blocked_by blocking]`},
		{"a bad project", []event.CommandRequestRelation{rel(event.RelationBlockedBy, "a/b", "a")}, 0,
			"malformed delivery: project must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		{"a bad key", []event.CommandRequestRelation{rel(event.RelationBlockedBy, "gordon", "a b")}, 0,
			"malformed delivery: idempotency key must be 1 to 128 characters of A-Z a-z 0-9 . _ : ~ -"},
		{"one create-task twice", []event.CommandRequestRelation{rel(event.RelationBlockedBy, "gordon", "a"),
			rel(event.RelationBlocking, "gordon", "a")}, 0, "malformed delivery: create-task gordon/a is related twice"},
		{"the most, with relations", many(event.MaxNewTaskRelations - 1), 1, ""},
		{"too many, with relations", many(event.MaxNewTaskRelations), 1,
			"malformed delivery: a new task takes at most 16 relations"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := &event.CommandNewTask{Title: "T", RequestRelations: c.rels}
			for i := range c.own {
				n.Relations = append(n.Relations, event.CommandRelation{Kind: event.RelationRelated, Other: int64(i + 1)})
			}
			err := event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon", NewTask: n}.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("Validate = %v, want valid", err)
			case c.want != "" && (err == nil || err.Error() != c.want || !errors.Is(err, event.ErrMalformed)):
				t.Fatalf("Validate = %v, want %q", err, c.want)
			}
		})
	}
}

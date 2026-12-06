package graph_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph"
)

func TestIDReadsStringsAndIntegers(t *testing.T) {
	for _, v := range []any{"42", json.Number("42"), 42, int64(42)} {
		var id graph.ID
		if err := id.UnmarshalGQL(v); err != nil || id != 42 {
			t.Errorf("UnmarshalGQL(%#v) = %d, %v; want 42", v, id, err)
		}
	}
}

func TestIDRefusesTheRest(t *testing.T) {
	for _, v := range []any{"", "4x", "0", "-1", json.Number("1.5"), 0, int64(-7), 4.0, true, nil} {
		var id graph.ID
		if err := id.UnmarshalGQL(v); !errors.Is(err, graph.ErrBadID) {
			t.Errorf("UnmarshalGQL(%#v) = %v, want ErrBadID", v, err)
		}
	}
}

func TestIDWritesAString(t *testing.T) {
	var gql bytes.Buffer
	graph.ID(9007199254740993).MarshalGQL(&gql)
	b, err := json.Marshal(struct{ ID graph.ID }{9007199254740993})
	if gql.String() != `"9007199254740993"` || err != nil || string(b) != `{"ID":"9007199254740993"}` {
		t.Fatalf("MarshalGQL %s, MarshalJSON %s (%v); want the id as a string", gql.String(), b, err)
	}
}

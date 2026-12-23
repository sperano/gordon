package webapi

import (
	"context"
	"os"
	"testing"

	"github.com/99designs/gqlgen/complexity"
	"github.com/vektah/gqlparser/v2"

	"github.com/sperano/gordon/internal/graph"
)

// tuiOperations is the terminal client's operations file, which its
// own tests keep equal to what it sends.
const tuiOperations = "../../tui/testdata/operations.graphql"

// TestTerminalClientOperationsFitTheSchema validates every operation the
// terminal client (tui/) sends against the schema and the complexity
// bound, so a schema change that breaks the client fails here.
func TestTerminalClientOperationsFitTheSchema(t *testing.T) {
	b, err := os.ReadFile(tuiOperations)
	if err != nil {
		t.Fatal(err)
	}
	schema := graph.NewExecutableSchema(graph.NewConfig(&graph.Resolver{}))
	doc, errs := gqlparser.LoadQuery(schema.Schema(), string(b))
	if errs != nil {
		t.Fatalf("operations do not fit the schema: %v", errs)
	}
	if len(doc.Operations) == 0 {
		t.Fatal("no operation read")
	}
	for _, op := range doc.Operations {
		got := complexity.Calculate(context.Background(), schema, op, map[string]any{})
		if got > MaxComplexity {
			t.Errorf("%s costs %d, past MaxComplexity %d", op.Name, got, MaxComplexity)
		}
	}
}

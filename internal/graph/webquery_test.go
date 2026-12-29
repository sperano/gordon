package graph_test

import (
	"testing"

	"github.com/vektah/gqlparser/v2"

	"github.com/sperano/gordon/internal/graph"
)

// threadModule is the web app's task page data module, relative to this
// package.
const threadModule = "../../web/src/lib/thread.ts"

// taskPageQueries are the queries the task page sends, by their constant
// in threadModule.
var taskPageQueries = []string{"TASK_QUERY", "SIDE_QUERY", "TRANSCRIPT_QUERY", "RUN_EVENTS_QUERY"}

// TestTaskPageQueriesValidate guards the task page: one field, argument or
// fragment of its queries that the schema lacks fails validation of the
// whole query, and every task page with it. The web tests mock the API,
// so only this test sees the query against the schema.
func TestTaskPageQueriesValidate(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.NewConfig(&graph.Resolver{})).Schema()
	r := newTSResolver()
	for _, name := range taskPageQueries {
		t.Run(name, func(t *testing.T) {
			query, err := r.resolve(threadModule, name)
			if err != nil {
				t.Fatal(err)
			}
			if _, errs := gqlparser.LoadQuery(schema, query); len(errs) > 0 {
				t.Errorf("%s does not validate: %v", name, errs)
			}
		})
	}
}

package graph_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph"
)

// threadSource is the web app's task page data module, whose SUMMARY
// field list the task and side queries select on Task.
const threadSource = "../../web/src/lib/thread.ts"

// summaryConst captures the SUMMARY constant's concatenated literals, up
// to the TASK_TAG_FIELDS that ends it.
var summaryConst = regexp.MustCompile(`(?s)const SUMMARY =(.*?)TASK_TAG_FIELDS;`)

// stringLiteral captures one single-quoted literal of SUMMARY.
var stringLiteral = regexp.MustCompile(`'([^']*)'`)

// TestTaskPageSummaryFieldsAreTaskFields guards the task page: one field
// of SUMMARY that Task lacks fails validation of the whole task query,
// and every task page with it.
func TestTaskPageSummaryFieldsAreTaskFields(t *testing.T) {
	src, err := os.ReadFile(threadSource)
	if err != nil {
		t.Fatal(err)
	}
	m := summaryConst.FindSubmatch(src)
	if m == nil {
		t.Fatalf("no SUMMARY constant in %s", threadSource)
	}
	var fields []string
	for _, lit := range stringLiteral.FindAllSubmatch(m[1], -1) {
		fields = append(fields, strings.Fields(string(lit[1]))...)
	}
	if len(fields) == 0 {
		t.Fatalf("SUMMARY in %s lists no field", threadSource)
	}
	task := graph.NewExecutableSchema(graph.NewConfig(&graph.Resolver{})).Schema().Types["Task"]
	if task == nil {
		t.Fatal("schema has no Task type")
	}
	for _, f := range fields {
		if task.Fields.ForName(f) == nil {
			t.Errorf("SUMMARY selects %q, which Task does not have", f)
		}
	}
}

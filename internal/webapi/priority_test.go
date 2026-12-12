package webapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestArchivedTaskEditIsTheCallersMistake: an edit of an archived task
// (here its priority) is shown as the refusal it is, nothing logged.
func TestArchivedTaskEditIsTheCallersMistake(t *testing.T) {
	var log bytes.Buffer
	archived := store.TaskView{ID: 1, Archived: true, Row: store.TaskRow{Status: store.StatusDone, Mode: store.ModeDo}}
	a := New(Config{Store: &graphtest.Store{Views: []store.TaskView{archived}}, Owner: owner, Routing: testRouting(),
		Log: slog.New(slog.NewTextHandler(&log, nil))})
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(`mutation { setPriority(id: 1, priority: LOW) { id } }`))
	want := `{"errors":[{"message":"` + graph.ErrDescriptionArchived.Error() + `","path":["setPriority"],"locations":[{"line":1,"column":12}]}],"data":null}`
	if got := strings.TrimSpace(rec.Body.String()); got != want || log.Len() != 0 {
		t.Fatalf("answer %q, log %q; want %q, nothing logged", got, log.String(), want)
	}
}

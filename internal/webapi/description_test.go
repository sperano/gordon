package webapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestLockedDescriptionIsTheCallersMistake: an edit of a started task's
// description is refused with its own message, nothing logged.
func TestLockedDescriptionIsTheCallersMistake(t *testing.T) {
	var log bytes.Buffer
	running := store.TaskView{ID: 1, Row: store.TaskRow{Status: store.StatusRunning, Mode: store.ModeDo}}
	s := &graphtest.Store{Views: []store.TaskView{running}}
	a := New(Config{Store: s, Owner: owner, Routing: testRouting(), Log: slog.New(slog.NewTextHandler(&log, nil))})
	rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner,
		query(`mutation { editDescription(id: 1, description: "x") { id } }`))
	want := `{"errors":[{"message":"` + graph.ErrDescriptionLocked.Error() +
		`","path":["editDescription"],"locations":[{"line":1,"column":12}]}],"data":null}`
	if got := rec.Body.String(); got != want || log.Len() != 0 {
		t.Errorf("answer %q, log %q; want %q, nothing logged", got, log.String(), want)
	}
}

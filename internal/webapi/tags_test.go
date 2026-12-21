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

// TestTagRefusalsAreTheCallersMistake: each refusal of a tag write is
// shown as it is, nothing logged.
func TestTagRefusalsAreTheCallersMistake(t *testing.T) {
	for _, c := range []struct {
		query string
		err   error
	}{
		{`mutation { setTags(id: 1, tags: ["a,b"]) { id } }`, store.ErrBadTag},
		{`mutation { setTags(id: 9, tags: ["web"]) { id } }`, graph.ErrNoTask},
		{`mutation { setTags(id: 2, tags: ["web"]) { id } }`, graph.ErrDescriptionArchived},
		{`mutation { updateTag(name: "web", newName: "a,b") { name } }`, store.ErrBadTag},
		{`mutation { setTags(id: 1, tags: ["a","b","c","d","e","f","g","h","i","j","k"]) { id } }`, store.ErrTooManyTags},
		{`mutation { updateTag(name: "web", newName: "web", color: "red") { name } }`, store.ErrBadTagColor},
		{`mutation { updateTag(name: "nope", newName: "x", color: "#000000") { name } }`, store.ErrNoTag},
		{`mutation { updateTag(name: "web", newName: "api", color: "#000000") { name } }`, store.ErrTagExists},
	} {
		var log bytes.Buffer
		task := store.TaskView{ID: 1, Row: store.TaskRow{Status: store.StatusBacklog, Mode: store.ModeDo}}
		archived := store.TaskView{ID: 2, Archived: true, Row: store.TaskRow{Status: store.StatusDone, Mode: store.ModeDo}}
		s := &graphtest.Store{Views: []store.TaskView{task, archived}, TagColors: map[string]string{"web": "#000001", "api": "#000002"}}
		a := New(Config{Store: s, Owner: owner, Routing: testRouting(), Log: slog.New(slog.NewTextHandler(&log, nil))})
		rec := serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query(c.query))
		if got := rec.Body.String(); !strings.Contains(got, `"message":"`+c.err.Error()+`"`) || log.Len() != 0 {
			t.Errorf("%s: answer %q, log %q; want %q, nothing logged", c.query, got, log.String(), c.err)
		}
	}
}

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/vikunjaimport"
	"github.com/sperano/gordon/internal/worker"
)

const importToken = "import-secret-token"

// importVikunja serves one routed project (10) with task 1 and, once
// second is set, task 2; it answers every list's later pages empty.
func importVikunja(t *testing.T, second *atomic.Bool) *httptest.Server {
	task := func(id int) string {
		return fmt.Sprintf(`{"id":%d,"project_id":10,"title":"T%d","description":"<p>d</p>","done":false,`+
			`"created":"2025-01-02T03:04:05Z"}`, id, id)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+importToken {
			t.Errorf("%s %s with authorization %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		first := r.URL.Query().Get("page") == "1" || r.URL.Query().Get("page") == ""
		switch {
		case r.URL.Path == "/projects" && first:
			fmt.Fprint(w, `[{"id":10,"title":"Alpha"}]`)
		case first && (r.URL.Path == "/projects/10/tasks" ||
			r.URL.Path == "/tasks" && strings.Contains(r.URL.Query().Get("filter"), "done = false")):
			if second.Load() {
				fmt.Fprint(w, "["+task(1)+","+task(2)+"]")
				return
			}
			fmt.Fprint(w, "["+task(1)+"]")
		case r.URL.Path == "/tasks/1/attachments" && first:
			fmt.Fprint(w, `[{"id":3,"task_id":1,"file":{"name":"f.bin","mime":"application/octet-stream","size":100},`+
				`"created":"2025-01-02T03:04:05Z"}]`)
		case r.URL.Path == "/tasks/1", r.URL.Path == "/tasks/2":
			fmt.Fprint(w, task(int(r.URL.Path[len(r.URL.Path)-1]-'0')))
		default:
			fmt.Fprint(w, "[]")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestImportVikunjaWritesThenVerifies: the command imports, verifies
// clean, and a verify after Vikunja gained a task fails with the
// difference; the token never reaches the report.
func TestImportVikunjaWritesThenVerifies(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var second atomic.Bool
	srv := importVikunja(t, &second)
	routing := profile.Defaults()
	proj := routing.Projects[0]
	proj.Name, proj.VikunjaID = "alpha", 10
	routing.Projects = []profile.Project{proj}
	cfg := config.Import{Common: config.Common{DatabaseURL: dbURL}, VikunjaURL: srv.URL,
		VikunjaTokenFile: writeFile(t, t.TempDir(), "token", importToken+"\n"), Routing: routing,
		UpstreamTimeout: time.Minute, Backoff: worker.Backoff{Base: time.Millisecond, Max: time.Millisecond},
		Flags: config.ImportFlags{Write: true, Verify: true, Unrouted: config.UnroutedReport, MaxAttachmentBytes: 1 << 20}}
	var out bytes.Buffer
	if err := ImportVikunja(context.Background(), cfg, discardLog(), &out); err != nil {
		t.Fatalf("write and verify: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "verify:") || !strings.HasSuffix(out.String(), "differences: 0\n") {
		t.Fatalf("report:\n%s", out.String())
	}
	second.Store(true)
	out.Reset()
	cfg.Flags.Write = false
	if err := ImportVikunja(context.Background(), cfg, discardLog(), &out); !errors.Is(err, ErrImportIncomplete) {
		t.Fatalf("verify with a task missing = %v, want ErrImportIncomplete\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "task 2: no task row") || strings.Contains(out.String(), importToken) {
		t.Fatalf("report:\n%s", out.String())
	}
}

// TestImportVikunjaVerifyFailsOnAttachmentsWithoutContent: a verify with
// an attachment recorded without content is non-zero and lists it,
// unless the owner accepts them.
func TestImportVikunjaVerifyFailsOnAttachmentsWithoutContent(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var second atomic.Bool
	srv := importVikunja(t, &second)
	routing := profile.Defaults()
	proj := routing.Projects[0]
	proj.Name, proj.VikunjaID = "alpha", 10
	routing.Projects = []profile.Project{proj}
	const smallCap = 10
	cfg := config.Import{Common: config.Common{DatabaseURL: dbURL}, VikunjaURL: srv.URL,
		VikunjaTokenFile: writeFile(t, t.TempDir(), "token", importToken+"\n"), Routing: routing,
		UpstreamTimeout: time.Minute, Backoff: worker.Backoff{Base: time.Millisecond, Max: time.Millisecond},
		Flags: config.ImportFlags{Write: true, Verify: true, Unrouted: config.UnroutedReport, MaxAttachmentBytes: smallCap}}
	var out bytes.Buffer
	err := ImportVikunja(context.Background(), cfg, discardLog(), &out)
	if !errors.Is(err, ErrImportIncomplete) || !strings.Contains(err.Error(), "--accept-missing-attachments") ||
		!strings.Contains(out.String(), "warning: without content: task 1: attachment 3, 100 bytes: too_large") {
		t.Fatalf("verify with an attachment too large = %v\n%s", err, out.String())
	}
	cfg.Flags.AcceptMissingAttachments = true
	out.Reset()
	if err := ImportVikunja(context.Background(), cfg, discardLog(), &out); err != nil {
		t.Fatalf("accepted: %v\n%s", err, out.String())
	}
}

// TestImportVikunjaUnarchive: --unarchive makes an archived task live
// and reads nothing from Vikunja; an unknown task fails.
func TestImportVikunjaUnarchive(t *testing.T) {
	s, dbURL := storetest.Open(t)
	it := store.ImportedTask{Row: store.TaskRow{VikunjaID: 7, Project: "alpha", Title: "T", Mode: store.ModeDo,
		Status: store.StatusDone}, Archived: true, ProjectID: 10, Snapshot: json.RawMessage(`{"id":7}`)}
	if _, err := s.ImportTask(context.Background(), it); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Vikunja read %s", r.URL)
	}))
	t.Cleanup(srv.Close)
	cfg := config.Import{Common: config.Common{DatabaseURL: dbURL}, VikunjaURL: srv.URL,
		VikunjaTokenFile: writeFile(t, t.TempDir(), "token", importToken+"\n"), Routing: profile.Defaults(),
		UpstreamTimeout: time.Minute, Flags: config.ImportFlags{Unarchive: []int64{7}, MaxAttachmentBytes: 1}}
	var out bytes.Buffer
	if err := ImportVikunja(context.Background(), cfg, discardLog(), &out); err != nil || out.String() != "task 7 unarchived\n" {
		t.Fatalf("unarchive = %v, %q", err, out.String())
	}
	if s.Ledger(context.Background()).TaskArchived(7) {
		t.Fatal("task 7 still archived")
	}
	cfg.Flags.Unarchive = []int64{8}
	if err := ImportVikunja(context.Background(), cfg, discardLog(), &out); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unarchive of no task = %v", err)
	}
}

// TestVerifyWarningsRefuseHeldTasks: a verify with tasks left live
// because at work fails naming --accept-held, which accepts them.
func TestVerifyWarningsRefuseHeldTasks(t *testing.T) {
	rep := vikunjaimport.Report{Projects: []*vikunjaimport.ProjectReport{
		{Name: "alpha", Held: []string{"task 4: an open PR"}}}}
	err := verifyWarnings(rep, config.ImportFlags{})
	want := "vikunja import incomplete: 1 tasks left unarchived because at work (--accept-held accepts them)"
	if !errors.Is(err, ErrImportIncomplete) || err.Error() != want {
		t.Fatalf("held = %v, want %s", err, want)
	}
	if err := verifyWarnings(rep, config.ImportFlags{AcceptHeld: true}); err != nil {
		t.Fatalf("accepted held = %v", err)
	}
}

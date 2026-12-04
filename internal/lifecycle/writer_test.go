package lifecycle

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/worker"
)

func TestWriterTokenFileIsReReadEachRequestForRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	w := &Writer{BaseURL: srv.URL, TokenFile: path, HTTP: srv.Client()}
	if _, _, err := w.LabelID(ctx, "x"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	if err := os.WriteFile(path, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.LabelID(ctx, "x"); err != nil {
		t.Fatalf("second read: %v", err)
	}
	if want := []string{"Bearer old", "Bearer new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("authorization headers %v, want %v (a rotated Secret must apply without a restart)", got, want)
	}
}

func TestWriterTokenFileEmptyIsAPlainRetryableError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	w := &Writer{BaseURL: srv.URL, TokenFile: path, HTTP: srv.Client()}
	_, _, err := w.LabelID(ctx, "x")
	if err == nil || worker.IsPermanent(err) || worker.IsAmbiguous(err) {
		t.Fatalf("whitespace-only token file = %v, want a plain error", err)
	}
	if requests != 0 {
		t.Fatalf("whitespace-only token file sent %d requests, want 0 (no request was ever sent)", requests)
	}
}

func TestWriterTokenFileUnreadableIsAPlainRetryableError(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	w := &Writer{BaseURL: srv.URL, TokenFile: filepath.Join(t.TempDir(), "missing"), HTTP: srv.Client()}
	_, _, err := w.LabelID(ctx, "x")
	if err == nil || worker.IsPermanent(err) || worker.IsAmbiguous(err) {
		t.Fatalf("missing token file = %v, want a plain error", err)
	}
	if requests != 0 {
		t.Fatalf("missing token file sent %d requests, want 0 (no request was ever sent)", requests)
	}
}

func TestWriterTaskDecodesVikunjaRelatedTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotPath, gotExpand string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotExpand = r.URL.Path, r.URL.Query().Get("expand")
		fmt.Fprint(w, `{"id":7,"index":3,"done":false,"related_tasks":{"blocked":[
			{"id":41,"title":"Schema first","index":12,"done":false,"project_id":2},
			{"id":42,"title":"Grants","index":13,"done":true}]}}`)
	}))
	defer srv.Close()
	w := &Writer{BaseURL: srv.URL, TokenFile: path, HTTP: srv.Client()}
	task, err := w.Task(ctx, 7)
	if err != nil {
		t.Fatalf("Task: %v", err)
	}
	if gotPath != "/tasks/7" || gotExpand != "buckets" {
		t.Fatalf("request %q expand=%q, want /tasks/7 expand=buckets", gotPath, gotExpand)
	}
	want := map[string][]Related{"blocked": {
		{ID: 41, Title: "Schema first", Index: 12, Done: false},
		{ID: 42, Title: "Grants", Index: 13, Done: true},
	}}
	if !reflect.DeepEqual(task.RelatedTasks, want) {
		t.Fatalf("related tasks %+v, want %+v", task.RelatedTasks, want)
	}
}

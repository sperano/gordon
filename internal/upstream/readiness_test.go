package upstream

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGitHubPullRequestCreatedAt(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"number":7,"state":"open","created_at":"2026-11-22T10:00:00Z"}`)
	})
	pr, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 7, false)
	if err != nil || !pr.CreatedAt.Equal(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("CreatedAt = %v, %v", pr.CreatedAt, err)
	}
}

// TestGitHubPullRequestBody: a fresh read carries the body the major
// tasks parse.
func TestGitHubPullRequestBody(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"number":7,"state":"open","body":"| Package | Change |\n"}`)
	})
	pr, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 7, false)
	if err != nil || pr.Body != "| Package | Change |\n" {
		t.Errorf("Body = %q, %v", pr.Body, err)
	}
}

func TestVikunjaTaskLabelCreators(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":42,"labels":[{"title":"auto-merge","created_by":{"username":"eric"}},
			{"title":"auto-merge","created_by":{"username":"mallory"}},{"title":"in progress","created_by":null},
			{"title":"pr open"}]}`)
	})
	it, err := Vikunja{c}.ImportTask(ctx, 42)
	got := it.Task
	want := map[string][]string{"auto-merge": {"eric", "mallory"}}
	if err != nil || !reflect.DeepEqual(got.LabelCreators, want) ||
		!slices.Equal(got.Labels, []string{"auto-merge", "auto-merge", "in progress", "pr open"}) {
		t.Fatalf("Task = %+v, %v", got, err)
	}
	if !got.LabelBy("auto-merge", "eric") || got.LabelBy("in progress", "eric") || got.LabelBy("auto-merge", "") {
		t.Error("LabelBy")
	}
}

// A token without tasks_attachments.read_all is refused only on the
// attachments route; the error names that route so the missing
// permission shows in the worker's retry log.
func TestRefusedReadNamesItsRoute(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tasks/42/attachments" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"id":42}`)
	})
	if _, err := (Vikunja{c}).ImportTask(ctx, 42); err != nil {
		t.Fatalf("ImportTask = %v, want the task route allowed", err)
	}
	_, err := Vikunja{c}.Attachments(ctx, 42)
	var e *Error
	if !errors.As(err, &e) || e.Class != Unauthorized || e.Status != http.StatusUnauthorized ||
		e.Path != "/tasks/42/attachments" {
		t.Fatalf("Attachments = %#v, want unauthorized on /tasks/42/attachments", err)
	}
	if want := "vikunja: unauthorized (HTTP 401) on GET /tasks/42/attachments"; err.Error() != want {
		t.Fatalf("message %q, want %q", err.Error(), want)
	}
}

// A read that fails before any response (here its token file) still names
// the route it was for; one refused before a request is built names none.
func TestFailedReadPathBeforeAnyResponse(t *testing.T) {
	c := &Client{Provider: ProviderVikunja, BaseURL: "http://127.0.0.1:1",
		TokenFile: filepath.Join(t.TempDir(), "missing"), HTTP: http.DefaultClient}
	_, err := Vikunja{c}.ImportTask(ctx, 7)
	var e *Error
	if !errors.As(err, &e) || e.Class != Unavailable || e.Status != 0 || e.Path != "/tasks/7" ||
		!strings.HasPrefix(err.Error(), "vikunja: unavailable on GET /tasks/7: token: ") {
		t.Fatalf("missing token file = %v, want unavailable on GET /tasks/7", err)
	}
	_, err = Vikunja{c}.ImportTask(ctx, 0)
	if !errors.As(err, &e) || e.Path != "" || err.Error() != "vikunja: invalid: task id 0" {
		t.Fatalf("ImportTask(0) = %v, want an invalid read naming no route", err)
	}
}

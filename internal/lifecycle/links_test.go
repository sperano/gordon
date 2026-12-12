package lifecycle

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// TestTaskPage: the page is the web base (a trailing slash dropped) and
// the task's Gordon id; no base or no task is no link without a read, no
// row is no link after one read, without an error; a failed read is
// returned. MayLink is false exactly when no read is made.
func TestTaskPage(t *testing.T) {
	readErr := errors.New("db down")
	cases := map[string]struct {
		web     string
		task    int64
		readErr error
		want    string
		reads   int
	}{
		"linked":        {"https://gordon.example/", 5, nil, "https://gordon.example/tasks/1005", 1},
		"no base":       {"", 5, nil, "", 0},
		"no task":       {"https://gordon.example", 0, nil, "", 0},
		"no row":        {"https://gordon.example", 6, nil, "", 1},
		"failed lookup": {"https://gordon.example", 5, readErr, "", 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rows := &fakeRows{status: map[int64]store.TaskStatus{5: store.StatusRunning}, err: c.readErr}
			l := Links{Web: c.web, Tasks: rows}
			if may := l.MayLink(c.task); may != (c.reads == 1) {
				t.Errorf("MayLink = %t", may)
			}
			got, err := l.TaskPage(ctx, c.task)
			if !errors.Is(err, c.readErr) || got != c.want || rows.reads != c.reads {
				t.Fatalf("TaskPage = %q, %v after %d reads; want %q, %v after %d", got, err, rows.reads,
					c.want, c.readErr, c.reads)
			}
		})
	}
}

// TestRefPage: a Gordon ref links its own id without a read; a Vikunja
// ref links as TaskPage, reading its row; no base or the zero ref is no
// link.
func TestRefPage(t *testing.T) {
	cases := map[string]struct {
		web   string
		ref   run.TaskRef
		want  string
		reads int
	}{
		"Gordon id":      {"https://gordon.example/", run.GordonRef(900), "https://gordon.example/tasks/900", 0},
		"Vikunja id":     {"https://gordon.example", run.VikunjaRef(5), "https://gordon.example/tasks/1005", 1},
		"no base":        {"", run.GordonRef(900), "", 0},
		"no task":        {"https://gordon.example", run.TaskRef{}, "", 0},
		"Gordon id 0":    {"https://gordon.example", run.GordonRef(0), "", 0},
		"no Vikunja row": {"https://gordon.example", run.VikunjaRef(6), "", 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rows := &fakeRows{status: map[int64]store.TaskStatus{5: store.StatusRunning}}
			l := Links{Web: c.web, Tasks: rows}
			if may := l.MayLinkRef(c.ref); may != (c.want != "" || c.reads == 1) {
				t.Errorf("MayLinkRef = %t", may)
			}
			got, err := l.RefPage(ctx, c.ref)
			if err != nil || got != c.want || rows.reads != c.reads {
				t.Fatalf("RefPage = %q, %v after %d reads; want %q after %d", got, err, rows.reads, c.want, c.reads)
			}
		})
	}
}

// TestNoticeBase: with a web base (a trailing slash dropped) a notice
// links its tasks under Gordon's Vikunja pages; without one, under the
// fallback.
func TestNoticeBase(t *testing.T) {
	cases := map[string]struct{ web, want string }{
		"base":    {"https://gordon.example/", "https://gordon.example/vikunja"},
		"no base": {"", "https://vikunja.example"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := (Links{Web: c.web}).NoticeBase("https://vikunja.example"); got != c.want {
				t.Fatalf("NoticeBase = %q, want %q", got, c.want)
			}
		})
	}
}

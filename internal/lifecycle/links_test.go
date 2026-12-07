package lifecycle

import (
	"errors"
	"testing"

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

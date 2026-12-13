package buildintake_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildqueue/buildqueuetest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// t0 is the tests' clock, in whole seconds (Postgres keeps microseconds).
var t0 = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// testCatalog: "app" pushes main and dev and coalesces, "plain" pushes
// main without coalescing, "tool" is built on request only.
const testCatalog = `{
  "app": {"repository": "sperano/app", "environment": "prod", "branches": ["main", "dev"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main", "dev"], "coalesce": true}},
  "plain": {"repository": "sperano/plain", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}},
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

func catalog(t *testing.T) *buildcatalog.Catalog {
	t.Helper()
	c, err := buildcatalog.Load([]byte(testCatalog))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// scheduler is a real scheduler over a database of its own (skipped
// without the PostgreSQL suite: scripts/test-postgres.sh).
func scheduler(t *testing.T) (*buildqueue.Scheduler, *store.Store) {
	t.Helper()
	db, _ := storetest.Open(t)
	return buildqueue.New(buildqueue.PG{Store: db}, &buildqueuetest.Runner{}, buildqueuetest.NewHeads(), catalog(t),
		buildqueuetest.NewClock(t0)), db
}

// heads is a branch-head reader: the head of each repository and
// branch, or err for one listed in fail.
type heads struct {
	sha  map[string]string
	fail map[string]error
	read []string
}

func (h *heads) BranchHead(_ context.Context, repository, branch string) (string, error) {
	key := repository + " " + branch
	h.read = append(h.read, key)
	if err := h.fail[key]; err != nil {
		return "", err
	}
	sha, ok := h.sha[key]
	if !ok {
		return "", fmt.Errorf("no branch %s", key)
	}
	return sha, nil
}

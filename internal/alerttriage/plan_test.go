package alerttriage

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

var now = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

const (
	crash = "alert/KubePodCrashLooping/kelos-agents/web"
	down  = "alert/HostDown/-/macmini0:9100"
	disk  = "alert/NodeDiskFull/-/macmini1"
)

func settings() Settings {
	return Settings{Project: "hollingsworth", Variant: "claude-opus", Effort: "high", Debounce: 5 * time.Minute,
		Cooldown: 6 * time.Hour, RunsPerDay: 12, CausesPerRun: 25}
}

func snapshot(pending ...store.AlertCause) store.AlertSnapshot {
	return store.AlertSnapshot{Now: now, Pending: pending, Open: map[string]int64{}, Closed: map[string]bool{}}
}

// firing is a cause with n new firings, the last at.
func firing(key string, n int, at time.Time) store.AlertCause {
	return store.AlertCause{Key: key, FireCount: n, FiredPending: n, LastFiredAt: at}
}

func queuedAt(key string, at time.Time) store.AlertCause {
	return store.AlertCause{Key: key, FireCount: 1, QueuedAt: at}
}

func TestANewCauseIsQueuedThenBatchedAfterTheDebounce(t *testing.T) {
	p := Plan(settings(), snapshot(firing(crash, 1, now.Add(-time.Minute))))
	if !slices.Equal(p.Queue, []string{crash}) || !slices.Equal(p.Handled, []string{crash}) || p.Batch != nil ||
		len(p.Notices) != 0 {
		t.Fatalf("first pass %+v, want the cause queued and no batch yet", p)
	}
	snap := snapshot()
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-4*time.Minute))}
	if p := Plan(settings(), snap); p.Batch != nil {
		t.Fatalf("batch %+v within the debounce", p.Batch)
	}
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-5*time.Minute))}
	p = Plan(settings(), snap)
	if p.Batch == nil || !slices.Equal(p.Batch.Causes, []string{crash}) {
		t.Fatalf("batch %+v, want the cause once the debounce passed", p.Batch)
	}
}

func TestOneBatchTakesEveryNewCauseOldestFirst(t *testing.T) {
	snap := snapshot(firing(disk, 1, now))
	snap.Queued = []store.AlertCause{queuedAt(down, now.Add(-6*time.Minute)), queuedAt(crash, now.Add(-6*time.Minute))}
	p := Plan(settings(), snap)
	// Queued together: by key.
	if p.Batch == nil || !slices.Equal(p.Batch.Causes, []string{down, crash, disk}) {
		t.Fatalf("batch %+v, want the three causes in one batch, the oldest first", p.Batch)
	}
	task := p.Batch.Task
	if task.Project != "hollingsworth" || task.Mode != store.ModeDiscuss || task.Agent != "claude-opus" ||
		task.Effort != "high" || task.Title != "Alert triage: HostDown, KubePodCrashLooping, NodeDiskFull" {
		t.Errorf("task %+v", task)
	}
	for _, c := range []string{crash, down, disk} {
		if !strings.Contains(*task.Description, "- `"+c+"`") {
			t.Errorf("description %q lacks %s", *task.Description, c)
		}
	}
}

func TestABatchTakesAtMostItsCausesTheRestWait(t *testing.T) {
	s := settings()
	s.CausesPerRun = 2
	snap := snapshot()
	snap.Queued = []store.AlertCause{queuedAt(disk, now.Add(-7*time.Minute)), queuedAt(crash, now.Add(-6*time.Minute)),
		queuedAt(down, now.Add(-time.Minute))}
	p := Plan(s, snap)
	if p.Batch == nil || !slices.Equal(p.Batch.Causes, []string{disk, crash}) {
		t.Fatalf("batch %+v, want the two oldest", p.Batch)
	}
}

func TestARepeatWithAnOpenTaskCommentsAndStartsNoRun(t *testing.T) {
	snap := snapshot(firing(crash, 3, now.Add(-time.Minute)))
	snap.Open[crash] = 77
	p := Plan(settings(), snap)
	if len(p.Queue) != 0 || p.Batch != nil || len(p.Notices) != 1 {
		t.Fatalf("plan %+v, want one comment and no run", p)
	}
	n := p.Notices[0]
	if n.Task != 77 || n.Kind != notice.AlertFired || n.Key != "gordon/alert-fired/"+crash+"/3" ||
		n.Body != notice.AlertFiredText(crash, now.Add(-time.Minute), 3) {
		t.Errorf("notice %+v", n)
	}
}

func TestARegressionIsQueued(t *testing.T) {
	c := firing(crash, 4, now)
	c.DispatchedAt = now.Add(-7 * time.Hour)
	snap := snapshot(c)
	snap.Closed[crash] = true
	if p := Plan(settings(), snap); !slices.Equal(p.Queue, []string{crash}) || len(p.Notices) != 0 {
		t.Fatalf("plan %+v, want a closed cause's new firing queued", p)
	}
}

func TestTheCooldownHoldsARefiringCause(t *testing.T) {
	c := firing(crash, 2, now)
	c.DispatchedAt = now.Add(-6*time.Hour + time.Minute)
	p := Plan(settings(), snapshot(c))
	if len(p.Queue) != 0 || p.Skipped[crash] != SkipCooldown || !slices.Equal(p.Handled, []string{crash}) {
		t.Fatalf("plan %+v, want the cause held in its cooldown", p)
	}
	c.DispatchedAt = now.Add(-6 * time.Hour)
	if p := Plan(settings(), snapshot(c)); !slices.Equal(p.Queue, []string{crash}) {
		t.Fatalf("plan %+v, want the cause queued once its cooldown ended", p)
	}
}

func TestAQueuedCauseFiringAgainStaysQueued(t *testing.T) {
	c := firing(crash, 2, now)
	c.QueuedAt = now.Add(-time.Minute)
	snap := snapshot(c)
	snap.Queued = []store.AlertCause{c}
	p := Plan(settings(), snap)
	if len(p.Queue) != 0 || p.Skipped[crash] != SkipQueued || p.Batch != nil {
		t.Fatalf("plan %+v", p)
	}
}

func TestAResolveWithAnOpenTaskComments(t *testing.T) {
	c := store.AlertCause{Key: crash, FireCount: 1, LastFiredAt: now.Add(-time.Hour), ResolvedPending: true,
		LastResolvedAt: now.Add(-time.Minute)}
	snap := snapshot(c)
	snap.Open[crash] = 77
	p := Plan(settings(), snap)
	if len(p.Notices) != 1 || p.Batch != nil || len(p.Queue) != 0 {
		t.Fatalf("plan %+v, want one comment", p)
	}
	n := p.Notices[0]
	if n.Task != 77 || n.Kind != notice.AlertResolved ||
		n.Key != "gordon/alert-resolved/"+crash+"/"+strconv.FormatInt(now.Add(-time.Minute).Unix(), 10) ||
		n.Body != notice.AlertResolvedText(crash, now.Add(-time.Minute)) {
		t.Errorf("notice %+v", n)
	}
}

func TestANeverSeenAlertFiringAndResolvingWithinTheDebounceIsOnlyLogged(t *testing.T) {
	// Fired and resolved before the pass saw it: never queued.
	c := firing(crash, 1, now.Add(-2*time.Minute))
	c.ResolvedPending, c.LastResolvedAt = true, now.Add(-time.Minute)
	p := Plan(settings(), snapshot(c))
	if len(p.Queue) != 0 || len(p.Unqueue) != 0 || p.Batch != nil || p.Skipped[crash] != SkipShortLived {
		t.Fatalf("plan %+v, want nothing queued, the cause only logged", p)
	}
	// Queued by an earlier pass, resolved within the debounce.
	q := store.AlertCause{Key: crash, FireCount: 1, LastFiredAt: now.Add(-3 * time.Minute), QueuedAt: now.Add(-3 * time.Minute),
		ResolvedPending: true, LastResolvedAt: now.Add(-time.Minute)}
	snap := snapshot(q)
	snap.Queued = []store.AlertCause{q}
	p = Plan(settings(), snap)
	if !slices.Equal(p.Unqueue, []string{crash}) || p.Batch != nil || p.Skipped[crash] != SkipShortLived {
		t.Fatalf("plan %+v, want the cause taken off the queue", p)
	}
}

func TestAResolvedCauseTriagedBeforeStaysQueued(t *testing.T) {
	q := store.AlertCause{Key: crash, FireCount: 2, LastFiredAt: now.Add(-3 * time.Minute), QueuedAt: now.Add(-3 * time.Minute),
		ResolvedPending: true, LastResolvedAt: now.Add(-time.Minute), DispatchedAt: now.Add(-24 * time.Hour)}
	snap := snapshot(q)
	snap.Queued = []store.AlertCause{q}
	if p := Plan(settings(), snap); len(p.Unqueue) != 0 {
		t.Fatalf("plan %+v, want a cause triaged before kept queued", p)
	}
}

func TestAResolveAfterTheDebounceKeepsTheCauseQueued(t *testing.T) {
	q := store.AlertCause{Key: crash, FireCount: 1, LastFiredAt: now.Add(-time.Hour), QueuedAt: now.Add(-time.Hour),
		ResolvedPending: true, LastResolvedAt: now.Add(-time.Minute)}
	snap := snapshot(q)
	snap.Queued = []store.AlertCause{q}
	snap.RunsToday = 12
	p := Plan(settings(), snap)
	if len(p.Unqueue) != 0 || !p.Deferred {
		t.Fatalf("plan %+v, want the cause waiting at the limit kept", p)
	}
}

func TestAResolveWithoutAnOpenTaskIsOnlyLogged(t *testing.T) {
	c := store.AlertCause{Key: crash, FireCount: 1, LastFiredAt: now.Add(-time.Hour), ResolvedPending: true,
		LastResolvedAt: now, DispatchedAt: now.Add(-time.Hour)}
	p := Plan(settings(), snapshot(c))
	if len(p.Notices) != 0 || len(p.Queue) != 0 || p.Skipped[crash] != SkipNoOpenTask ||
		!slices.Equal(p.Handled, []string{crash}) {
		t.Fatalf("plan %+v", p)
	}
}

func TestTheLimitQueuesRatherThanDrops(t *testing.T) {
	snap := snapshot(firing(disk, 1, now))
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-10*time.Minute)), queuedAt(down, now.Add(-9*time.Minute))}
	snap.RunsToday, snap.LastBatch, snap.LastBatchTask = 12, 40, 880
	p := Plan(settings(), snap)
	if p.Batch != nil || !p.Deferred || len(p.Unqueue) != 0 || !slices.Equal(p.Queue, []string{disk}) {
		t.Fatalf("plan %+v, want no batch, nothing dropped and the new cause queued", p)
	}
	if len(p.Notices) != 1 {
		t.Fatalf("notices %+v, want one", p.Notices)
	}
	n := p.Notices[0]
	if n.Task != 880 || n.Kind != notice.AlertLimit || n.Key != "gordon/alert-limit/40" ||
		n.Body != notice.AlertLimitText(12, 3) {
		t.Errorf("notice %+v", n)
	}
	// Room again: the waiting causes go first.
	snap = snapshot()
	snap.Queued = []store.AlertCause{queuedAt(crash, now.Add(-10*time.Minute)), queuedAt(down, now.Add(-9*time.Minute)),
		queuedAt(disk, now)}
	snap.RunsToday = 11
	p = Plan(settings(), snap)
	if p.Batch == nil || !slices.Equal(p.Batch.Causes, []string{crash, down, disk}) || p.Deferred {
		t.Fatalf("plan %+v, want every waiting cause in the next batch, oldest first", p)
	}
}

func TestBatchTaskTitleNamesAtMostThreeAlerts(t *testing.T) {
	causes := []string{crash, "alert/KubePodCrashLooping/ns/other", down, disk, "alert/Watchdog/-/-"}
	if got := BatchTask(settings(), causes).Title; got != "Alert triage: KubePodCrashLooping, HostDown, NodeDiskFull (+1 more)" {
		t.Errorf("title %q", got)
	}
}

// TestAQueuedCauseRefiredOrTriagedBeforeIsNotShortLived: a resolve
// within the debounce drops a queued cause only while it is still
// resolved and never triaged; a firing after the resolve, or a closed
// triage task of the cause, keeps it queued.
func TestAQueuedCauseRefiredOrTriagedBeforeIsNotShortLived(t *testing.T) {
	base := store.AlertCause{Key: crash, FireCount: 2, QueuedAt: now.Add(-3 * time.Minute),
		ResolvedPending: true, LastResolvedAt: now.Add(-2 * time.Minute), LastFiredAt: now.Add(-3 * time.Minute)}
	refired := base
	refired.LastFiredAt = now.Add(-time.Minute)
	cases := map[string]struct {
		cause  store.AlertCause
		closed bool
	}{
		"fired after the resolve":  {refired, false},
		"a closed triage task too": {base, true},
	}
	for name, c := range cases {
		snap := snapshot(c.cause)
		snap.Queued = []store.AlertCause{c.cause}
		snap.Closed[crash] = c.closed
		p := Plan(settings(), snap)
		if len(p.Unqueue) != 0 || len(p.Queue) != 0 || p.Batch != nil {
			t.Errorf("%s: plan %+v, want the cause kept queued", name, p)
		}
		if reason, ok := p.Skipped[crash]; ok {
			t.Errorf("%s: skipped as %q, want not skipped", name, reason)
		}
	}
}

// Package alerttriage turns Alertmanager's alerts into cluster-triage
// runs. The worker records each sanitized alert under its cause key with
// the notification's decision (internal/route, internal/store); the
// alert pass here, one of the reconciler's passes, then decides from the
// causes' pending events and their triage tasks (the cluster-triage
// tasks whose description holds the key):
//
//   - a cause that fires again while it has an open triage task gets a
//     model-free comment on that task, and no run;
//   - a new cause, or one whose triage tasks are all closed (a
//     regression), is queued, unless a batch took it within the cooldown;
//   - a resolved cause with an open triage task gets a model-free
//     comment; the task stays open for the owner to close. A cause never
//     triaged that fires and resolves while still queued within the
//     debounce is dropped from the queue, and only logged;
//   - once the oldest queued cause has waited the debounce, the queued
//     causes (oldest first, at most a batch's worth) become one batch: a
//     Gordon task in the configured project and the synthetic delivery
//     whose decision dispatches its triage run, read-only;
//   - at the rolling day's run limit nothing is dropped: the causes stay
//     queued, and one notice (on the newest batch's task) says how many
//     wait. They go first once there is room.
//
// Planning is pure (Plan); the store reads the snapshot and makes the
// writes in one transaction under the alert lock (store.AlertPass).
package alerttriage

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// Settings are the alert triage's, from the routing file.
type Settings struct {
	Project, Variant, Effort string
	// Web is the web app's base URL the batch summaries link tasks to,
	// "" for no links.
	Web string
	// NoAgentLabel is the policy's no-agent label: a batch task carrying
	// it is the owner's, never closed by Gordon.
	NoAgentLabel             string
	Debounce, Cooldown       time.Duration
	RunsPerDay, CausesPerRun int
}

// SettingsOf are the settings of the routing file's alert triage.
func SettingsOf(a profile.AlertTriage) Settings {
	return Settings{Project: a.Project, Variant: a.Variant, Effort: a.Effort, Debounce: a.Debounce(),
		Cooldown: a.Cooldown(), RunsPerDay: a.RunsPerDay(), CausesPerRun: a.CausesPerRun()}
}

// Notice key prefixes: each notice is recorded once per key.
const (
	firedKeyPrefix    = "gordon/alert-fired/"
	resolvedKeyPrefix = "gordon/alert-resolved/"
	limitKeyPrefix    = "gordon/alert-limit/"
)

// Skip reasons a plan logs for a cause it neither comments on nor
// queues.
const (
	SkipCooldown   = "cooldown"
	SkipQueued     = "already-queued"
	SkipShortLived = "fired-and-resolved-within-debounce"
	SkipNoOpenTask = "resolved-without-open-task"
)

// Planned is a plan with what it decided not to do, for the log.
type Planned struct {
	store.AlertPlan
	// Skipped maps each cause the plan only logs to why.
	Skipped map[string]string
	// Deferred is set when due causes wait at the run limit.
	Deferred bool
}

// Plan decides one alert pass from its snapshot.
func Plan(s Settings, snap store.AlertSnapshot) Planned {
	p := Planned{Skipped: map[string]string{}}
	queued := slices.Clone(snap.Queued)
	for _, c := range snap.Pending {
		p.Handled = append(p.Handled, c.Key)
		if c.FiredPending > 0 {
			queued = p.fired(s, snap, c, queued)
		}
		if c.ResolvedPending {
			queued = p.resolved(s, snap, c, queued)
		}
	}
	p.batch(s, snap, queued)
	p.settle(s, snap.Batches)
	return p
}

// fired handles a cause's new firings.
func (p *Planned) fired(s Settings, snap store.AlertSnapshot, c store.AlertCause, queued []store.AlertCause) []store.AlertCause {
	open := snap.Open[c.Key]
	switch {
	case open != 0:
		p.Notices = append(p.Notices, store.AlertNotice{Task: open, Kind: notice.AlertFired,
			Key:  fmt.Sprintf("%s%s/%d", firedKeyPrefix, c.Key, c.FireCount),
			Body: notice.AlertFiredText(c.Key, c.LastFiredAt, c.FireCount)})
	case c.Queued():
		p.Skipped[c.Key] = SkipQueued
	case !c.DispatchedAt.IsZero() && snap.Now.Sub(c.DispatchedAt) < s.Cooldown:
		p.Skipped[c.Key] = SkipCooldown
	default:
		p.Queue = append(p.Queue, c.Key)
		c.QueuedAt = snap.Now
		queued = append(queued, c)
	}
	return queued
}

// resolved handles a cause's resolution.
func (p *Planned) resolved(s Settings, snap store.AlertSnapshot, c store.AlertCause, queued []store.AlertCause) []store.AlertCause {
	if open := snap.Open[c.Key]; open != 0 {
		p.Notices = append(p.Notices, store.AlertNotice{Task: open, Kind: notice.AlertResolved,
			Key:  fmt.Sprintf("%s%s/%d", resolvedKeyPrefix, c.Key, c.LastResolvedAt.Unix()),
			Body: notice.AlertResolvedText(c.Key, c.LastResolvedAt)})
		return queued
	}
	i := slices.IndexFunc(queued, func(q store.AlertCause) bool { return q.Key == c.Key })
	stillResolved := !c.LastResolvedAt.Before(c.LastFiredAt)
	if i >= 0 && stillResolved && c.DispatchedAt.IsZero() && !snap.Closed[c.Key] &&
		snap.Now.Sub(queued[i].QueuedAt) < s.Debounce {
		p.Skipped[c.Key] = SkipShortLived
		if q := slices.Index(p.Queue, c.Key); q >= 0 {
			p.Queue = slices.Delete(p.Queue, q, q+1)
		} else {
			p.Unqueue = append(p.Unqueue, c.Key)
		}
		return slices.Delete(queued, i, i+1)
	}
	if _, skipped := p.Skipped[c.Key]; !skipped && i < 0 {
		p.Skipped[c.Key] = SkipNoOpenTask
	}
	return queued
}

// batch makes the batch once the oldest queued cause waited the
// debounce, or defers at the run limit with one notice per limit
// episode (keyed by the newest batch, which the next batch ends).
func (p *Planned) batch(s Settings, snap store.AlertSnapshot, queued []store.AlertCause) {
	slices.SortStableFunc(queued, func(a, b store.AlertCause) int {
		if c := a.QueuedAt.Compare(b.QueuedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	if len(queued) == 0 || snap.Now.Sub(queued[0].QueuedAt) < s.Debounce {
		return
	}
	if snap.RunsToday >= s.RunsPerDay {
		p.Deferred = true
		if snap.LastBatchTask != 0 {
			p.Notices = append(p.Notices, store.AlertNotice{Task: snap.LastBatchTask, Kind: notice.AlertLimit,
				Key:  fmt.Sprintf("%s%d", limitKeyPrefix, snap.LastBatch),
				Body: notice.AlertLimitText(snap.RunsToday, len(queued))})
		}
		return
	}
	n := min(len(queued), s.CausesPerRun)
	causes := make([]string, n)
	for i, c := range queued[:n] {
		causes[i] = c.Key
	}
	p.Batch = &store.AlertBatchPlan{Causes: causes, Task: BatchTask(s, causes)}
}

// maxTitleNames bounds the alertnames a batch task's title lists.
const maxTitleNames = 3

// BatchTask is a batch's task: in the alert triage's project, for its
// variant and effort, in do mode (a do on it is its start), titled after
// the batch's alertnames, its Markdown description listing the cause
// keys.
func BatchTask(s Settings, causes []string) store.TaskRow {
	var names []string
	for _, c := range causes {
		name, _, _ := strings.Cut(strings.TrimPrefix(c, "alert/"), "/")
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	title := "Alert triage: " + strings.Join(names[:min(len(names), maxTitleNames)], ", ")
	if more := len(names) - maxTitleNames; more > 0 {
		title += fmt.Sprintf(" (+%d more)", more)
	}
	description := "Gordon's cluster triage of these Alertmanager alert causes " +
		"(`alert/<alertname>/<namespace>/<workload, instance, job or node>`):\n\n" + dispatch.AlertLines(causes) +
		"\n\nThe run files a `cluster-triage` task per cause it finds, the cause key in its description. " +
		"Repeats and resolutions of a cause with an open triage task are commented on that task; " +
		"they start no run. Gordon relates this task to each triage task the run files (or finds open) " +
		"for a cause, sums the run up here once it ends, and closes this task once every related task is closed, " +
		"never while this task carries the no-agent label."
	return store.TaskRow{Project: s.Project, Title: title, Mode: store.ModeDo, Agent: s.Variant, Effort: s.Effort,
		Description: &description}
}

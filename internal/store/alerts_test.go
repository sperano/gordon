package store_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/alerttriage"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	crashCause  = "alert/KubePodCrashLooping/kelos-agents/web"
	alertAuthor = "gordon"
)

var alertNow = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func alertSettings() alerttriage.Settings {
	return alerttriage.Settings{Project: "hollingsworth", Variant: "claude-opus", Debounce: 5 * time.Minute,
		Cooldown: 6 * time.Hour, RunsPerDay: 12, CausesPerRun: 25}
}

func crashAlert(status alert.Status, fingerprint string, starts time.Time) route.IntakeAlert {
	a := alert.Alert{Status: status, Name: "KubePodCrashLooping", Severity: "warning", Fingerprint: fingerprint,
		StartsAt: starts, Labels: map[string]string{"namespace": "kelos-agents", "pod": "web-7d9c5b6f4-x2k9p"}}
	if status == alert.Resolved {
		a.EndsAt = starts.Add(10 * time.Minute)
	}
	return route.IntakeAlert{Alert: a, Cause: crashCause}
}

// recordAlerts stores one notification (as the receiver: owner) and
// decides it as the worker does (s).
func recordAlerts(t *testing.T, owner, s *store.Store, key string, alerts ...route.IntakeAlert) {
	t.Helper()
	if _, _, err := owner.Accept(ctx, store.Delivery{Source: event.SourceAlertmanager, DeliveryKey: key,
		Kind: event.AlertNotification, Body: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	dec := route.Decision{Outcome: route.Act, Alerts: &route.AlertIntake{Alerts: alerts}}
	if _, err := s.CompleteWith(ctx, claimOne(t, s, "w").Lease, dec, store.Transcript{}); err != nil {
		t.Fatal(err)
	}
}

func alertPass(t *testing.T, s *store.Store, now time.Time) store.AlertPassed {
	t.Helper()
	labels := store.AlertLabels{Triage: route.ClusterTriageLabel}
	out, err := s.AlertPass(ctx, now, labels, alertAuthor, func(snap store.AlertSnapshot) store.AlertPlan {
		return alerttriage.Plan(alertSettings(), snap).AlertPlan
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// triageTask inserts an open (or closed) cluster-triage task whose
// description holds description, and returns its Gordon id.
func labelledTask(t *testing.T, dbURL, description, status string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, description, create_key)
		VALUES ('hollingsworth', 'triage', $1, 'do', $2, 'test:' || gen_random_uuid()) RETURNING id`,
		[]any{status, description}, &id)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, $2, 'claude-opus')`,
		id, route.ClusterTriageLabel)
	return id
}

func notices(t *testing.T, dbURL string, task int64, kind string) int {
	t.Helper()
	return count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND kind = 'notice'
		AND detail = $2 AND author = $3`, task, kind, alertAuthor)
}

func TestAlertIntakeCountsEachFiringOnce(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	starts := alertNow.Add(-time.Hour)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts))
	// The group resent, then a second pod's firing of the same cause.
	recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Firing, "0123456789abcdef", starts),
		crashAlert(alert.Firing, "fedcba9876543210", starts.Add(time.Minute)))
	var fires, pending int
	storetest.QueryRow(t, dbURL, `SELECT fire_count, fired_pending FROM alert_causes WHERE key = $1`, []any{crashCause},
		&fires, &pending)
	if fires != 2 || pending != 2 {
		t.Fatalf("fire count %d pending %d, want 2 and 2", fires, pending)
	}
	recordAlerts(t, owner, ws, "alertmanager/body/3", crashAlert(alert.Resolved, "0123456789abcdef", starts))
	recordAlerts(t, owner, ws, "alertmanager/body/4", crashAlert(alert.Resolved, "0123456789abcdef", starts))
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND resolved_pending
		AND last_resolved_at = $2`, crashCause, starts.Add(10*time.Minute)); got != 1 {
		t.Fatalf("resolution not pending")
	}
}

func TestAlertIntakeRecordsAResolutionNeverSeenFiring(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Resolved, "0123456789abcdef", alertNow.Add(-time.Hour)))
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND fire_count = 0 AND resolved_pending
		AND last_fired_at IS NULL`, crashCause); got != 1 {
		t.Fatal("want the cause's resolution pending with no firing counted nor fired time")
	}
}

// A notification older than the stored times counts its new firing and
// resolution but keeps the stored newest start and latest end.
func TestAlertIntakeKeepsLaterStoredTimes(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	starts := alertNow.Add(-time.Hour)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts),
		crashAlert(alert.Resolved, "1111111111111111", starts))
	earlier := starts.Add(-30 * time.Minute)
	recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Firing, "fedcba9876543210", earlier),
		crashAlert(alert.Resolved, "2222222222222222", earlier))
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND fire_count = 2
		AND last_fired_at = $2 AND resolved_pending AND last_resolved_at = $3`,
		crashCause, starts, starts.Add(10*time.Minute)); got != 1 {
		t.Fatal("want both firings counted and the stored newest start and latest end kept")
	}
}

// A firing after a resolution the alert pass has not handled yet leaves
// that resolution pending, with its end.
func TestAlertIntakeFiringKeepsAPendingResolution(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	starts := alertNow.Add(-time.Hour)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts))
	recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Resolved, "0123456789abcdef", starts))
	refired := starts.Add(30 * time.Minute)
	recordAlerts(t, owner, ws, "alertmanager/body/3", crashAlert(alert.Firing, "0123456789abcdef", refired))
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND fire_count = 2
		AND last_fired_at = $2 AND resolved_pending AND last_resolved_at = $3`,
		crashCause, refired, starts.Add(10*time.Minute)); got != 1 {
		t.Fatal("want the refiring counted and the resolution still pending with its end")
	}
}

// One notification out of order: each cause counts its new firings
// (the resent one not again), keeps the newest start and the latest
// end, and a cause only resolving keeps the severity it fired with.
func TestAlertIntakeFoldsANotificationPerCause(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	starts := alertNow.Add(-time.Hour)
	other := "alert/KubePodCrashLooping/kelos-agents/api"
	api := func(status alert.Status, fingerprint string, at time.Time) route.IntakeAlert {
		a := crashAlert(status, fingerprint, at)
		a.Cause = other
		if status == alert.Firing {
			a.Severity = "info"
		}
		return a
	}
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts),
		api(alert.Firing, "aaaaaaaaaaaaaaaa", starts))
	critical := crashAlert(alert.Firing, "fedcba9876543210", starts.Add(2*time.Minute))
	critical.Severity = "critical"
	recordAlerts(t, owner, ws, "alertmanager/body/2", api(alert.Resolved, "aaaaaaaaaaaaaaaa", starts),
		crashAlert(alert.Firing, "1111111111111111", starts.Add(5*time.Minute)), critical,
		crashAlert(alert.Firing, "0123456789abcdef", starts), crashAlert(alert.Resolved, "0123456789abcdef", starts))
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND fire_count = 3
		AND fired_pending = 3 AND last_fired_at = $2 AND severity = 'critical' AND resolved_pending
		AND last_resolved_at = $3`, crashCause, starts.Add(5*time.Minute), starts.Add(10*time.Minute)); got != 1 {
		t.Fatal("crash cause not folded: want 3 firings, the newest start, critical, its resolution pending")
	}
	if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND fire_count = 1
		AND last_fired_at = $2 AND severity = 'info' AND resolved_pending AND last_resolved_at = $3`,
		other, starts, starts.Add(10*time.Minute)); got != 1 {
		t.Fatal("api cause: want 1 firing, its severity kept, its resolution pending")
	}
}

func TestAlertPassBatchesANewCauseIntoOneRun(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", alertNow.Add(-time.Minute)))
	if out := alertPass(t, ws, alertNow); out.Batch != 0 || out.Waiting != 1 {
		t.Fatalf("first pass %+v, want the cause queued, no batch", out)
	}
	out := alertPass(t, ws, alertNow.Add(5*time.Minute))
	if out.Batch == 0 || out.Task == 0 || out.Waiting != 0 {
		t.Fatalf("pass after the debounce %+v, want one batch", out)
	}
	var title, status, mode, agent, format, createKey string
	storetest.QueryRow(t, dbURL, `SELECT title, status, mode, agent, description_format, create_key FROM tasks
		WHERE id = $1`, []any{out.Task}, &title, &status, &mode, &agent, &format, &createKey)
	if title != "Alert triage: KubePodCrashLooping" || status != "backlog" || mode != "do" || agent != "claude-opus" ||
		format != "markdown" || createKey != "alert-batch:"+strconv.FormatInt(out.Batch, 10) {
		t.Errorf("task %q %s %s %s %s %s", title, status, mode, agent, format, createKey)
	}
	it := claimOne(t, ws, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil {
		t.Fatal(err)
	}
	b := ev.Alerts.Batch
	if ev.Kind != event.AlertBatchKind || b == nil || b.ID != out.Batch || b.Task != out.Task || b.Project != "hollingsworth" ||
		len(b.Causes) != 1 || b.Causes[0] != crashCause {
		t.Fatalf("queued delivery %+v", ev)
	}
	// Firing again within the cooldown, with no task filed: no run. The
	// batch's own task is no triage task (the run files one per cause,
	// labelled cluster-triage): no comment on it either.
	recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Firing, "fedcba9876543210", alertNow.Add(10*time.Minute)))
	if out := alertPass(t, ws, alertNow.Add(20*time.Minute)); out.Batch != 0 || out.Waiting != 0 || len(out.Notices) != 0 {
		t.Fatalf("pass in the cooldown %+v, want nothing", out)
	}
	if got := notices(t, dbURL, out.Task, notice.AlertFired); got != 0 {
		t.Errorf("%d fired comments on the batch's task, want none", got)
	}
}

func TestAlertPassBatchesQueuedCausesOldestFirst(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	// b queued before a: the batch lists b first, whatever the key order.
	for _, c := range []struct {
		key    string
		queued time.Time
	}{{"alert/A/ns/a", alertNow.Add(-time.Minute)}, {"alert/A/ns/b", alertNow.Add(-2 * time.Minute)}} {
		storetest.Exec(t, dbURL, `INSERT INTO alert_causes (key, alertname, fire_count, last_fired_at, queued_at)
			VALUES ($1, 'A', 1, $2, $2)`, c.key, c.queued)
	}
	out := alertPass(t, ws, alertNow.Add(5*time.Minute))
	var causes []string
	storetest.QueryRow(t, dbURL, `SELECT causes FROM alert_batches WHERE id = $1`, []any{out.Batch}, &causes)
	if len(causes) != 2 || causes[0] != "alert/A/ns/b" || causes[1] != "alert/A/ns/a" {
		t.Fatalf("batch causes %v, want b then a", causes)
	}
}

func TestAlertPassPrunesOnlyOldResolvedFirings(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	old := alertNow.Add(-store.AlertFiringRetention - time.Minute)
	for _, f := range []struct {
		fingerprint string
		resolved    any
	}{
		{"000000000000000a", old},                      // resolved past the retention: dropped
		{"000000000000000b", alertNow.Add(-time.Hour)}, // resolved lately: kept
		{"000000000000000c", nil},                      // never resolved: kept
	} {
		storetest.Exec(t, dbURL, `INSERT INTO alert_firings (fingerprint, starts_at, cause_key, resolved_at)
			VALUES ($1, $2, $3, $4)`, f.fingerprint, old.Add(-time.Hour), crashCause, f.resolved)
	}
	if out := alertPass(t, ws, alertNow); out.Pruned != 1 {
		t.Fatalf("pass %+v, want one firing pruned", out)
	}
	var left []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(fingerprint ORDER BY fingerprint) FROM alert_firings`, nil, &left)
	if len(left) != 2 || left[0] != "000000000000000b" || left[1] != "000000000000000c" {
		t.Fatalf("firings left %v, want b and c", left)
	}
}

func TestAlertPassCommentsOnTheOpenTaskOfARepeatAndAResolve(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	task := labelledTask(t, dbURL, "Fingerprint: `"+crashCause+"`", "backlog")
	apiTask := labelledTask(t, dbURL, "`"+crashCause+"-api`", "backlog") // another cause's
	starts := alertNow.Add(-time.Minute)
	api := crashAlert(alert.Firing, "fedcba9876543210", starts)
	api.Cause = crashCause + "-api"
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts), api)
	out := alertPass(t, ws, alertNow)
	if out.Batch != 0 || out.Waiting != 0 || len(out.Notices) != 2 || notices(t, dbURL, task, notice.AlertFired) != 1 ||
		notices(t, dbURL, apiTask, notice.AlertFired) != 1 {
		t.Fatalf("pass %+v, want one comment on each cause's task and no run", out)
	}
	var body string
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE task_key = $1 AND detail = $2`,
		[]any{task, notice.AlertFired}, &body)
	if body != notice.AlertFiredText(crashCause, starts, 1) {
		t.Errorf("comment %q", body)
	}
	if out := alertPass(t, ws, alertNow.Add(time.Minute)); len(out.Notices) != 0 {
		t.Fatalf("second pass %+v, want nothing more", out)
	}
	recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Resolved, "0123456789abcdef", starts))
	alertPass(t, ws, alertNow.Add(15*time.Minute))
	if got := notices(t, dbURL, task, notice.AlertResolved); got != 1 {
		t.Fatalf("%d resolved comments, want 1", got)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = $1 AND status = 'backlog'`, task); got != 1 {
		t.Error("the triage task changed status, want it left open")
	}
}

// A cause whose earlier triage task is closed fires and resolves within
// the debounce: a regression, kept queued rather than dropped as
// short-lived.
func TestAlertPassKeepsARegressionQueuedWhenItResolves(t *testing.T) {
	for _, status := range []string{"done", "wont_do"} {
		t.Run(status, func(t *testing.T) {
			owner, dbURL := storetest.Open(t)
			ws := workerStore(t, owner, dbURL)
			labelledTask(t, dbURL, "Fingerprint: `"+crashCause+"`", status)
			starts := alertNow.Add(-time.Minute)
			recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", starts))
			if out := alertPass(t, ws, alertNow); out.Waiting != 1 {
				t.Fatalf("first pass %+v, want the cause queued", out)
			}
			recordAlerts(t, owner, ws, "alertmanager/body/2", crashAlert(alert.Resolved, "0123456789abcdef", starts))
			if out := alertPass(t, ws, alertNow.Add(time.Minute)); out.Batch != 0 || out.Waiting != 1 {
				t.Fatalf("pass after the resolve %+v, want the cause still queued", out)
			}
			if got := count(t, dbURL, `SELECT count(*) FROM alert_causes WHERE key = $1 AND queued_at = $2`,
				crashCause, alertNow); got != 1 {
				t.Fatal("cause unqueued or requeued, want queued_at kept")
			}
		})
	}
}

func TestAlertPassQueuesAtTheLimitWithOneNotice(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	last := labelledTask(t, dbURL, "an earlier batch", "waiting_on_you")
	for i := range 12 {
		storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes) VALUES ($1, $2, '{alert/A/-/-}')`,
			alertNow.Add(-time.Duration(i+1)*time.Hour), last)
	}
	var lastBatch int64
	storetest.QueryRow(t, dbURL, `SELECT max(id) FROM alert_batches`, nil, &lastBatch)
	recordAlerts(t, owner, ws, "alertmanager/body/1", crashAlert(alert.Firing, "0123456789abcdef", alertNow.Add(-time.Minute)))
	alertPass(t, ws, alertNow)
	for _, at := range []time.Duration{10 * time.Minute, 20 * time.Minute} {
		if out := alertPass(t, ws, alertNow.Add(at)); out.Batch != 0 || out.Waiting != 1 {
			t.Fatalf("pass at +%s %+v, want the cause kept queued", at, out)
		}
	}
	if got := notices(t, dbURL, last, notice.AlertLimit); got != 1 {
		t.Fatalf("%d limit notices, want 1", got)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE key = $1`,
		"gordon/alert-limit/"+strconv.FormatInt(lastBatch, 10)); got != 1 {
		t.Fatal("limit notice not keyed by the newest batch")
	}
	// The oldest batch ages out of the rolling day: the cause goes.
	out := alertPass(t, ws, alertNow.Add(12*time.Hour))
	if out.Batch == 0 || out.Waiting != 0 {
		t.Fatalf("pass with room %+v, want the waiting cause batched", out)
	}
}

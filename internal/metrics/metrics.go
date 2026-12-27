// Package metrics defines Gordon's Prometheus metrics. Every label takes
// its value from a fixed set (sources, families, outcomes, action kinds,
// providers, queue states); a value from a payload outside the set is
// recorded as "other", so no delivery can grow the series count.
package metrics

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/sperano/gordon/internal/kelos"
)

// Other replaces a label value outside its fixed set.
const Other = "other"

// None is the family label of a decision taken before any family.
const None = "none"

const namespace = "gordon"

// Buckets of the latency histograms, in seconds: from a fast API call to
// an item waiting out a dependency outage.
var (
	callBuckets  = []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}
	queueBuckets = []float64{0.1, 0.5, 1, 5, 15, 60, 300, 900, 3600, 4 * 3600, 24 * 3600}
)

// Metrics holds every collector, registered on Registry.
type Metrics struct {
	Registry *prometheus.Registry

	Intake          *prometheus.CounterVec
	Decisions       *prometheus.CounterVec
	DecisionLatency *prometheus.HistogramVec
	InboxRetries    *prometheus.CounterVec
	InboxFailures   *prometheus.CounterVec
	Deferred        *prometheus.CounterVec
	QueueDepth      *prometheus.GaugeVec
	QueueOldest     *prometheus.GaugeVec

	ActionResults      *prometheus.CounterVec
	ActionDuration     *prometheus.HistogramVec
	ActionQueueLatency *prometheus.HistogramVec
	ActionClaimLatency *prometheus.HistogramVec

	Upstream         *prometheus.CounterVec
	UpstreamDuration *prometheus.HistogramVec

	Kelos           *prometheus.CounterVec
	KelosDuration   *prometheus.HistogramVec
	Submissions     *prometheus.CounterVec
	RunObservations *prometheus.CounterVec

	Reconciles           *prometheus.CounterVec
	ReconcileDuration    prometheus.Histogram
	ReconcileLastSuccess prometheus.Gauge
	LeasesExpired        *prometheus.CounterVec
	BodiesPruned         prometheus.Counter

	GitHubReconciles      *prometheus.CounterVec
	GitHubReconcileQueued prometheus.Counter
	// TaskSyncs and TaskSyncChanged are the task sync's passes, by
	// result (tasksync.ResultOK, ...), and the task rows it inserted or
	// changed.
	TaskSyncs       *prometheus.CounterVec
	TaskSyncChanged prometheus.Counter
	// LimitRestarts counts the limit restart pass's decisions about
	// failed runs, by result (store.LimitRestarted, ...).
	LimitRestarts *prometheus.CounterVec
	// ConflictReconciles and ConflictReconcileQueued are the conflict
	// reconciliation's passes and the conflicts it queued.
	ConflictReconciles      *prometheus.CounterVec
	ConflictReconcileQueued prometheus.Counter
	// ConflictReconcileDeferrals counts the conflict reconciliation's
	// passes that held conflicts back, by reason (ghlife.DeferCap,
	// ghlife.DeferRateFloor).
	ConflictReconcileDeferrals *prometheus.CounterVec
	// ReadinessReconciles and ReadinessReconcileQueued are the readiness
	// reconciliation's passes and the heads it queued.
	ReadinessReconciles      *prometheus.CounterVec
	ReadinessReconcileQueued prometheus.Counter
	// RepositoryNotInstalled is 1 for a configured repository the App's
	// installation could not see at its last scan (not created or not
	// added to the App yet), 0 once a scan read it; the GitHub, conflict
	// and readiness scans skip it without failing their pass. Its label
	// is a configured repository: bounded by the configuration.
	RepositoryNotInstalled *prometheus.GaugeVec
	// UnstartedTasks is how many unfinished Kelos Tasks had no phase past
	// submit.UnstartedGrace at the last admission check: refused by the
	// controller, they are not counted against their variant's limit.
	UnstartedTasks prometheus.Gauge
	// MCPCalls counts the agent MCP server's tool calls, by tool
	// (mcp.Tools, or other) and result (mcp.Results).
	MCPCalls *prometheus.CounterVec
	// RunStreamFollows counts the run stream follows that returned, by
	// result (runstream.Results), and RunStreamsPruned the streams
	// deleted past their retention.
	RunStreamFollows *prometheus.CounterVec
	RunStreamsPruned prometheus.Counter
	// RunStreamsWaiting counts the run streams waiting for a follower,
	// by class (store.StreamClasses), and RunStreamsWaitingAge is how
	// long the oldest of each class has waited.
	RunStreamsWaiting    *prometheus.GaugeVec
	RunStreamsWaitingAge *prometheus.GaugeVec
	// SessionRequests counts the agent session store's requests, by
	// operation (session.Ops) and result (session.Results), and
	// SessionsPruned the sessions deleted past their retention.
	SessionRequests *prometheus.CounterVec
	SessionsPruned  prometheus.Counter
	// MessageRequests counts the live runs' message requests by result
	// (inject.Results).
	MessageRequests *prometheus.CounterVec
	// RunsEnded counts the runs the observer saw end, by family and
	// phase (Succeeded, Failed, or RunGone: its Task gone before a
	// finished phase was observed).
	RunsEnded *prometheus.CounterVec
	// ReviewRunChecks counts the review runs that ended, by what their
	// review/<reviewer> check run was then (submit.CheckResults).
	ReviewRunChecks *prometheus.CounterVec
	// LongOpenChecks is how many check runs the readiness gate last read
	// unfinished on an open head and started longer than
	// store.CheckOpenThreshold ago, by kind (CheckKinds).
	LongOpenChecks *prometheus.GaugeVec
	// AskOldest is the age of the oldest ask still being tried, by
	// kind (AskKinds); AsksStalled counts the stall notices recorded.
	AskOldest   *prometheus.GaugeVec
	AsksStalled prometheus.Counter
	// WebRequests, WebStreams and WebStreamsOpen are the web mode's
	// requests (webtiming.Timer): the short ones' durations, the event
	// streams ended and open; WebStreamsRefused counts the streams
	// refused for want of a stream slot (webapi.Config.StreamRefused).
	WebRequests       *prometheus.HistogramVec
	WebStreams        *prometheus.CounterVec
	WebStreamsOpen    *prometheus.GaugeVec
	WebStreamsRefused *prometheus.CounterVec
	// AlertsReceived counts the alerts of the stored Alertmanager
	// notifications, by status (AlertStatuses); AlertCausesQueued is how
	// many causes wait for a batch; AlertTriageRuns and
	// AlertTriageDeferrals count the batches queued and the passes held
	// at the daily limit; AlertTriagePasses counts the alert passes by
	// result and AlertComments the comments they recorded, by kind.
	AlertsReceived       *prometheus.CounterVec
	AlertCausesQueued    prometheus.Gauge
	AlertTriageRuns      prometheus.Counter
	AlertTriageDeferrals prometheus.Counter
	AlertTriagePasses    *prometheus.CounterVec
	AlertComments        *prometheus.CounterVec
}

// RunGone is the RunsEnded phase of a run whose Task was gone before
// the observer saw it finish.
const RunGone = "gone"

// RunPhases are the RunsEnded phase values.
var RunPhases = []string{kelos.PhaseSucceeded, kelos.PhaseFailed, RunGone}

// Check kinds, the LongOpenChecks kind label: a reviewer's
// review/<reviewer> check, or any other (CI).
const (
	CheckKindReview = "review"
	CheckKindOther  = "other"
)

// CheckKinds are the LongOpenChecks kind values.
var CheckKinds = []string{CheckKindReview, CheckKindOther}

// New registers Gordon's metrics, with the Go and process collectors, on
// a new registry.
func New() *Metrics {
	m := &Metrics{Registry: prometheus.NewRegistry()}
	m.queues()
	m.calls()
	m.lifecycle()
	m.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.Intake, m.Decisions, m.DecisionLatency, m.InboxRetries, m.InboxFailures, m.Deferred,
		m.QueueDepth, m.QueueOldest, m.ActionResults, m.ActionDuration, m.ActionQueueLatency,
		m.ActionClaimLatency,
		m.Upstream, m.UpstreamDuration, m.Kelos, m.KelosDuration, m.Submissions,
		m.RunObservations, m.Reconciles, m.ReconcileDuration, m.ReconcileLastSuccess,
		m.LeasesExpired, m.BodiesPruned,
		m.GitHubReconciles, m.GitHubReconcileQueued, m.LimitRestarts, m.ConflictReconciles, m.ConflictReconcileQueued, m.ConflictReconcileDeferrals,
		m.ReadinessReconciles, m.ReadinessReconcileQueued, m.RepositoryNotInstalled, m.UnstartedTasks,
		m.TaskSyncs, m.TaskSyncChanged, m.MCPCalls, m.RunStreamFollows, m.RunStreamsPruned,
		m.RunStreamsWaiting, m.RunStreamsWaitingAge,
		m.SessionRequests, m.SessionsPruned, m.MessageRequests, m.RunsEnded, m.ReviewRunChecks, m.LongOpenChecks,
		m.AskOldest, m.AsksStalled)
	m.web()
	m.alerts()
	return m
}

// queues creates the intake's, the inbox's and the outbox's metrics.
func (m *Metrics) queues() {
	m.Intake = counter("intake_requests_total", "Webhook requests answered by the receiver.",
		"source", "result", "reason")
	m.Decisions = counter("decisions_total", "Routing decisions recorded, per family.",
		"source", "family", "outcome", "executed")
	m.DecisionLatency = histogram("decision_latency_seconds",
		"Time from a delivery's receipt to its recorded decision.", queueBuckets, "source")
	m.InboxRetries = counter("inbox_retries_total", "Inbox items returned to the queue for a retry.",
		"source", "reason")
	m.InboxFailures = counter("inbox_failures_total", "Inbox items dead-lettered after their last attempt.",
		"source")
	m.Deferred = counter("deferred_total", "Claims returned unprocessed because a concurrency limit was full.",
		"queue", "limit")
	m.QueueDepth = gauge("queue_depth", "Rows per queue and state (done rows excluded).", "queue", "state")
	m.QueueOldest = gauge("queue_oldest_age_seconds", "Age of the oldest row per queue and state.",
		"queue", "state")
	m.ActionResults = counter("action_attempts_total", "Outbox action attempts by result.", "kind", "result")
	m.ActionDuration = histogram("action_duration_seconds", "Duration of one action attempt.",
		callBuckets, "kind")
	m.ActionQueueLatency = histogram("action_latency_seconds",
		"Time from an action's queueing to its successful completion (done or recovered).", queueBuckets, "kind")
	m.ActionClaimLatency = histogram("action_claim_latency_seconds",
		"Time an action waited for its claim once due (queued, or its backoff, deferral or lease ended), including while its after_key held it.",
		queueBuckets, "kind")
}

// calls creates the upstream, Kelos and reconciliation metrics.
func (m *Metrics) calls() {
	m.Upstream = counter("upstream_requests_total", "Read requests to GitHub by result.",
		"provider", "result")
	m.UpstreamDuration = histogram("upstream_request_duration_seconds", "Duration of one upstream request.",
		callBuckets, "provider")
	m.Kelos = counter("kelos_requests_total", "Kelos Task API requests by operation and result.", "op", "result")
	m.KelosDuration = histogram("kelos_request_duration_seconds", "Duration of one Kelos Task API request.",
		callBuckets, "op")
	m.Submissions = counter("kelos_submissions_total", "Task submissions by result.", "result")
	m.RunObservations = counter("run_observations_total", "Run states recorded from Kelos, by state.", "state")
	m.Reconciles = counter("reconcile_runs_total", "Periodic reconciliation runs by result.", "result")
	m.ReconcileDuration = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: namespace,
		Name: "reconcile_duration_seconds", Help: "Duration of one reconciliation run.", Buckets: callBuckets})
	m.ReconcileLastSuccess = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: namespace,
		Name: "reconcile_last_success_timestamp_seconds", Help: "Unix time of the last successful reconciliation."})
	m.LeasesExpired = counter("leases_expired_total", "Leases of stalled or crashed workers released.", "queue")
	m.BodiesPruned = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "bodies_pruned_total", Help: "Stored delivery bodies and built Task prompts dropped after their retention."})
}

// lifecycle creates the GitHub reconciliation's and the task sync's
// metrics.
func (m *Metrics) lifecycle() {
	m.GitHubReconciles = counter("github_reconcile_runs_total", "GitHub reconciliation passes by result.", "result")
	m.GitHubReconcileQueued = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "github_reconcile_queued_total", Help: "Synthetic deliveries the GitHub reconciliation queued."})
	m.TaskSyncs = counter("task_sync_runs_total", "Task sync passes by result.", "result")
	m.TaskSyncChanged = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "task_sync_changed_total", Help: "Task rows the task sync inserted or changed."})
	m.LimitRestarts = counter("limit_restart_decisions_total",
		"Failed runs the limit restart pass decided about, by result.", "result")
	m.ConflictReconciles = counter("conflict_reconcile_runs_total", "Conflict reconciliation passes by result.", "result")
	m.ConflictReconcileQueued = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "conflict_reconcile_queued_total", Help: "Confirmed conflicts the conflict reconciliation queued."})
	m.ConflictReconcileDeferrals = counter("conflict_reconcile_deferrals_total",
		"Conflict reconciliation passes that held conflicts back, by reason.", "reason")
	m.ReadinessReconciles = counter("readiness_reconcile_runs_total", "Readiness reconciliation passes by result.", "result")
	m.ReadinessReconcileQueued = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "readiness_reconcile_queued_total", Help: "Pull-request heads the readiness reconciliation queued."})
	m.RepositoryNotInstalled = gauge("repository_not_installed",
		"1 for a configured repository the App's installation could not see at its last scan, 0 once read.",
		"repository")
	m.UnstartedTasks = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: namespace, Name: "kelos_unstarted_tasks",
		Help: "Unfinished Kelos Tasks without a phase past the unstarted grace at the last admission check."})
	m.MCPCalls = counter("mcp_tool_calls_total", "Agent MCP tool calls by tool and result.", "tool", "result")
	m.RunStreamFollows = counter("run_stream_follows_total", "Run stream follows that returned, by result.",
		"result")
	m.RunStreamsPruned = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "run_streams_pruned_total", Help: "Stored run streams deleted after their retention."})
	m.SessionRequests = counter("agent_session_requests_total", "Agent session store requests by operation and result.",
		"op", "result")
	m.SessionsPruned = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "agent_sessions_pruned_total", Help: "Stored agent sessions deleted after their retention."})
	m.MessageRequests = counter("agent_message_requests_total", "Live runs' message requests by result.", "result")
	m.runEnds()
	m.asks()
	m.runStreams()
}

// runEnds creates the run end metrics.
func (m *Metrics) runEnds() {
	m.RunsEnded = counter("runs_ended_total", "Runs the observer saw end, by family and phase.", "family", "phase")
	m.ReviewRunChecks = counter("review_run_checks_total",
		"Review runs that ended, by the state of their review check run then.", "result")
	m.LongOpenChecks = gauge("check_runs_open_too_long",
		"Check runs last read unfinished on an open head, started longer than the threshold ago, by kind.", "kind")
}

func counter(name, help string, labels ...string) *prometheus.CounterVec {
	return prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: namespace, Name: name, Help: help}, labels)
}

func gauge(name, help string, labels ...string) *prometheus.GaugeVec {
	return prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: name, Help: help}, labels)
}

func histogram(name, help string, buckets []float64, labels ...string) *prometheus.HistogramVec {
	return prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: namespace, Name: name, Help: help,
		Buckets: buckets}, labels)
}

// Bound returns value when it is one of allowed, else Other.
func Bound(value string, allowed []string) string {
	if slices.Contains(allowed, value) {
		return value
	}
	return Other
}

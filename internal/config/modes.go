package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// Receiver is the receiver mode's configuration.
type Receiver struct {
	Common
	ListenAddr string
	// KeyFiles maps each source to its signing key file; a source
	// without one refuses every delivery (403 signed, 401 unsigned).
	KeyFiles    map[event.Source]string
	MaxInFlight int
	// MaxInFlightBytes bounds the sum of the declared body lengths being
	// read and stored at once; at least the largest body cap.
	MaxInFlightBytes int64
	RequestDeadline  time.Duration
	ShutdownGrace    time.Duration
	// TrustedProxies are the webhook ingress's addresses: a request from
	// one is charged to the client its X-Forwarded-For names.
	TrustedProxies intake.Proxies
	// V2ListenAddr is the /v2/ API's listener, apart from ListenAddr's
	// webhooks and /v1/.
	V2ListenAddr string
	// V2Owner is the only identity the /v2/ routes but health answer, ""
	// while they are off; Routing, read only then, is the routing
	// configuration settings edits are checked against.
	V2Owner string
	Routing profile.Config
	// Deprecated names the removed settings still set
	// (RemovedReceiverVars), which the receiver ignores and logs at start.
	Deprecated []string
}

// keyVars names each source's key file variable.
var keyVars = map[event.Source]string{
	event.SourceGitHub:      "GORDON_GITHUB_KEY_FILE",
	event.SourceWikiComment: "GORDON_WIKI_COMMENT_KEY_FILE",
	event.SourceImageBuild:  "GORDON_IMAGE_BUILD_KEY_FILE",
	// Alertmanager's bearer token (http_config.authorization), compared
	// rather than an HMAC key.
	event.SourceAlertmanager: "GORDON_ALERTMANAGER_TOKEN_FILE",
}

// Receiver defaults: the legacy bounded_http caps.
const (
	DefaultMaxInFlight     = 32
	DefaultRequestDeadline = 30 * time.Second
	// DefaultMaxInFlightBytes holds two of the largest bodies
	// (auth.MaxGitHubBodyBytes) with room for the usual small ones.
	DefaultMaxInFlightBytes = 64 << 20
)

// LoadReceiver reads the receiver's configuration.
func LoadReceiver(env Getenv) (Receiver, error) {
	r := &reader{env: env}
	c := Receiver{Common: r.common(), ListenAddr: r.str("GORDON_LISTEN_ADDR", DefaultListenAddr),
		V2ListenAddr: r.str("GORDON_V2_LISTEN_ADDR", DefaultV2ListenAddr),
		Deprecated:   r.removed(RemovedReceiverVars),
		KeyFiles:     map[event.Source]string{},
		MaxInFlight:  r.integer("GORDON_MAX_IN_FLIGHT", DefaultMaxInFlight, 1),
		MaxInFlightBytes: int64(r.integer("GORDON_MAX_IN_FLIGHT_BYTES", DefaultMaxInFlightBytes,
			auth.LargestBodyBytes())),
		RequestDeadline: r.duration("GORDON_REQUEST_DEADLINE", DefaultRequestDeadline),
		ShutdownGrace:   r.duration("GORDON_SHUTDOWN_GRACE", DefaultShutdownGrace)}
	proxies, err := intake.ParseProxies(r.str("GORDON_TRUSTED_PROXIES", ""))
	if err != nil {
		r.fail("GORDON_TRUSTED_PROXIES: %v", err)
	}
	c.TrustedProxies = proxies
	for src, name := range keyVars {
		path := r.str(name, "")
		if path == "" {
			continue
		}
		// Re-read on every request (rotation); a key missing at start
		// is a misconfiguration, not a rotation.
		if b, err := os.ReadFile(path); err != nil {
			r.fail("%s: %v", name, err)
		} else if strings.TrimRight(string(b), "\r\n") == "" {
			r.fail("%s: %s is empty", name, path)
		}
		c.KeyFiles[src] = path
	}
	if len(c.KeyFiles) == 0 {
		r.fail("no source key file set (GORDON_GITHUB_KEY_FILE, ...)")
	}
	c.V2Owner, c.Routing = r.v2Settings()
	return c, r.err()
}

// Worker is the worker mode's configuration.
type Worker struct {
	Common
	ID      string
	Routing profile.Config
	// Deprecated names the removed settings still set (RemovedWorkerVars),
	// which the worker ignores and logs once at start.
	Deprecated []string
	// RemovedRouting names the removed routing configuration fields the
	// routing file still sets (RemovedImageBuildsField, ...), which the
	// worker ignores and logs once at start.
	RemovedRouting []string

	GitHubAPIURL  string
	UpstreamLimit map[string]int

	Concurrency       int
	LeaseTTL          time.Duration
	PollInterval      time.Duration
	MaxAttempts       int
	Backoff           worker.Backoff
	ProjectLimit      int
	DeferDelay        time.Duration
	ReconcileInterval time.Duration
	BodyRetention     time.Duration
	// DeadLetterRetention is how long a dead-lettered action counts in
	// the actions queue's failed depth (store.QueueStats).
	DeadLetterRetention time.Duration
	UpstreamTimeout     time.Duration
	ShutdownGrace       time.Duration

	// Kelos is the Task submission configuration; LoadWorker requires it.
	Kelos *Kelos
	// Lifecycle is the task lifecycle's notices and links.
	Lifecycle Lifecycle
	// GitHub is the GitHub lifecycle's App and reconciliation.
	GitHub GitHub
	// Restart is the limit restart pass's.
	Restart Restart
	// Readiness is the PR readiness backstop's and ntfy's.
	Readiness Readiness
	// MCP is the agent MCP server's and its task tokens'.
	MCP MCP
	// WebPush is the Web Push sender of the owner's notifications.
	WebPush WebPush
	// RunEvents is the run event follower's.
	RunEvents RunEvents
	// ImageBuilds is the image build scheduler's.
	ImageBuilds ImageBuilds
	// BuilderProbes is the BuildKit builder probes'.
	BuilderProbes BuilderProbes
}

// Worker defaults.
const (
	DefaultConcurrency       = 4
	DefaultLeaseTTL          = 2 * time.Minute
	DefaultPollInterval      = time.Second
	DefaultMaxAttempts       = 20
	DefaultRetryBase         = 5 * time.Second
	DefaultRetryMax          = 10 * time.Minute
	DefaultProjectLimit      = 2
	DefaultDeferDelay        = 2 * time.Second
	DefaultReconcileInterval = 30 * time.Second
	DefaultBodyRetention     = 7 * 24 * time.Hour
	// DefaultDeadLetterRetention counts a dead letter for a week: long
	// enough for the alert on it to be seen, short enough that it does
	// not hide the next one.
	DefaultDeadLetterRetention = 7 * 24 * time.Hour
	DefaultUpstreamTimeout     = 10 * time.Second
	DefaultUpstreamLimit       = 4
	DefaultGitHubAPIURL        = "https://api.github.com"
)

// LoadWorker reads the worker's configuration.
func LoadWorker(env Getenv) (Worker, error) {
	r := &reader{env: env}
	host, _ := os.Hostname()
	c := Worker{Common: r.common(), Deprecated: r.removed(RemovedWorkerVars), ID: r.str("GORDON_WORKER_ID", host),
		Routing:       profile.Defaults(),
		GitHubAPIURL:  r.baseURL("GORDON_GITHUB_API_URL", DefaultGitHubAPIURL),
		UpstreamLimit: r.limits("GORDON_UPSTREAM_LIMITS"),
		Concurrency:   r.integer("GORDON_WORKER_CONCURRENCY", DefaultConcurrency, 1),
		LeaseTTL:      r.duration("GORDON_LEASE_TTL", DefaultLeaseTTL),
		PollInterval:  r.duration("GORDON_POLL_INTERVAL", DefaultPollInterval),
		MaxAttempts:   r.integer("GORDON_MAX_ATTEMPTS", DefaultMaxAttempts, 1),
		Backoff: worker.Backoff{Base: r.duration("GORDON_RETRY_BASE", DefaultRetryBase),
			Max: r.duration("GORDON_RETRY_MAX", DefaultRetryMax)},
		ProjectLimit:        r.integer("GORDON_PROJECT_LIMIT", DefaultProjectLimit, 0),
		DeferDelay:          r.duration("GORDON_DEFER_DELAY", DefaultDeferDelay),
		ReconcileInterval:   r.duration("GORDON_RECONCILE_INTERVAL", DefaultReconcileInterval),
		BodyRetention:       r.duration("GORDON_BODY_RETENTION", DefaultBodyRetention),
		DeadLetterRetention: r.duration("GORDON_DEAD_LETTER_RETENTION", DefaultDeadLetterRetention),
		UpstreamTimeout:     r.duration("GORDON_UPSTREAM_TIMEOUT", DefaultUpstreamTimeout),
		ShutdownGrace:       r.duration("GORDON_SHUTDOWN_GRACE", DefaultShutdownGrace)}
	if c.ID == "" {
		r.fail("GORDON_WORKER_ID is required (no hostname)")
	}
	if c.Backoff.Max < c.Backoff.Base {
		r.fail("GORDON_RETRY_MAX %s is below GORDON_RETRY_BASE %s", c.Backoff.Max, c.Backoff.Base)
	}
	if c.LeaseTTL <= c.UpstreamTimeout {
		r.fail("GORDON_LEASE_TTL %s must exceed GORDON_UPSTREAM_TIMEOUT %s", c.LeaseTTL, c.UpstreamTimeout)
	}
	r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &c.Routing)
	c.RemovedRouting = removedRouting(&c.Routing)
	for _, project := range c.Routing.Projects {
		if project.AutoAssignVariant != "" && !c.Routing.IsAgent(project.AutoAssignVariant) {
			r.fail("GORDON_ROUTING_CONFIG_FILE project %s: auto_assign_variant %q is not in variants",
				project.Name, project.AutoAssignVariant)
		}
	}
	for _, validate := range []func() error{c.Routing.ValidateRunners, c.Routing.ValidateOpsModes,
		c.Routing.ValidatePushTasks, c.Routing.ValidateMajorTasks, c.Routing.ValidatePostMergeSteps,
		c.Routing.ValidateAskSessions, c.Routing.ValidateAlertTriage, c.Routing.ValidateProjectNames} {
		if err := validate(); err != nil {
			r.fail("GORDON_ROUTING_CONFIG_FILE: %v", err)
		}
	}
	if p := c.Routing.Policy; p.MaxRoundsPerPR < 0 || p.SuggestionsMaxRounds < 0 {
		r.fail("GORDON_ROUTING_CONFIG_FILE policy max_rounds_per_pr and suggestions_max_rounds must not be negative")
	}
	c.Kelos = r.kelos()
	c.Lifecycle = r.lifecycle()
	c.GitHub = r.github()
	c.Restart = r.restart()
	c.Readiness = r.readiness()
	c.MCP = r.mcp()
	c.WebPush = r.webPush()
	c.RunEvents = r.runEvents()
	c.ImageBuilds = r.imageBuilds()
	c.BuilderProbes = r.builderProbes()
	r.checkLifecyclePolicy(c.Routing.Policy)
	r.checkSteps(c)
	r.checkWake(c)
	r.checkSiblingResolve(c)
	r.checkAlertTriage(c)
	r.checkGitHubWriter(c)
	r.checkReadiness(c)
	r.checkRunEvents(c)
	r.checkImageBuildTemplate(c)
	return c, r.err()
}

// legacyTaskProvider is the task provider's name before it was renamed
// (upstream.ProviderTask): a limit given under it is the task provider's.
const legacyTaskProvider = "vikunja"

// limits parses provider=n,provider=n; a provider not listed takes
// DefaultUpstreamLimit. The legacy vikunja=<n> is task=<n>.
func (r *reader) limits(name string) map[string]int {
	out := map[string]int{upstream.ProviderTask: DefaultUpstreamLimit, upstream.ProviderGitHub: DefaultUpstreamLimit}
	v := r.str(name, "")
	if v == "" {
		return out
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(v, ",") {
		k, n, ok := strings.Cut(strings.TrimSpace(part), "=")
		if k == legacyTaskProvider {
			k = upstream.ProviderTask
		}
		limit, err := strconv.Atoi(n)
		if _, known := out[k]; !ok || !known || err != nil || limit < 1 {
			r.fail("%s: %q: want task=<n>,github=<n> with n >= 1", name, part)
			continue
		}
		if seen[k] {
			r.fail("%s: %s given twice", name, k)
			continue
		}
		seen[k] = true
		out[k] = limit
	}
	return out
}

// Migrate is the migrate mode's configuration.
type Migrate struct {
	Common
	ReceiverRole string
	WorkerRole   string
	WebRole      string
}

// LoadMigrate reads the migrator's configuration: the schema owner's URL
// and the roles to grant.
func LoadMigrate(env Getenv) (Migrate, error) {
	r := &reader{env: env}
	c := Migrate{Common: r.common(), ReceiverRole: r.str("GORDON_RECEIVER_ROLE", ""),
		WorkerRole: r.str("GORDON_WORKER_ROLE", ""), WebRole: r.str("GORDON_WEB_ROLE", "")}
	return c, r.err()
}

// String names the mode's settings without any secret, for the start log.
func (c Worker) String() string {
	dispatchVersion, kelosURL := "none", ""
	if c.Kelos != nil {
		dispatchVersion, kelosURL = c.Kelos.Dispatch.Version, c.Kelos.APIURL
	}
	return fmt.Sprintf("id=%s concurrency=%d lease=%s poll=%s attempts=%d backoff=%s..%s project_limit=%d "+
		"upstream=%v reconcile=%s retention=%s dead_letter_retention=%s config=%s dispatch=%s kelos=%s "+
		"github_writer=%v github_reconcile=%s conflict_reconcile=%s conflict_max_runs=%d conflict_rate_floor=%d github_rate_limit=%s readiness_reconcile=%s ntfy=%v web_push=%v "+
		"run_events=%v run_event_followers=%d run_event_retention=%s "+
		"image_builds=%v image_build_tick=%s image_build_retry=%s..%s image_build_max_running=%d image_build_reconcile=%s image_build_tasks=%v "+
		"builder_probes=%d builder_probe_interval=%s %s",
		c.ID, c.Concurrency,
		c.LeaseTTL, c.PollInterval, c.MaxAttempts, c.Backoff.Base, c.Backoff.Max, c.ProjectLimit, c.UpstreamLimit,
		c.ReconcileInterval, c.BodyRetention, c.DeadLetterRetention, c.Routing.Version, dispatchVersion, kelosURL,
		c.GitHub.AppDir != "", c.GitHub.ReconcileInterval,
		c.GitHub.ConflictInterval, c.GitHub.ConflictMaxRuns, c.GitHub.ConflictRateFloor, c.GitHub.RateLimitInterval, c.Readiness.ReconcileInterval, c.Readiness.NtfyToken != "",
		c.WebPush.On(), c.RunEvents.On, c.RunEvents.Followers, c.RunEvents.Retention,
		c.ImageBuilds.Catalog != nil, c.ImageBuilds.TickInterval, c.ImageBuilds.Backoff.Base, c.ImageBuilds.Backoff.Max,
		c.ImageBuilds.MaxRunning, c.ImageBuilds.ReconcileInterval, c.ImageBuilds.Template != nil, len(c.BuilderProbes.Servers), c.BuilderProbes.Interval, c.MCP)
}

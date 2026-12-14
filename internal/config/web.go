package config

import (
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/usage"
	"github.com/sperano/gordon/internal/webtiming"
)

// Web is the web mode's configuration. It serves the embedded app and,
// with a database URL, the app's API (internal/webapi), which answers
// only Owner.
type Web struct {
	ListenAddr    string
	AdminAddr     string
	LogLevel      slog.Level
	ShutdownGrace time.Duration
	// DatabaseURL is the web role's, "" while the API is off.
	DatabaseURL string
	// Owner is the routing configuration's policy.vikunja_owner, read
	// only with DatabaseURL: the one user the API answers.
	Owner string
	// Routing is the routing configuration, read with Owner: the
	// projects the API's createTask may name, and the agents, efforts and
	// ask lanes a new task's fields are checked against.
	Routing profile.Config
	// OnboardProject is the routing project whose agents onboard a
	// repository (the deployment's own): the new-project form creates
	// its onboarding task there. "" turns the form off.
	OnboardProject string
	// APIListenAddr is the token listener's address (GORDON_API_LISTEN_ADDR):
	// the API for native clients, authenticated by API tokens only. ""
	// (the default) serves no token listener, and the API mints no token.
	APIListenAddr string
	// APITrustedProxies are the proxies in front of the token listener
	// (the gateway's): failed authentications are charged to the client
	// they forward.
	APITrustedProxies intake.Proxies
	// FonderieURL is fonderie's base URL (GORDON_FONDERIE_URL): the API
	// relays its build queues. "" (the default) turns the builds off.
	FonderieURL string
	// FonderieTokenFile holds fonderie's API bearer token
	// (GORDON_FONDERIE_TOKEN_FILE), read at start and on every call.
	FonderieTokenFile string
	// UsageDir is where the deployment mounts the subscription accounts'
	// tokens (GORDON_ACCOUNT_USAGE_DIR, usage.Prober's Dir): the header
	// then shows each account's usage. "" (the default) asks no provider.
	UsageDir string
	// UsageEvery is how long a usage reading is reused
	// (GORDON_ACCOUNT_USAGE_EVERY), set with UsageDir only.
	UsageEvery time.Duration
	// CoreChoices and MemoryChoices are the worker's dispatch
	// configuration's core_labels and memory_labels
	// (GORDON_DISPATCH_CONFIG_FILE, optional here): the cores and memory
	// choices newTaskOptions lists. Empty while the file is unset.
	CoreChoices   map[string]int
	MemoryChoices map[string]string
	// DefaultCoreChoice and DefaultMemoryChoice are its default_cores and
	// default_memory: the choices a task's runs take without one of its
	// own, "" for none.
	DefaultCoreChoice   string
	DefaultMemoryChoice string
	// Pods is where the pods page reads the agents' pods; nil (the
	// default) turns the page off.
	Pods *Pods
	// SlowRequest is the duration from which a request (event streams
	// aside) is logged (GORDON_WEB_SLOW_REQUEST).
	SlowRequest time.Duration
}

// Pods is the pods page's Kubernetes read: the namespace, and the API
// server (GORDON_KELOS_API_URL, _TOKEN_FILE and _CA_FILE, the worker's
// names, in-cluster by default).
type Pods struct {
	Namespace string
	APIURL    string
	TokenFile string
	CAFile    string
}

// LoadWeb reads the web mode's configuration.
func LoadWeb(env Getenv) (Web, error) {
	r := &reader{env: env}
	c := Web{ListenAddr: r.str("GORDON_LISTEN_ADDR", DefaultListenAddr),
		AdminAddr:     r.str("GORDON_ADMIN_ADDR", DefaultAdminAddr),
		LogLevel:      r.logLevel(),
		ShutdownGrace: r.duration("GORDON_SHUTDOWN_GRACE", DefaultShutdownGrace),
		DatabaseURL:   r.secretFile("GORDON_DATABASE_URL_FILE"),
		SlowRequest:   r.duration("GORDON_WEB_SLOW_REQUEST", webtiming.DefaultSlow)}
	if c.DatabaseURL != "" {
		before := len(r.errs)
		c.Owner, c.Routing = r.webRouting()
		c.OnboardProject = r.onboardProject(c.Routing, len(r.errs) == before)
	}
	c.APIListenAddr, c.APITrustedProxies = r.tokenListener(c)
	c.FonderieURL, c.FonderieTokenFile = r.fonderie(c)
	c.UsageDir, c.UsageEvery = r.accountUsage(c)
	r.resourceChoices(&c)
	c.Pods = r.pods(c)
	return c, r.err()
}

// resourceChoices reads the cores and memory choices and their defaults
// from the worker's dispatch configuration into c, checked by the
// dispatch file's own Validate (its choices among them), not by the
// worker's step and wake checks; none while GORDON_DISPATCH_CONFIG_FILE
// is unset. It needs the database: the choices are the API's.
func (r *reader) resourceChoices(c *Web) {
	if r.str("GORDON_DISPATCH_CONFIG_FILE", "") == "" {
		return
	}
	if c.DatabaseURL == "" {
		r.fail("GORDON_DISPATCH_CONFIG_FILE needs GORDON_DATABASE_URL_FILE: its choices are the web API's")
		return
	}
	var d dispatch.Config
	if !r.jsonFile("GORDON_DISPATCH_CONFIG_FILE", &d) {
		return
	}
	if err := d.Validate(); err != nil {
		r.fail("GORDON_DISPATCH_CONFIG_FILE: %v", err)
		return
	}
	c.CoreChoices, c.MemoryChoices = d.CoreLabels, d.MemoryLabels
	c.DefaultCoreChoice, c.DefaultMemoryChoice = d.DefaultCores, d.DefaultMemory
}

// pods reads the pods page's namespace and API server: nil without
// GORDON_PODS_NAMESPACE. It needs the database: the pods are described
// from their runs' rows.
func (r *reader) pods(c Web) *Pods {
	ns := r.str("GORDON_PODS_NAMESPACE", "")
	if ns == "" {
		return nil
	}
	if c.DatabaseURL == "" {
		r.fail("GORDON_PODS_NAMESPACE needs GORDON_DATABASE_URL_FILE: the pods are served by the web API")
		return nil
	}
	return &Pods{Namespace: ns, APIURL: r.baseURL("GORDON_KELOS_API_URL", kelos.InClusterURL),
		TokenFile: r.str("GORDON_KELOS_TOKEN_FILE", kelos.InClusterTokenFile),
		CAFile:    r.str("GORDON_KELOS_CA_FILE", kelos.InClusterCAFile)}
}

// fonderie reads fonderie's URL and token file: both or neither, and
// only with the database (the builds are served by the API).
func (r *reader) fonderie(c Web) (string, string) {
	if r.str("GORDON_FONDERIE_URL", "") == "" {
		if r.str("GORDON_FONDERIE_TOKEN_FILE", "") != "" {
			r.fail("GORDON_FONDERIE_TOKEN_FILE needs GORDON_FONDERIE_URL")
		}
		return "", ""
	}
	u := r.optionalURL("GORDON_FONDERIE_URL")
	if c.DatabaseURL == "" {
		r.fail("GORDON_FONDERIE_URL needs GORDON_DATABASE_URL_FILE: the builds are served by the web API")
	}
	return u, r.requiredSecretFile("GORDON_FONDERIE_TOKEN_FILE")
}

// accountUsage reads the usage probe's token directory and reuse period.
// It needs the database: the accounts are the routing's, read with it.
func (r *reader) accountUsage(c Web) (string, time.Duration) {
	dir := r.str("GORDON_ACCOUNT_USAGE_DIR", "")
	if dir == "" {
		return "", 0
	}
	if c.DatabaseURL == "" {
		r.fail("GORDON_ACCOUNT_USAGE_DIR needs GORDON_DATABASE_URL_FILE: the accounts are the API's")
	}
	return dir, r.duration("GORDON_ACCOUNT_USAGE_EVERY", usage.DefaultEvery)
}

// tokenListener reads the token listener's address and its trusted
// proxies. It needs the database (the tokens are there) and an address
// of its own: the forward-auth listener must never answer a token, nor
// the token listener a forward-auth header.
func (r *reader) tokenListener(c Web) (string, intake.Proxies) {
	addr := r.str("GORDON_API_LISTEN_ADDR", "")
	proxies, err := intake.ParseProxies(r.str("GORDON_API_TRUSTED_PROXIES", ""))
	if err != nil {
		r.fail("GORDON_API_TRUSTED_PROXIES: %v", err)
	}
	switch {
	case addr == "":
	case c.DatabaseURL == "":
		r.fail("GORDON_API_LISTEN_ADDR needs GORDON_DATABASE_URL_FILE: the API tokens are in the database")
	case addr == c.ListenAddr || addr == c.AdminAddr:
		r.fail("GORDON_API_LISTEN_ADDR %q must differ from GORDON_LISTEN_ADDR and GORDON_ADMIN_ADDR", addr)
	}
	return addr, proxies
}

// onboardProject reads GORDON_ONBOARD_PROJECT, which must name a project
// of the routing configuration: a form whose task would be created
// nowhere is a misconfiguration, not a form turned off.
func (r *reader) onboardProject(routing profile.Config, loaded bool) string {
	name := r.str("GORDON_ONBOARD_PROJECT", "")
	// A routing file that did not load has its own error; one that
	// loaded with no project still cannot hold the form's.
	if name == "" || !loaded {
		return name
	}
	if _, ok := routing.ProjectNamed(name); !ok {
		r.fail("GORDON_ONBOARD_PROJECT: project %q is not in GORDON_ROUTING_CONFIG_FILE", name)
		return ""
	}
	return name
}

// webRouting reads the API's owner and the routing configuration,
// required with the database: without it the API would answer nobody.
func (r *reader) webRouting() (string, profile.Config) {
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE is required with GORDON_DATABASE_URL_FILE: the API answers its policy.vikunja_owner only")
		return "", profile.Config{}
	}
	routing := profile.Defaults()
	if !r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing) {
		return "", profile.Config{}
	}
	if routing.Policy.VikunjaOwner == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE: policy.vikunja_owner is empty: the API would answer nobody")
	}
	return routing.Policy.VikunjaOwner, routing
}

package config

import (
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/upstream"
)

func file(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func envOf(m map[string]string) Getenv { return func(k string) string { return m[k] } }

// readinessRouting is the routing file of workerEnv: the profiletest fixture with
// pr_readiness on, which the worker requires.
const readinessRouting = `{"policy":{"pr_readiness":true}}`

// workerEnv is the smallest environment a worker loads with: its reads,
// the dispatch configuration and every writer and reader its families
// need.
func workerEnv(t *testing.T) map[string]string {
	return map[string]string{
		"GORDON_DATABASE_URL_FILE":            file(t, "db", "postgres://worker:pw@db/gordon\n"),
		"GORDON_WORKER_ID":                    "worker-0",
		"GORDON_DISPATCH_CONFIG_FILE":         file(t, "dispatch.json", `{"version":"d-1","namespace":"kelos-agents"}`),
		"GORDON_ROUTING_CONFIG_FILE":          fixtureRouting(t, readinessRouting),
		"GORDON_GITHUB_APP_DIR":               "/var/run/github-app",
		"GORDON_READINESS_RECONCILE_INTERVAL": "1m",
		"GORDON_NTFY_URL":                     "https://ntfy.example/",
		"GORDON_NTFY_TOPIC":                   "pr-ready",
		"GORDON_NTFY_TOKEN_FILE":              file(t, "nt", "ntoken\n"),
	}
}

func TestWorkerDefaults(t *testing.T) {
	env := workerEnv(t)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.Deprecated != nil {
		t.Fatalf("deprecated settings %v, want none", c.Deprecated)
	}
	if c.DatabaseURL != "postgres://worker:pw@db/gordon" || c.GitHubAPIURL != DefaultGitHubAPIURL {
		t.Fatalf("database URL %q, GitHub API %q; want the file's content and the default", c.DatabaseURL, c.GitHubAPIURL)
	}
	if c.Concurrency != DefaultConcurrency || c.LeaseTTL != DefaultLeaseTTL || c.MaxAttempts != DefaultMaxAttempts ||
		c.Backoff.Base != DefaultRetryBase || c.Backoff.Max != DefaultRetryMax || c.ProjectLimit != DefaultProjectLimit ||
		c.ReconcileInterval != DefaultReconcileInterval || c.BodyRetention != DefaultBodyRetention ||
		c.DeadLetterRetention != 7*24*time.Hour ||
		c.AdminAddr != DefaultAdminAddr || c.LogLevel != slog.LevelInfo {
		t.Fatalf("defaults not applied: %+v", c)
	}
	if !reflect.DeepEqual(c.UpstreamLimit, map[string]int{upstream.ProviderTask: DefaultUpstreamLimit,
		upstream.ProviderGitHub: DefaultUpstreamLimit}) {
		t.Fatalf("upstream limits %v", c.UpstreamLimit)
	}
	if c.Routing.Version != profiletest.Defaults().Version {
		t.Fatal("routing defaults not applied")
	}
	if c.Kelos == nil {
		t.Fatal("Kelos not configured from the dispatch configuration")
	}
	if strings.Contains(c.String(), "pw") || strings.Contains(c.String(), "token") {
		t.Fatalf("String() leaks a secret: %s", c)
	}
}

func TestWorkerOverrides(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_UPSTREAM_LIMITS"] = "github=9, task=1"
	env["GORDON_RETRY_BASE"] = "1s"
	env["GORDON_RETRY_MAX"] = "3s"
	env["GORDON_LOG_LEVEL"] = "debug"
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"version":"custom-1","policy":{"pr_readiness":true}}`)
	env["GORDON_DISPATCH_CONFIG_FILE"] = file(t, "dispatch.json", `{"version":"d-1","namespace":"kelos-agents"}`)
	env["GORDON_KELOS_API_URL"] = "https://k8s.example:6443/"
	env["GORDON_KELOS_TOKEN_FILE"] = "/run/token"
	env["GORDON_KELOS_CA_FILE"] = "/run/ca.crt"
	env["GORDON_KELOS_BUSY_DELAY"] = "7s"
	env["GORDON_DEAD_LETTER_RETENTION"] = "36h"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.DeadLetterRetention != 36*time.Hour || !strings.Contains(c.String(), " retention=168h0m0s dead_letter_retention=36h0m0s ") {
		t.Fatalf("dead letter retention %s, String() %s; want 36h in both", c.DeadLetterRetention, c)
	}
	want := Kelos{Dispatch: dispatch.Config{Version: "d-1", Namespace: "kelos-agents"}, APIURL: "https://k8s.example:6443",
		TokenFile: "/run/token", CAFile: "/run/ca.crt", BusyDelay: 7 * time.Second}
	if c.Kelos == nil || !reflect.DeepEqual(*c.Kelos, want) {
		t.Fatalf("kelos %+v, want %+v", c.Kelos, want)
	}
	if !strings.Contains(c.String(), "dispatch=d-1 kelos=https://k8s.example:6443") {
		t.Fatalf("String() %s lacks the dispatch version and Kelos URL", c)
	}
	if !reflect.DeepEqual(c.UpstreamLimit, map[string]int{"github": 9, "task": 1}) ||
		c.Backoff.Base != time.Second || c.Backoff.Max != 3*time.Second || c.LogLevel != slog.LevelDebug ||
		c.Routing.Version != "custom-1" {
		t.Fatalf("overrides not applied: %+v", c)
	}
}

func TestWorkerRefusesANonPositiveDeadLetterRetention(t *testing.T) {
	for _, v := range []string{"0s", "-1s"} {
		env := workerEnv(t)
		env["GORDON_DEAD_LETTER_RETENTION"] = v
		_, err := LoadWorker(envOf(env))
		want := `GORDON_DEAD_LETTER_RETENTION="` + v + `": want a positive duration such as 30s`
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: error %v, want it to hold %q", v, err, want)
		}
	}
}

func TestWorkerRefusesUnknownAutoAssignVariant(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t,
		`{"projects":[{"name":"hollingsworth","auto_assign_variant":"missing"}]}`)
	_, err := LoadWorker(envOf(env))
	if err == nil || !strings.Contains(err.Error(), `project hollingsworth: auto_assign_variant "missing" is not in variants`) {
		t.Fatalf("error %v", err)
	}
}

func TestWorkerRefusesTheGlobalChatProject(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"projects":[{"name":"global"}]}`)
	_, err := LoadWorker(envOf(env))
	const want = `GORDON_ROUTING_CONFIG_FILE: project "global": the name is reserved for the global chat task`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error %v, want it to hold %q", err, want)
	}
}

func TestWorkerOpsMode(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"ops_profile":"cluster-operator",`+
		`"profiles":{"cluster-operator":{"service_account":"kelos-cluster-operator",`+
		`"capabilities":["github-write","github-readonly","cluster-read","cluster-write"]}},`+
		`"policy":{"pr_readiness":true,"ops_label":"ops","ops_owner":"eric","ops_projects":["hollingsworth"]}}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if om, _ := c.Routing.OpsMode(profile.ModeOps); !om.Covers("hollingsworth") || om.LegacyLabel != "ops" ||
		om.LegacyOwner != "eric" || om.Profile != "cluster-operator" {
		t.Fatalf("ops mode %+v", om)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true,"ops_label":"ops"}}`)
	if _, err := LoadWorker(envOf(env)); err != nil {
		t.Fatalf("a retired ops_label without an owner: %v", err)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"ops_label":"ops","ops_projects":["hollingsworth"]}}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: ops_profile is required with policy ops_projects") {
		t.Fatalf("ops without a profile: %v", err)
	}
}

// TestWorkerAWSApplyMode: the aws-apply keys load beside the ops ones,
// and a broken aws-apply mode stops the worker.
func TestWorkerAWSApplyMode(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"aws_apply_profile":"aws-apply-operator",`+
		`"profiles":{"aws-apply-operator":{"service_account":"kelos-aws-apply",`+
		`"capabilities":["github-write","github-readonly","aws-apply"]}},`+
		`"policy":{"pr_readiness":true,"aws_apply_label":"aws-apply","aws_apply_owner":"eric","aws_apply_projects":["hollingsworth"]}}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	om, _ := c.Routing.OpsMode(profile.ModeAWSApply)
	if om.LegacyLabel != "aws-apply" || !om.Covers("hollingsworth") || om.LegacyOwner != "eric" || om.Profile != "aws-apply-operator" {
		t.Fatalf("aws-apply mode %+v", om)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"aws_apply_label":"aws-apply","aws_apply_projects":["hollingsworth"]}}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: aws_apply_profile is required with policy aws_apply_projects") {
		t.Fatalf("aws-apply without a profile: %v", err)
	}
}

// TestWorkerAnsibleApplyMode: the ansible-apply keys load beside the ops
// and aws-apply ones, and a broken ansible-apply mode stops the worker.
func TestWorkerAnsibleApplyMode(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"ansible_apply_profile":"ansible-apply-operator",`+
		`"profiles":{"ansible-apply-operator":{"service_account":"kelos-ansible-apply",`+
		`"capabilities":["github-write","github-readonly","ansible-apply"]}},`+
		`"policy":{"pr_readiness":true,"ansible_apply_label":"ansible-apply","ansible_apply_owner":"eric","ansible_apply_projects":["hollingsworth"]}}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	om, _ := c.Routing.OpsMode(profile.ModeAnsibleApply)
	if om.LegacyLabel != "ansible-apply" || !om.Covers("hollingsworth") || om.LegacyOwner != "eric" || om.Profile != "ansible-apply-operator" {
		t.Fatalf("ansible-apply mode %+v", om)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"ansible_apply_label":"ansible-apply","ansible_apply_projects":["hollingsworth"]}}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: ansible_apply_profile is required with policy ansible_apply_projects") {
		t.Fatalf("ansible-apply without a profile: %v", err)
	}
}

// The task provider's limit is still read under its old name, vikunja.
func TestUpstreamLimitsLegacyVikunja(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_UPSTREAM_LIMITS"] = "vikunja=2"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{upstream.ProviderTask: 2, upstream.ProviderGitHub: DefaultUpstreamLimit}
	if !reflect.DeepEqual(c.UpstreamLimit, want) {
		t.Fatalf("upstream limits %v, want %v", c.UpstreamLimit, want)
	}
}

func TestWorkerRefusals(t *testing.T) {
	cases := map[string]struct {
		set  map[string]string
		want string
	}{
		"missing database": {map[string]string{"GORDON_DATABASE_URL_FILE": ""}, "GORDON_DATABASE_URL_FILE is required"},
		"bad duration":     {map[string]string{"GORDON_LEASE_TTL": "soon"}, `GORDON_LEASE_TTL="soon"`},
		"zero concurrency": {map[string]string{"GORDON_WORKER_CONCURRENCY": "0"}, `GORDON_WORKER_CONCURRENCY="0"`},
		"unknown provider": {map[string]string{"GORDON_UPSTREAM_LIMITS": "gitlab=2"}, `"gitlab=2"`},
		"zero limit":       {map[string]string{"GORDON_UPSTREAM_LIMITS": "task=0"}, `"task=0": want task=<n>,github=<n> with n >= 1`},
		"legacy zero":      {map[string]string{"GORDON_UPSTREAM_LIMITS": "vikunja=0"}, `"vikunja=0": want task=<n>`},
		"limit without n":  {map[string]string{"GORDON_UPSTREAM_LIMITS": "github"}, `"github": want task=<n>`},
		"legacy and task":  {map[string]string{"GORDON_UPSTREAM_LIMITS": "vikunja=2,task=3"}, "GORDON_UPSTREAM_LIMITS: task given twice"},
		"provider twice":   {map[string]string{"GORDON_UPSTREAM_LIMITS": "github=2,github=9"}, "GORDON_UPSTREAM_LIMITS: github given twice"},
		"zero lease":       {map[string]string{"GORDON_LEASE_TTL": "0s"}, `GORDON_LEASE_TTL="0s"`},
		"trailing json":    {map[string]string{"GORDON_ROUTING_CONFIG_FILE": "TRAILING"}, "content after the JSON value"},
		"null json":        {map[string]string{"GORDON_ROUTING_CONFIG_FILE": "NULL"}, "null is not a configuration"},
		"root github url":  {map[string]string{"GORDON_GITHUB_API_URL": "/"}, `GORDON_GITHUB_API_URL="": want an http or https URL`},
		"no scheme":        {map[string]string{"GORDON_GITHUB_API_URL": "api.github.com"}, `GORDON_GITHUB_API_URL="api.github.com"`},
		"ftp url":          {map[string]string{"GORDON_GITHUB_API_URL": "ftp://github"}, `GORDON_GITHUB_API_URL="ftp://github"`},
		"url with query":   {map[string]string{"GORDON_GITHUB_API_URL": "https://v/api/v1?x=1"}, "GORDON_GITHUB_API_URL: want a base URL without a query or fragment"},
		"url with bare ?":  {map[string]string{"GORDON_GITHUB_API_URL": "https://v/api/v1?"}, "without a query or fragment"},
		"url fragment":     {map[string]string{"GORDON_GITHUB_API_URL": "https://api.github.com#top"}, "GORDON_GITHUB_API_URL: want a base URL without a query or fragment"},
		"url bare #":       {map[string]string{"GORDON_GITHUB_API_URL": "https://api.github.com#"}, "without a query or fragment"},
		"backoff inverted": {map[string]string{"GORDON_RETRY_BASE": "1m", "GORDON_RETRY_MAX": "1s"}, "below GORDON_RETRY_BASE"},
		"lease too short":  {map[string]string{"GORDON_LEASE_TTL": "5s"}, "must exceed GORDON_UPSTREAM_TIMEOUT"},
		"bad log level":    {map[string]string{"GORDON_LOG_LEVEL": "loud"}, "GORDON_LOG_LEVEL"},
		"unknown field":    {map[string]string{"GORDON_ROUTING_CONFIG_FILE": "ROUTING"}, "unknown field"},
		"no routing file": {map[string]string{"GORDON_ROUTING_CONFIG_FILE": ""},
			"GORDON_ROUTING_CONFIG_FILE is required: the worker routes from it alone"},
		"partial routing": {map[string]string{"GORDON_ROUTING_CONFIG_FILE": "PARTIAL"},
			"GORDON_ROUTING_CONFIG_FILE: runners is required"},
		"no dispatch": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": ""}, "GORDON_DISPATCH_CONFIG_FILE is required"},
		"dispatch namespace": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": "DISPATCH_NS"},
			`namespace "default", want "kelos-agents"`},
		"dispatch unknown field": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": "DISPATCH_FIELD"}, `unknown field "namespaec"`},
		"bad kelos url": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": "DISPATCH", "GORDON_KELOS_API_URL": "k8s"},
			`GORDON_KELOS_API_URL="k8s"`},
		"kelos url userinfo": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": "DISPATCH",
			"GORDON_KELOS_API_URL": "https://admin:hunter2@k8s:6443"}, "GORDON_KELOS_API_URL: want a URL without user information"},
		"github url userinfo": {map[string]string{"GORDON_GITHUB_API_URL": "https://bot@v/api/v1"},
			"GORDON_GITHUB_API_URL: want a URL without user information"},
		"userinfo, wrong scheme": {map[string]string{"GORDON_GITHUB_API_URL": "ftp://admin:hunter2@v"},
			"GORDON_GITHUB_API_URL: want a URL without user information"},
		"userinfo, no host": {map[string]string{"GORDON_GITHUB_API_URL": "https://admin:hunter2@"},
			"GORDON_GITHUB_API_URL: want a URL without user information"},
		"userinfo, no scheme": {map[string]string{"GORDON_GITHUB_API_URL": "admin:hunter2@v"},
			"GORDON_GITHUB_API_URL: want an http or https URL with a host"},
		"userinfo, no scheme or port": {map[string]string{"GORDON_GITHUB_API_URL": "admin:hunter2@api.github.com"},
			"GORDON_GITHUB_API_URL: want an http or https URL with a host"},
		"secret in query": {map[string]string{"GORDON_GITHUB_API_URL": "https://v/api/v1?sig=hunter2"},
			"GORDON_GITHUB_API_URL: want a base URL without a query or fragment"},
		"secret in fragment": {map[string]string{"GORDON_GITHUB_API_URL": "https://api.github.com#t=hunter2"},
			"GORDON_GITHUB_API_URL: want a base URL without a query or fragment"},
		"at sign in query": {map[string]string{"GORDON_GITHUB_API_URL": "https://v/api/v1?u=admin:hunter2@x"},
			"GORDON_GITHUB_API_URL: want a base URL without a query or fragment"},
		"userinfo, unparseable": {map[string]string{"GORDON_GITHUB_API_URL": "https://admin:hunter2@v:port"},
			"GORDON_GITHUB_API_URL: want an http or https URL with a host"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			for k, v := range tc.set {
				switch v {
				case "EMPTY":
					v = file(t, "empty", "\n")
				case "BLANK":
					v = file(t, "blank", "   \t  \n")
				case "ROUTING":
					v = file(t, "r.json", `{"versoin":"x"}`)
				case "PARTIAL":
					v = file(t, "p.json", `{"version":"v1","policy":{"pr_readiness":true}}`)
				case "NULL":
					v = file(t, "n.json", " null\n")
				case "DISPATCH":
					v = file(t, "d.json", `{"version":"d-1","namespace":"kelos-agents"}`)
				case "DISPATCH_NS":
					v = file(t, "d.json", `{"version":"d-1","namespace":"default"}`)
				case "DISPATCH_FIELD":
					v = file(t, "d.json", `{"namespaec":"kelos-agents"}`)
				case "TRAILING":
					v = file(t, "t.json", `{"version":"a"} {"version":"b"}`)
				}
				env[k] = v
			}
			_, err := LoadWorker(envOf(env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadWorker = %v, want an error containing %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("LoadWorker = %v: the URL's password reached the error", err)
			}
		})
	}
}

func TestReceiver(t *testing.T) {
	key := file(t, "vk", "k")
	env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://r@db/g"),
		"GORDON_GITHUB_KEY_FILE": key, "GORDON_MAX_IN_FLIGHT": "8"}
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.KeyFiles, map[event.Source]string{event.SourceGitHub: key}) || c.MaxInFlight != 8 ||
		c.MaxInFlightBytes != DefaultMaxInFlightBytes || c.RequestDeadline != DefaultRequestDeadline || c.ShutdownGrace != DefaultShutdownGrace ||
		c.ListenAddr != DefaultListenAddr || len(c.TrustedProxies) != 0 {
		t.Fatalf("receiver config %+v", c)
	}
	over := maps.Clone(env)
	over["GORDON_REQUEST_DEADLINE"], over["GORDON_SHUTDOWN_GRACE"] = "7s", "3s"
	over["GORDON_TRUSTED_PROXIES"] = "10.42.0.0/16,192.0.2.7"
	over["GORDON_MAX_IN_FLIGHT_BYTES"] = "33554432"
	if c, err = LoadReceiver(envOf(over)); err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16"), netip.MustParsePrefix("192.0.2.7/32")}
	if c.RequestDeadline != 7*time.Second || c.ShutdownGrace != 3*time.Second || c.MaxInFlightBytes != 32<<20 ||
		!reflect.DeepEqual([]netip.Prefix(c.TrustedProxies), want) {
		t.Fatalf("receiver overrides %+v", c)
	}
	least := maps.Clone(env)
	least["GORDON_MAX_IN_FLIGHT_BYTES"] = "26214400"
	if c, err = LoadReceiver(envOf(least)); err != nil || c.MaxInFlightBytes != 26214400 {
		t.Fatalf("budget at the largest body: LoadReceiver = %+v, %v; want 26214400 accepted", c, err)
	}
	for name, tc := range map[string]struct{ k, v, want string }{
		"zero in flight": {"GORDON_MAX_IN_FLIGHT", "0", `GORDON_MAX_IN_FLIGHT="0"`},
		"budget under the largest body": {"GORDON_MAX_IN_FLIGHT_BYTES", "26214399",
			`GORDON_MAX_IN_FLIGHT_BYTES="26214399": want an integer >= 26214400`},
		"bad proxy":      {"GORDON_TRUSTED_PROXIES", "10.0.0.0/33", "GORDON_TRUSTED_PROXIES"},
		"empty key file": {"GORDON_GITHUB_KEY_FILE", "EMPTY", " is empty"},
		"key directory":  {"GORDON_GITHUB_KEY_FILE", "DIR", "GORDON_GITHUB_KEY_FILE: read "},
	} {
		bad := maps.Clone(env)
		switch tc.v {
		case "EMPTY":
			bad[tc.k] = file(t, "empty-key", "\r\n")
		case "DIR":
			bad[tc.k] = t.TempDir()
		default:
			bad[tc.k] = tc.v
		}
		if _, err := LoadReceiver(envOf(bad)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: LoadReceiver = %v, want an error containing %q", name, err, tc.want)
		}
	}
	delete(env, "GORDON_GITHUB_KEY_FILE")
	if _, err := LoadReceiver(envOf(env)); err == nil ||
		!strings.Contains(err.Error(), "no source key file set (GORDON_GITHUB_KEY_FILE, ...)") {
		t.Fatalf("LoadReceiver without keys = %v", err)
	}
	env["GORDON_GITHUB_KEY_FILE"] = "/nonexistent"
	if _, err := LoadReceiver(envOf(env)); err == nil || !strings.Contains(err.Error(), "GORDON_GITHUB_KEY_FILE") {
		t.Fatalf("LoadReceiver with a missing key file = %v", err)
	}
}

func TestMigrate(t *testing.T) {
	env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://owner@db/g"),
		"GORDON_RECEIVER_ROLE": "gordon_receiver", "GORDON_WORKER_ROLE": "gordon_worker", "GORDON_WEB_ROLE": "gordon_web"}
	c, err := LoadMigrate(envOf(env))
	if err != nil || c.ReceiverRole != "gordon_receiver" || c.WorkerRole != "gordon_worker" || c.WebRole != "gordon_web" ||
		c.DatabaseURL != "postgres://owner@db/g" {
		t.Fatalf("LoadMigrate = %+v, %v", c, err)
	}
}

func TestWorkerKelosDefaults(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Kelos == nil || c.Kelos.APIURL != kelos.InClusterURL || c.Kelos.TokenFile != kelos.InClusterTokenFile ||
		c.Kelos.CAFile != kelos.InClusterCAFile || c.Kelos.BusyDelay != DefaultBusyDelay {
		t.Fatalf("kelos defaults %+v", c.Kelos)
	}
}

func TestLoadWorkerWithInvalidDispatchConfigNamesOnlyTheFile(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_DISPATCH_CONFIG_FILE"] = file(t, "d.json", `{"version":"d-1","namespace":"default"}`)
	_, err := LoadWorker(envOf(env))
	if err == nil || !strings.Contains(err.Error(), `namespace "default"`) ||
		strings.Contains(err.Error(), "GORDON_DISPATCH_CONFIG_FILE is required") {
		t.Fatalf("LoadWorker = %v, want the dispatch file's error alone", err)
	}
}

// TestWorkerImplicitRequests: the routing file's policy key
// implicit_requests turns implicit owner requests on; without it they
// stay off.
func TestWorkerImplicitRequests(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true,"implicit_requests":true}}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Routing.Policy.ImplicitRequests {
		t.Errorf("implicit_requests true decoded as off")
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true}}`)
	if c, err = LoadWorker(envOf(env)); err != nil {
		t.Fatal(err)
	}
	if c.Routing.Policy.ImplicitRequests {
		t.Errorf("implicit requests on without the key")
	}
}

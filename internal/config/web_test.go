package config

import (
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/usage"
	"github.com/sperano/gordon/internal/webtiming"
)

func TestLoadWebDefaults(t *testing.T) {
	c, err := LoadWeb(envOf(nil))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := Web{ListenAddr: DefaultListenAddr, AdminAddr: DefaultAdminAddr, LogLevel: slog.LevelInfo,
		ShutdownGrace: DefaultShutdownGrace, SlowRequest: webtiming.DefaultSlow}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("LoadWeb() = %+v, want %+v", c, want)
	}
}

func TestLoadWebReadsItsSettings(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_LISTEN_ADDR": ":8081", "GORDON_ADMIN_ADDR": ":9091",
		"GORDON_LOG_LEVEL": "debug", "GORDON_SHUTDOWN_GRACE": "5s", "GORDON_WEB_SLOW_REQUEST": "250ms"}))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := Web{ListenAddr: ":8081", AdminAddr: ":9091", LogLevel: slog.LevelDebug, ShutdownGrace: 5 * time.Second,
		SlowRequest: 250 * time.Millisecond}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("LoadWeb() = %+v, want %+v", c, want)
	}
}

func TestLoadWebReportsEveryProblem(t *testing.T) {
	_, err := LoadWeb(envOf(map[string]string{"GORDON_LOG_LEVEL": "loud", "GORDON_SHUTDOWN_GRACE": "soon",
		"GORDON_WEB_SLOW_REQUEST": "0s"}))
	want := "GORDON_LOG_LEVEL: log level \"loud\": want debug, info, warn or error\n" +
		"GORDON_SHUTDOWN_GRACE=\"soon\": want a positive duration such as 30s\n" +
		"GORDON_WEB_SLOW_REQUEST=\"0s\": want a positive duration such as 30s"
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

func TestLoadWebNeedsNoDatabase(t *testing.T) {
	// The other modes refuse to start without one; web serves the app
	// without its API.
	if _, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": ""})); err != nil {
		t.Fatalf("LoadWeb without a database URL: %v", err)
	}
}

func TestLoadWebWithADatabaseReadsTheOwner(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g\n"),
		"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{"policy": {"owner": "alice"}}`)}))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	if c.DatabaseURL != "postgres://web@db/g" || c.Owner != "alice" {
		t.Fatalf("LoadWeb() database %q owner %q, want postgres://web@db/g and alice", c.DatabaseURL, c.Owner)
	}
}

// TestLoadWebReadsTheRouting: the API gets the routing configuration
// (its projects, and the fixture's agents a new task is checked against),
// and none without a database.
func TestLoadWebReadsTheRouting(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t,
			`{"projects": [{"name": "gordon", "id": 7, "ask_session": {"name": "ask-gordon", "variant": "claude-fable"},
				"fan_out_sessions": [{"name": "b", "variant": "gpt-sol"}]},
				{"name": "wiki", "id": 8, "parallel_subtasks": true}]}`)}))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	gordon, ok := c.Routing.ProjectNamed("gordon")
	wiki, okWiki := c.Routing.ProjectNamed("wiki")
	if len(c.Routing.Projects) != 2 || !ok || !okWiki || gordon.AskSession == nil || gordon.AskSession.Name != "ask-gordon" {
		t.Fatalf("LoadWeb() projects %+v; want gordon, with its ask session, and wiki", c.Routing.Projects)
	}
	if !wiki.ParallelSubtasks || gordon.ParallelSubtasks || !gordon.FansOut() || wiki.FansOut() {
		t.Fatalf("LoadWeb() projects %+v; want wiki parallel and gordon fanning out", c.Routing.Projects)
	}
	if !c.Routing.IsAgent("claude-fable") {
		t.Fatalf("LoadWeb() variants %v, want the fixture's agents", c.Routing.Variants)
	}
	none, err := LoadWeb(envOf(map[string]string{"GORDON_ROUTING_CONFIG_FILE": "/nonexistent"}))
	if err != nil || len(none.Routing.Projects) != 0 || len(none.Routing.Variants) != 0 {
		t.Fatalf("LoadWeb() without a database: routing %+v, %v; want none", none.Routing, err)
	}
}

// TestLoadWebRefusesAnIncompleteRoutingFile: the routing file is decoded
// onto an empty configuration, so one lacking a required key stops the
// mode instead of taking a built-in value.
func TestLoadWebRefusesAnIncompleteRoutingFile(t *testing.T) {
	_, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": file(t, "routing", `{"version": "v1"}`)}))
	if want := "GORDON_ROUTING_CONFIG_FILE: runners is required"; err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

func TestLoadWebWithoutADatabaseIgnoresTheRouting(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_ROUTING_CONFIG_FILE": "/nonexistent"}))
	if err != nil || c.Owner != "" || c.DatabaseURL != "" {
		t.Fatalf("LoadWeb() = %+v, %v; want no database, no owner, no error", c, err)
	}
}

func TestLoadWebRefusesAnAPIWithoutAnOwner(t *testing.T) {
	cases := map[string]struct{ routing, want string }{
		"no routing file": {"", "GORDON_ROUTING_CONFIG_FILE is required with GORDON_DATABASE_URL_FILE: " +
			"the API answers its policy.owner only"},
		"empty owner": {`{"policy": {"owner": ""}}`, "GORDON_ROUTING_CONFIG_FILE: policy owner is required"},
	}
	for name, tc := range cases {
		env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g")}
		if tc.routing != "" {
			env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, tc.routing)
		}
		if _, err := LoadWeb(envOf(env)); err == nil || err.Error() != tc.want {
			t.Errorf("%s: LoadWeb() error = %v, want %q", name, err, tc.want)
		}
	}
}

func TestLoadWebRefusesABadRoutingFile(t *testing.T) {
	path := file(t, "routing", `{"policy": {"nope": 1}}`)
	_, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": path}))
	want := "GORDON_ROUTING_CONFIG_FILE: " + path + `: json: unknown field "nope"`
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

func TestLoadWebRefusesAnEmptyDatabaseURL(t *testing.T) {
	path := file(t, "db", "\n")
	if _, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": path})); err == nil ||
		err.Error() != "GORDON_DATABASE_URL_FILE: "+path+" is empty" {
		t.Fatalf("LoadWeb() error = %v, want the empty file named", err)
	}
}

// TestLoadWebReadsTheOnboardProject: the new-project form's project is a
// project of the routing file; none turns the form off, and one the file
// lacks stops the mode.
func TestLoadWebReadsTheOnboardProject(t *testing.T) {
	env := func(project string) Getenv {
		return envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
			"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{"projects": [{"name": "homelab", "id": 7}]}`),
			"GORDON_ONBOARD_PROJECT":     project})
	}
	for _, name := range []string{"", "homelab"} {
		if c, err := LoadWeb(env(name)); err != nil || c.OnboardProject != name {
			t.Errorf("LoadWeb with onboard project %q = %q, %v", name, c.OnboardProject, err)
		}
	}
	_, err := LoadWeb(env("nowhere"))
	want := `GORDON_ONBOARD_PROJECT: project "nowhere" is not in GORDON_ROUTING_CONFIG_FILE`
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb with an unconfigured onboard project = %v, want %s", err, want)
	}
	// A routing file with no project is refused itself: the form's
	// project is not checked against it.
	_, err = LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{"projects": []}`), "GORDON_ONBOARD_PROJECT": "nowhere"}))
	if want := "GORDON_ROUTING_CONFIG_FILE: projects is required"; err == nil || err.Error() != want {
		t.Fatalf("LoadWeb with no project = %v, want %s", err, want)
	}
	// Without a database the API is off, and the form with it.
	if c, err := LoadWeb(envOf(map[string]string{"GORDON_ONBOARD_PROJECT": "nowhere"})); err != nil || c.OnboardProject != "" {
		t.Fatalf("LoadWeb without a database = %q, %v; want no onboard project", c.OnboardProject, err)
	}
}

// TestLoadWebTokenListener: off by default; with the database, its own
// address and its trusted proxies.
func TestLoadWebTokenListener(t *testing.T) {
	db := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{"policy": {"owner": "alice"}}`)}
	c, err := LoadWeb(envOf(db))
	if err != nil || c.APIListenAddr != "" || c.APITrustedProxies != nil {
		t.Fatalf("LoadWeb() = %q %v, %v; want no token listener by default", c.APIListenAddr, c.APITrustedProxies, err)
	}
	db["GORDON_API_LISTEN_ADDR"] = ":8083"
	db["GORDON_API_TRUSTED_PROXIES"] = "10.42.0.0/16, 10.43.0.7"
	c, err = LoadWeb(envOf(db))
	if err != nil || c.APIListenAddr != ":8083" || len(c.APITrustedProxies) != 2 {
		t.Fatalf("LoadWeb() = %q %v, %v; want :8083 behind two proxies", c.APIListenAddr, c.APITrustedProxies, err)
	}
}

func TestLoadWebRefusesABadTokenListener(t *testing.T) {
	db := file(t, "db", "postgres://web@db/g")
	routing := fixtureRouting(t, `{"policy": {"owner": "alice"}}`)
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no database": {map[string]string{"GORDON_API_LISTEN_ADDR": ":8083"},
			"GORDON_API_LISTEN_ADDR needs GORDON_DATABASE_URL_FILE: the API tokens are in the database"},
		"the web listener's": {map[string]string{"GORDON_DATABASE_URL_FILE": db, "GORDON_ROUTING_CONFIG_FILE": routing,
			"GORDON_API_LISTEN_ADDR": DefaultListenAddr},
			`GORDON_API_LISTEN_ADDR ":8080" must differ from GORDON_LISTEN_ADDR and GORDON_ADMIN_ADDR`},
		"the admin listener's": {map[string]string{"GORDON_DATABASE_URL_FILE": db, "GORDON_ROUTING_CONFIG_FILE": routing,
			"GORDON_API_LISTEN_ADDR": DefaultAdminAddr},
			`GORDON_API_LISTEN_ADDR ":9090" must differ from GORDON_LISTEN_ADDR and GORDON_ADMIN_ADDR`},
		"bad proxies": {map[string]string{"GORDON_API_TRUSTED_PROXIES": "gateway"},
			`GORDON_API_TRUSTED_PROXIES: ParseAddr("gateway"): unable to parse IP`},
	} {
		if _, err := LoadWeb(envOf(c.env)); err == nil || err.Error() != c.want {
			t.Errorf("%s: LoadWeb() error = %v, want %q", name, err, c.want)
		}
	}
}

func TestLoadWebReadsTheAccountUsage(t *testing.T) {
	env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{}`), "GORDON_ACCOUNT_USAGE_DIR": "/var/run/accounts"}
	c, err := LoadWeb(envOf(env))
	if err != nil || c.UsageDir != "/var/run/accounts" || c.UsageEvery != usage.DefaultEvery {
		t.Fatalf("LoadWeb() usage %q every %s, %v; want /var/run/accounts every %s", c.UsageDir, c.UsageEvery, err, usage.DefaultEvery)
	}
	env["GORDON_ACCOUNT_USAGE_EVERY"] = "90s"
	if c, err = LoadWeb(envOf(env)); err != nil || c.UsageEvery != 90*time.Second {
		t.Fatalf("LoadWeb() every %s, %v; want 1m30s", c.UsageEvery, err)
	}
	env["GORDON_ACCOUNT_USAGE_EVERY"] = "0s"
	want := `GORDON_ACCOUNT_USAGE_EVERY="0s": want a positive duration such as 30s`
	if _, err = LoadWeb(envOf(env)); err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

func TestLoadWebIgnoresTheUsageEveryWithoutADirectory(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_ACCOUNT_USAGE_EVERY": "soon"}))
	if err != nil || c.UsageDir != "" || c.UsageEvery != 0 {
		t.Fatalf("LoadWeb() usage %q every %s, %v; want off", c.UsageDir, c.UsageEvery, err)
	}
}

func TestLoadWebRefusesTheAccountUsageWithoutADatabase(t *testing.T) {
	_, err := LoadWeb(envOf(map[string]string{"GORDON_ACCOUNT_USAGE_DIR": "/var/run/accounts"}))
	want := "GORDON_ACCOUNT_USAGE_DIR needs GORDON_DATABASE_URL_FILE: the accounts are the API's"
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

// TestLoadWebReadsTheResourceChoices: with the database, the worker's
// dispatch file gives the API its cores and memory choices; without the
// file it has none.
func TestLoadWebReadsTheResourceChoices(t *testing.T) {
	for name, keys := range map[string][2]string{"new names": {"core_choices", "memory_choices"},
		"former names": {"core_labels", "memory_labels"}} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
				"GORDON_ROUTING_CONFIG_FILE": fixtureRouting(t, `{}`),
				"GORDON_DISPATCH_CONFIG_FILE": file(t, "dispatch.json", `{"version":"d-1","namespace":"kelos-agents",
					"`+keys[0]+`":{"cores:8":8},"`+keys[1]+`":{"memory:16":"16Gi"},
					"default_cores":"cores:8","default_memory":"memory:16"}`)}
			c, err := LoadWeb(envOf(env))
			if err != nil {
				t.Fatalf("LoadWeb: %v", err)
			}
			if !reflect.DeepEqual(c.CoreChoices, map[string]int{"cores:8": 8}) ||
				!reflect.DeepEqual(c.MemoryChoices, map[string]string{"memory:16": "16Gi"}) {
				t.Fatalf("LoadWeb() choices %v %v, want cores:8 and memory:16", c.CoreChoices, c.MemoryChoices)
			}
			if c.DefaultCoreChoice != "cores:8" || c.DefaultMemoryChoice != "memory:16" {
				t.Fatalf("LoadWeb() defaults %q %q, want cores:8 and memory:16", c.DefaultCoreChoice, c.DefaultMemoryChoice)
			}
			delete(env, "GORDON_DISPATCH_CONFIG_FILE")
			none, err := LoadWeb(envOf(env))
			if err != nil || none.CoreChoices != nil || none.MemoryChoices != nil || none.DefaultCoreChoice != "" || none.DefaultMemoryChoice != "" {
				t.Fatalf("LoadWeb() without the file: choices %v %v, %v; want none", none.CoreChoices, none.MemoryChoices, err)
			}
		})
	}
}

// TestLoadWebRefusesABadDispatchFile: the dispatch file is refused as
// the worker refuses it (unknown fields, both names of a choice field, a
// configuration Validate refuses), and without a database.
func TestLoadWebRefusesABadDispatchFile(t *testing.T) {
	unknown := file(t, "unknown.json", `{"nope":1}`)
	both := file(t, "both.json", `{"version":"d-1","namespace":"kelos-agents","core_choices":{"cores:2":2},"core_labels":{"cores:2":2}}`)
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"unknown field": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": unknown},
			"GORDON_DISPATCH_CONFIG_FILE: " + unknown + `: json: unknown field "nope"`},
		"invalid choice": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": file(t, "invalid.json",
			`{"version":"d-1","namespace":"kelos-agents","memory_choices":{"memory:half":"0.5"}}`)},
			`GORDON_DISPATCH_CONFIG_FILE: dispatch config: memory choice "memory:half" has memory "0.5", ` +
				"want a positive whole number of bytes as a Kubernetes quantity"},
		"both names of a field": {map[string]string{"GORDON_DISPATCH_CONFIG_FILE": both},
			"GORDON_DISPATCH_CONFIG_FILE: " + both + ": dispatch config: core_choices and its former name core_labels are both set"},
	}
	for name, tc := range cases {
		tc.env["GORDON_DATABASE_URL_FILE"] = file(t, "db", "postgres://web@db/g")
		tc.env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{}`)
		if _, err := LoadWeb(envOf(tc.env)); err == nil || err.Error() != tc.want {
			t.Errorf("%s: LoadWeb() error = %v, want %q", name, err, tc.want)
		}
	}
	_, err := LoadWeb(envOf(map[string]string{"GORDON_DISPATCH_CONFIG_FILE": unknown}))
	if want := "GORDON_DISPATCH_CONFIG_FILE needs GORDON_DATABASE_URL_FILE: its choices are the web API's"; err == nil ||
		err.Error() != want {
		t.Errorf("without a database: LoadWeb() error = %v, want %q", err, want)
	}
}

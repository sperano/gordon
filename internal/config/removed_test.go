package config

import (
	"slices"
	"strings"
	"testing"
)

// TestWorkerRequiresItsWriters: Gordon executes every family, so the
// worker refuses to start without what their writes and reads need.
func TestWorkerRequiresItsWriters(t *testing.T) {
	cases := map[string]string{
		"GORDON_DISPATCH_CONFIG_FILE":     "GORDON_DISPATCH_CONFIG_FILE is required: nothing could be submitted",
		"GORDON_VIKUNJA_WRITE_TOKEN_FILE": "GORDON_VIKUNJA_WRITE_TOKEN_FILE is required: Gordon's Vikunja writes need it",
		"GORDON_GITHUB_APP_DIR":           "GORDON_GITHUB_APP_DIR is required: Gordon's GitHub writes and reads need it",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			delete(env, name)
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("LoadWorker = %v, want %q", err, want)
			}
		})
	}
}

// TestWorkerIgnoresRemovedSettings: a deployment still setting shadow
// mode, the ownership table, the read-only GitHub token or the cost
// notices' Sillage API and pacing, whatever their values (neither file is
// even opened), starts and lists them as deprecated.
func TestWorkerIgnoresRemovedSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"previous chart": {"GORDON_SHADOW": "false", "GORDON_OWNERSHIP_FILE": file(t, "o.json",
			`{"rules":[{"project":"*","family":"pr-review","owner":"gordon","evidence":["replay-parity"]}]}`)},
		"shadow on":         {"GORDON_SHADOW": "true"},
		"invalid values":    {"GORDON_SHADOW": "maybe", "GORDON_SHADOW_WINDOW": "soon", "GORDON_OWNERSHIP_FILE": "/nonexistent"},
		"unknown rule keys": {"GORDON_OWNERSHIP_FILE": file(t, "o2.json", `{"rules":[],"cutover":true}`)},
		"read-only token":   {"GORDON_GITHUB_TOKEN_FILE": file(t, "gt", "gtoken")},
		"unreadable token":  {"GORDON_GITHUB_TOKEN_FILE": "/nonexistent"},
		"cost notices": {"GORDON_SILLAGE_API_URL": "sillage", "GORDON_COST_WAIT": "2h", "GORDON_COST_DEADLINE": "1h",
			"GORDON_COST_REFRESH": "often", "GORDON_COST_LIVE_FOR": "-1s"},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			var want []string
			for _, k := range RemovedWorkerVars {
				if v, ok := set[k]; ok {
					env[k] = v
					want = append(want, k)
				}
			}
			c, err := LoadWorker(envOf(env))
			if err != nil {
				t.Fatalf("LoadWorker = %v, want the removed settings ignored", err)
			}
			if !slices.Equal(c.Deprecated, want) {
				t.Fatalf("deprecated %v, want %v", c.Deprecated, want)
			}
		})
	}
}

// TestWorkerIgnoresRemovedImageBuilds: a routing file still carrying the
// image_builds catalogue earlier releases read loads, with the catalogue
// dropped and named as a removed routing field; one without it names none.
func TestWorkerIgnoresRemovedImageBuilds(t *testing.T) {
	env := workerEnv(t)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.RemovedRouting != nil {
		t.Fatalf("removed routing %v, want none", c.RemovedRouting)
	}
	catalogue := `{"policy":{"pr_readiness":true},"image_builds":{"profile":"image-build-runner","workspace":"merge-close-stub",` +
		`"runner":{"type":"opencode","image":"builder:1","credential_type":"none"},` +
		`"images":[{"name":"lucarne","repository":"sperano/lucarne","environment":"hollingsworth","branches":["main"]}]}}`
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", catalogue)
	if c, err = LoadWorker(envOf(env)); err != nil {
		t.Fatalf("LoadWorker = %v, want image_builds ignored", err)
	}
	if want := []string{"image_builds"}; !slices.Equal(c.RemovedRouting, want) {
		t.Fatalf("removed routing %v, want %v", c.RemovedRouting, want)
	}
	if c.Routing.RemovedImageBuilds != nil {
		t.Fatalf("catalogue kept: %s", c.Routing.RemovedImageBuilds)
	}
}

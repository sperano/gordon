package config

import (
	"strings"
	"testing"
)

func TestLifecycleDefaults(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if l := c.Lifecycle; l != (Lifecycle{}) {
		t.Fatalf("lifecycle defaults %+v, want none set", l)
	}
}

func TestLifecycleOverrides(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_WEB_URL"] = "https://gordon.example/"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if l := c.Lifecycle; l.WebURL != "https://gordon.example" {
		t.Fatalf("lifecycle overrides %+v", l)
	}
}

func TestLifecycleRefusals(t *testing.T) {
	cases := map[string]struct {
		set  map[string]string
		want string
	}{
		"bad start notice": {map[string]string{"GORDON_START_NOTICE": "loud"},
			`GORDON_START_NOTICE="loud": want "terse" or "verbose"`},
		"bad web url": {map[string]string{"GORDON_WEB_URL": "gordon"}, `GORDON_WEB_URL="gordon"`},
		"no service user": {routingWith(`"vikunja_service_user":""`),
			"GORDON_ROUTING_CONFIG_FILE policy vikunja_service_user is empty"},
		"no web url": {routingWith(`"vikunja_web_url":""`), "policy vikunja_web_url is empty"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			setFiles(t, env, tc.set)
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, tc.want)
			}
		})
	}
	// A routing file overriding one policy field keeps the others.
	env := workerEnv(t)
	setFiles(t, env, routingWith(`"vikunja_service_user":"x"`))
	if _, err := LoadWorker(envOf(env)); err != nil {
		t.Fatalf("worker with a complete policy: %v", err)
	}
}

// routingWith sets a routing file whose policy has pr_readiness on and
// the policy fields fields (a JSON object's members).
func routingWith(fields string) map[string]string {
	return map[string]string{"GORDON_ROUTING_CONFIG_FILE": `ROUTING:{"policy":{"pr_readiness":true,` + fields + `}}`}
}

// setFiles sets set into env, writing the file a placeholder value names:
// ROUTING:<json>.
func setFiles(t *testing.T, env, set map[string]string) {
	t.Helper()
	for k, v := range set {
		if routing, ok := strings.CutPrefix(v, "ROUTING:"); ok {
			v = file(t, "r.json", routing)
		}
		env[k] = v
	}
}

func TestLifecycleStartNotice(t *testing.T) {
	for v, want := range map[string]bool{StartNoticeTerse: false, StartNoticeVerbose: true} {
		env := workerEnv(t)
		env["GORDON_START_NOTICE"] = v
		c, err := LoadWorker(envOf(env))
		if err != nil {
			t.Fatalf("GORDON_START_NOTICE=%s: %v", v, err)
		}
		if c.Lifecycle.VerboseStart != want {
			t.Fatalf("GORDON_START_NOTICE=%s: verbose %v, want %v", v, c.Lifecycle.VerboseStart, want)
		}
	}
}

// TestLifecycleIgnoresTheStartNoticeFormerName: GORDON_VIKUNJA_START_NOTICE
// no longer picks the notice; only StartNoticeVar does.
func TestLifecycleIgnoresTheStartNoticeFormerName(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_VIKUNJA_START_NOTICE"] = StartNoticeVerbose
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.Lifecycle.VerboseStart {
		t.Fatal("GORDON_VIKUNJA_START_NOTICE=verbose turned the verbose start notice on")
	}
}

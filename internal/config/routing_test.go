package config

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
)

// fixtureRouting writes a routing file holding the profiletest fixture
// with overlay's keys decoded onto it (unknown keys refused), and
// returns its path: a complete routing file a test changes only where it
// says so. encoding/json decodes a list onto the fixture's elements, so
// an overlay's Nth project keeps every key it omits from the fixture's
// Nth project: a test of an omitted project key sets "projects" through
// fixtureRoutingWith's raw keys instead.
func fixtureRouting(t *testing.T, overlay string) string {
	t.Helper()
	return fixtureRoutingWith(t, overlay, nil)
}

// fixtureRoutingWith is fixtureRouting with each top-level key of raw
// then set to its JSON text as given, so that Gordon, not the overlay,
// decodes it (an unknown nested key, an untrimmed value), or removed
// when the text is empty.
func fixtureRoutingWith(t *testing.T, overlay string, raw map[string]string) string {
	t.Helper()
	c := profiletest.Defaults()
	dec := json.NewDecoder(bytes.NewReader([]byte(overlay)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		t.Fatalf("routing overlay %s: %v", overlay, err)
	}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	for k, v := range raw {
		if v == "" {
			delete(keys, k)
			continue
		}
		keys[k] = json.RawMessage(v)
	}
	if b, err = json.Marshal(keys); err != nil {
		t.Fatalf("routing key set to %v: %v", raw, err)
	}
	return file(t, "routing.json", string(b))
}

// sparseProjects is a projects list whose one project omits every
// optional key, raw so the fixture's first project lends it none.
const sparseProjects = `[{"name":"gordon","id":147,"workspace":"gordon","repository":"sperano/gordon",` +
	`"profiles":{"implement":"default"}}]`

// sparseRouting writes the fixture with readinessRouting's policy, no
// renovate_major_tasks and sparseProjects.
func sparseRouting(t *testing.T) string {
	t.Helper()
	return fixtureRoutingWith(t, readinessRouting,
		map[string]string{"renovate_major_tasks": "", "projects": sparseProjects})
}

// requireNoBuiltInRouting fails unless routing kept sparseRouting's
// omissions empty.
func requireNoBuiltInRouting(t *testing.T, routing profile.Config) {
	t.Helper()
	if routing.MajorTasks != nil {
		t.Fatalf("major tasks %+v, want none", routing.MajorTasks)
	}
	if p := routing.Projects; len(p) != 1 || p[0].Name != "gordon" || p[0].AutoAssignVariant != "" ||
		p[0].AgentConfigs != nil || p[0].Title != "" {
		t.Fatalf("projects %+v, want gordon alone with no auto-assign agent, agent configs or title", p)
	}
}

// TestWorkerTakesNoBuiltInRouting: a key the routing file omits stays
// empty. The worker once decoded the file onto built-in defaults, and a
// file's first project took the defaults' first project's auto-assign
// agent and agent configurations, and a file without
// renovate_major_tasks the defaults' rule.
func TestWorkerTakesNoBuiltInRouting(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = sparseRouting(t)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	requireNoBuiltInRouting(t, c.Routing)
}

// TestWebTakesNoBuiltInRouting: the web mode, like the worker, keeps a
// key its routing file omits empty.
func TestWebTakesNoBuiltInRouting(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g"),
		"GORDON_ROUTING_CONFIG_FILE": sparseRouting(t)}))
	if err != nil {
		t.Fatal(err)
	}
	requireNoBuiltInRouting(t, c.Routing)
}

// TestReceiverTakesNoBuiltInRouting: the receiver, like the worker,
// keeps a key its routing file omits empty.
func TestReceiverTakesNoBuiltInRouting(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = sparseRouting(t)
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	requireNoBuiltInRouting(t, c.Routing)
}

// TestWorkerRefusesAProjectWithoutAWorkspace: a project the file gives
// without a workspace is refused at start, not filled in.
func TestWorkerRefusesAProjectWithoutAWorkspace(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, readinessRouting,
		map[string]string{"projects": `[{"name":"gordon","repository":"sperano/gordon"}]`})
	_, err := LoadWorker(envOf(env))
	if want := "GORDON_ROUTING_CONFIG_FILE: projects: gordon: workspace is required"; err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Fatalf("LoadWorker() error = %v, want one containing %q", err, want)
	}
}

package config

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/profile/profiletest"
)

// fixtureRouting writes a routing file holding the profiletest fixture
// with overlay's keys decoded onto it (unknown keys refused), and
// returns its path: a complete routing file a test changes only where it
// says so.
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

// TestWorkerTakesNoBuiltInRouting: a key the routing file omits stays
// empty. The worker once decoded the file onto built-in defaults, and a
// file's first project took the defaults' first project's auto-assign
// agent and agent configurations, and a file without
// renovate_major_tasks the defaults' rule.
func TestWorkerTakesNoBuiltInRouting(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, `{"policy":{"pr_readiness":true}}`, map[string]string{
		"renovate_major_tasks": "",
		"projects": `[{"name":"gordon","id":147,"workspace":"gordon","repository":"sperano/gordon",` +
			`"profiles":{"implement":"default"}}]`})
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.Routing.MajorTasks != nil {
		t.Fatalf("major tasks %+v, want none", c.Routing.MajorTasks)
	}
	if p := c.Routing.Projects; len(p) != 1 || p[0].AutoAssignVariant != "" || p[0].AgentConfigs != nil || p[0].Title != "" {
		t.Fatalf("projects %+v, want gordon alone with no auto-assign agent, agent configs or title", p)
	}
}

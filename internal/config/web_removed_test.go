package config

import (
	"path/filepath"
	"slices"
	"testing"
)

// webWithDB is the web mode's environment with a database and the
// routing file, plus extra.
func webWithDB(t *testing.T, extra map[string]string) map[string]string {
	t.Helper()
	env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g\n"),
		"GORDON_ROUTING_CONFIG_FILE": file(t, "routing", `{"policy": {"vikunja_owner": "alice"}}`)}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

// TestLoadWebToleratesFonderie: fonderie's settings, set by a
// deployment that predates their removal, start the web mode, are
// listed as deprecated, and the token file is not opened (missing here).
func TestLoadWebToleratesFonderie(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for name, env := range map[string]map[string]string{
		"with the database": webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "http://fonderie.fonderie.svc:8080/",
			"GORDON_FONDERIE_TOKEN_FILE": missing}),
		"without it": {"GORDON_FONDERIE_URL": "fonderie:8080", "GORDON_FONDERIE_TOKEN_FILE": missing},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := LoadWeb(envOf(env))
			if err != nil || !slices.Equal(c.Deprecated, []string{"GORDON_FONDERIE_URL", "GORDON_FONDERIE_TOKEN_FILE"}) {
				t.Fatalf("LoadWeb() deprecated %v, %v; want both fonderie settings listed", c.Deprecated, err)
			}
		})
	}
}

func TestLoadWebDeprecatesNothingByDefault(t *testing.T) {
	c, err := LoadWeb(envOf(webWithDB(t, nil)))
	if err != nil || c.Deprecated != nil {
		t.Fatalf("LoadWeb() deprecated %v, %v; want none", c.Deprecated, err)
	}
}

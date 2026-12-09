package config

import (
	"path/filepath"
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

func TestLoadWebReadsFonderie(t *testing.T) {
	token := file(t, "fonderie-token", "s3cret\n")
	c, err := LoadWeb(envOf(webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "http://fonderie.fonderie.svc:8080/",
		"GORDON_FONDERIE_TOKEN_FILE": token})))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	if c.FonderieURL != "http://fonderie.fonderie.svc:8080" || c.FonderieTokenFile != token {
		t.Fatalf("fonderie %q token file %q, want the URL without its slash and %q", c.FonderieURL,
			c.FonderieTokenFile, token)
	}
}

func TestLoadWebFonderieOffByDefault(t *testing.T) {
	c, err := LoadWeb(envOf(webWithDB(t, nil)))
	if err != nil || c.FonderieURL != "" || c.FonderieTokenFile != "" {
		t.Fatalf("LoadWeb() fonderie %q %q, %v; want off", c.FonderieURL, c.FonderieTokenFile, err)
	}
}

func TestLoadWebRefusesABadFonderieSetup(t *testing.T) {
	token := file(t, "fonderie-token", "s3cret\n")
	empty := file(t, "empty-token", "\n")
	missing := filepath.Join(t.TempDir(), "missing")
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"URL without a token file", webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "http://fonderie"}),
			"GORDON_FONDERIE_TOKEN_FILE is required"},
		{"token file without a URL", webWithDB(t, map[string]string{"GORDON_FONDERIE_TOKEN_FILE": token}),
			"GORDON_FONDERIE_TOKEN_FILE needs GORDON_FONDERIE_URL"},
		{"empty token file", webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "http://fonderie",
			"GORDON_FONDERIE_TOKEN_FILE": empty}), "GORDON_FONDERIE_TOKEN_FILE: " + empty + " is empty"},
		{"missing token file", webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "http://fonderie",
			"GORDON_FONDERIE_TOKEN_FILE": missing}), "GORDON_FONDERIE_TOKEN_FILE: open " + missing + ": no such file or directory"},
		{"bad URL", webWithDB(t, map[string]string{"GORDON_FONDERIE_URL": "fonderie:8080",
			"GORDON_FONDERIE_TOKEN_FILE": token}), `GORDON_FONDERIE_URL="fonderie:8080": want an http or https URL with a host`},
		{"no database", map[string]string{"GORDON_FONDERIE_URL": "http://fonderie", "GORDON_FONDERIE_TOKEN_FILE": token},
			"GORDON_FONDERIE_URL needs GORDON_DATABASE_URL_FILE: the builds are served by the web API"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadWeb(envOf(tc.env)); err == nil || err.Error() != tc.want {
				t.Fatalf("LoadWeb() error = %v, want %q", err, tc.want)
			}
		})
	}
}

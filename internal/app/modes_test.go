package app

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/upstream"
)

func TestVikunjaReaderUsesConfiguredTokenFile(t *testing.T) {
	cfg := config.Worker{VikunjaTokenFile: "/vikunja/token"}
	r := vikunjaReader(cfg, metrics.New())
	if got := r.Client.TokenFile; got != cfg.VikunjaTokenFile {
		t.Fatalf("TokenFile = %q, want %q", got, cfg.VikunjaTokenFile)
	}
}

func TestGitHubReaderReadsAsTheApp(t *testing.T) {
	app := &githubapp.App{AppID: "1234", InstallationID: "77"}
	r := githubReader(config.Worker{}, metrics.New(), app)
	if got, want := r.Client.Auth, (upstream.GitHubAppAuth{App: app}); got != want {
		t.Fatalf("Auth = %#v, want %#v", got, want)
	}
	if r.Client.TokenFile != "" || r.Client.Authorization != "" {
		t.Fatalf("reader kept a token: file %q, header set %v", r.Client.TokenFile, r.Client.Authorization != "")
	}
	if got := githubReader(config.Worker{}, metrics.New(), nil).Client.Auth; got != nil {
		t.Fatalf("Auth without an App = %#v, want none", got)
	}
}

func TestWorkerGitHubReaderReadsAsTheLoadedApp(t *testing.T) {
	cfg := config.Worker{GitHubAPIURL: "https://api.example"}
	cfg.GitHub.AppDir = appDir(t)
	app, r, err := gitHubAppAndReader(cfg, metrics.New())
	if err != nil || app == nil || app.AppID != "1" {
		t.Fatalf("App %+v, %v, want the App of the key directory", app, err)
	}
	if got, want := r.Client.Auth, (upstream.GitHubAppAuth{App: app}); got != want {
		t.Fatalf("reader Auth = %#v, want the loaded App", got)
	}
	cfg.GitHub.AppDir = filepath.Join(t.TempDir(), "missing")
	if _, _, err := gitHubAppAndReader(cfg, metrics.New()); err == nil || !strings.Contains(err.Error(), "github app appID") {
		t.Fatalf("missing key directory: %v, want the load error", err)
	}
}

func TestActionProvidersBoundEveryProvider(t *testing.T) {
	const github = 2
	l := actionProviders(config.Worker{UpstreamLimit: map[string]int{"github": github}})
	for provider, limit := range map[string]int{"github": github, "kelos": config.DefaultUpstreamLimit} {
		for i := range limit {
			if !l.TryAcquire(provider) {
				t.Fatalf("%s refused slot %d of %d", provider, i+1, limit)
			}
		}
		if l.TryAcquire(provider) {
			t.Fatalf("%s took a slot over its limit %d", provider, limit)
		}
	}
}

// untimedLog logs JSON without the time, so a test can compare lines.
func untimedLog(w *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
}

func TestWarnRemoved(t *testing.T) {
	cases := map[string]struct {
		cfg  config.Worker
		want string
	}{
		"nothing removed": {config.Worker{}, ""},
		"settings": {config.Worker{Deprecated: []string{"GORDON_SHADOW"}},
			`{"level":"WARN","msg":"ignoring removed settings","settings":["GORDON_SHADOW"]}` + "\n"},
		"routing fields": {config.Worker{RemovedRouting: []string{config.RemovedImageBuildsField}},
			`{"level":"WARN","msg":"ignoring removed routing fields: push image builds are fonderie's","fields":["image_builds"]}` + "\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			warnRemoved(untimedLog(&logs), c.cfg)
			if logs.String() != c.want {
				t.Fatalf("logged %q, want %q", logs.String(), c.want)
			}
		})
	}
}

func TestWarnRemovedReceiverSettings(t *testing.T) {
	for names, want := range map[string]string{
		"":                     "",
		"GORDON_V2_TOKEN_FILE": `{"level":"WARN","msg":"ignoring removed settings","settings":["GORDON_V2_TOKEN_FILE"]}` + "\n",
	} {
		var logs bytes.Buffer
		var deprecated []string
		if names != "" {
			deprecated = []string{names}
		}
		warnRemovedSettings(untimedLog(&logs), deprecated)
		if logs.String() != want {
			t.Errorf("removed %q: logged %q, want %q", names, logs.String(), want)
		}
	}
}

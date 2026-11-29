package app

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
)

func TestVikunjaReaderUsesConfiguredTokenFile(t *testing.T) {
	cfg := config.Worker{VikunjaTokenFile: "/vikunja/token"}
	r := vikunjaReader(cfg, metrics.New())
	if got := r.Client.TokenFile; got != cfg.VikunjaTokenFile {
		t.Fatalf("TokenFile = %q, want %q", got, cfg.VikunjaTokenFile)
	}
}

func TestGitHubReaderUsesConfiguredTokenFile(t *testing.T) {
	cfg := config.Worker{GitHubTokenFile: "/github/token"}
	r := githubReader(cfg, metrics.New())
	if got := r.Client.TokenFile; got != cfg.GitHubTokenFile {
		t.Fatalf("TokenFile = %q, want %q", got, cfg.GitHubTokenFile)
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
			`{"level":"WARN","msg":"ignoring removed settings: Gordon executes every family","settings":["GORDON_SHADOW"]}` + "\n"},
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

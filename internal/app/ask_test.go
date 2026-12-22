package app

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/asklane"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
)

// TestAskWiring: with Kelos, the ask-session executor reads Sessions
// through the Kelos client, records on the store, waits BusyDelay and
// dials the runtime client in the Session pod's agent container, its hold
// notices authored by Gordon's service user; without
// Kelos there is none.
func TestAskWiring(t *testing.T) {
	var path, query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{BusyDelay: 9 * time.Second}}
	cfg.Routing.Policy.ServiceUser = "gordon-bot"
	s := &store.Store{}
	k := &kelos.Client{BaseURL: srv.URL, Namespace: "kelos-agents", HTTP: srv.Client()}
	ex, ok := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.AskSession].(*asklane.Executor)
	if !ok {
		t.Fatal("no ask executor with Kelos")
	}
	if ex.Kelos != k || ex.Store != s || ex.BusyDelay != 9*time.Second || ex.Now == nil || ex.Author != "gordon-bot" {
		t.Errorf("executor %+v", ex)
	}
	if ex.Tokens != nil {
		t.Errorf("tokens %v without a key, want none", ex.Tokens)
	}
	if _, err := ex.Dial(context.Background(), "ask-gordon-0"); !kelos.IsRefused(err) {
		t.Fatalf("dial: %v, want the server's refusal", err)
	}
	if path != "/api/v1/namespaces/kelos-agents/pods/ask-gordon-0/exec" ||
		query != "command=%2Fkelos%2Fbin%2Fkelos-session-runtime&command=client&container=kelos-agent&stderr=true&stdin=true&stdout=true" {
		t.Errorf("dialed %s ? %s", path, query)
	}
	keys, err := mcp.NewKeyring([]byte(strings.Repeat("k", mcp.MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	keyed, _ := executors(cfg, s, k, nil, nil, discardLog(), nil, keys)[action.AskSession].(*asklane.Executor)
	if keyed == nil || keyed.Tokens != keys {
		t.Errorf("keyed executor %+v, want the keyring's tokens", keyed)
	}
	if _, ok := executors(config.Worker{Routing: profiletest.Defaults()}, s, nil, nil, nil, discardLog(), nil, nil)[action.AskSession]; ok {
		t.Error("an ask executor without Kelos")
	}
}

// TestAskExecutorLogsNameTheKind: the ask and chat executors log with
// their action kind as the executor, as the other executors do.
func TestAskExecutorLogsNameTheKind(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}}))
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}}
	ex := executors(cfg, &store.Store{}, &kelos.Client{}, nil, nil, log, nil, nil)
	for _, kind := range []action.Kind{action.AskSession, action.ChatSession} {
		logs.Reset()
		ex[kind].(*asklane.Executor).Log.Info("x")
		if want := "level=INFO msg=x executor=" + string(kind) + "\n"; logs.String() != want {
			t.Errorf("%s log %q, want %q", kind, logs.String(), want)
		}
	}
}

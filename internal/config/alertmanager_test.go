package config

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestReceiverReadsTheAlertmanagerTokenFile(t *testing.T) {
	env := receiverEnv(t)
	path := file(t, "alert-token", "token\n")
	env["GORDON_ALERTMANAGER_TOKEN_FILE"] = path
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.KeyFiles[event.SourceAlertmanager]; got != path {
		t.Errorf("alertmanager key file %q, want %q", got, path)
	}
}

func TestReceiverRefusesAnEmptyAlertmanagerToken(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_ALERTMANAGER_TOKEN_FILE"] = file(t, "alert-token", "\n")
	_, err := LoadReceiver(envOf(env))
	if err == nil || !strings.Contains(err.Error(), "GORDON_ALERTMANAGER_TOKEN_FILE") ||
		!strings.Contains(err.Error(), "is empty") {
		t.Errorf("err %v, want the empty token file refused", err)
	}
}

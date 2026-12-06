package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
)

func receiverEnv(t *testing.T) map[string]string {
	return map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://r@db/g"),
		"GORDON_VIKUNJA_KEY_FILE": file(t, "vk", "k")}
}

func TestReceiverSettingsOffWithoutTokenFile(t *testing.T) {
	env := receiverEnv(t)
	// The routing file alone turns nothing on and is not read.
	env["GORDON_ROUTING_CONFIG_FILE"] = "/nonexistent"
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.V2TokenFile != "" || !reflect.DeepEqual(c.Routing, profile.Config{}) {
		t.Fatalf("settings token %q, routing %+v; want both empty", c.V2TokenFile, c.Routing)
	}
}

func TestReceiverSettingsReadsTheRoutingFile(t *testing.T) {
	env := receiverEnv(t)
	token := file(t, "v2", "tok\n")
	env["GORDON_V2_TOKEN_FILE"] = token
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"default_variant":"claude-fable"}`)
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	want := profile.Defaults()
	want.DefaultVariant = "claude-fable"
	if c.V2TokenFile != token || !reflect.DeepEqual(c.Routing, want) {
		t.Fatalf("settings token %q, default variant %q; want %q over the defaults", c.V2TokenFile,
			c.Routing.DefaultVariant, want.DefaultVariant)
	}
}

func TestReceiverSettingsRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		token, routing string
		want           string
	}{
		"no routing file": {"tok", "", "GORDON_ROUTING_CONFIG_FILE is required with GORDON_V2_TOKEN_FILE: " +
			"settings edits are checked against it"},
		"empty token":         {"\n", `{}`, "GORDON_V2_TOKEN_FILE: "},
		"unreadable routing":  {"tok", "MISSING", "GORDON_ROUTING_CONFIG_FILE: open /nonexistent"},
		"unknown routing key": {"tok", `{"nope":1}`, `json: unknown field "nope"`},
	} {
		env := receiverEnv(t)
		env["GORDON_V2_TOKEN_FILE"] = file(t, "v2", tc.token)
		switch tc.routing {
		case "":
		case "MISSING":
			env["GORDON_ROUTING_CONFIG_FILE"] = "/nonexistent"
		default:
			env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", tc.routing)
		}
		if _, err := LoadReceiver(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: LoadReceiver = %v, want an error containing %q", name, err, tc.want)
		}
	}
	env := receiverEnv(t)
	env["GORDON_V2_TOKEN_FILE"] = "/nonexistent"
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{}`)
	if _, err := LoadReceiver(envOf(env)); err == nil || !strings.Contains(err.Error(), "GORDON_V2_TOKEN_FILE: open /nonexistent") {
		t.Fatalf("LoadReceiver with a missing token file = %v", err)
	}
}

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

func TestReceiverV2OffWithoutRoutingFile(t *testing.T) {
	c, err := LoadReceiver(envOf(receiverEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if c.V2Owner != "" || !reflect.DeepEqual(c.Routing, profile.Config{}) {
		t.Fatalf("v2 owner %q, routing %+v; want both empty", c.V2Owner, c.Routing)
	}
}

func TestReceiverV2ListenAddr(t *testing.T) {
	env := receiverEnv(t)
	c, err := LoadReceiver(envOf(env))
	if err != nil || c.V2ListenAddr != ":8081" || c.ListenAddr != ":8080" {
		t.Fatalf("default listeners v2 %q, public %q, %v; want :8081 and :8080", c.V2ListenAddr, c.ListenAddr, err)
	}
	env["GORDON_V2_LISTEN_ADDR"] = "127.0.0.1:9081"
	if c, err := LoadReceiver(envOf(env)); err != nil || c.V2ListenAddr != "127.0.0.1:9081" {
		t.Fatalf("v2 listener %q, %v; want 127.0.0.1:9081", c.V2ListenAddr, err)
	}
}

func TestReceiverV2ReadsTheRoutingFile(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json",
		`{"default_variant":"claude-fable","policy":{"vikunja_owner":"owner"}}`)
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.V2Owner != "owner" || c.Routing.DefaultVariant != "claude-fable" ||
		c.Routing.Policy.Trigger != profile.Defaults().Policy.Trigger {
		t.Fatalf("v2 owner %q, default variant %q, trigger %q; want owner over the defaults", c.V2Owner,
			c.Routing.DefaultVariant, c.Routing.Policy.Trigger)
	}
}

func TestReceiverV2OwnerDefaultsToTheRoutingDefault(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{}`)
	c, err := LoadReceiver(envOf(env))
	if want := profile.Defaults().Policy.VikunjaOwner; err != nil || c.V2Owner != want {
		t.Fatalf("v2 owner %q, %v; want the default vikunja_owner %q", c.V2Owner, err, want)
	}
}

func TestReceiverV2Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		routing string
		want    string
	}{
		"empty owner": {`{"policy":{"vikunja_owner":""}}`,
			"GORDON_ROUTING_CONFIG_FILE policy vikunja_owner is empty: /v2/ answers only the owner"},
		"unreadable routing":  {"MISSING", "GORDON_ROUTING_CONFIG_FILE: open /nonexistent"},
		"unknown routing key": {`{"nope":1}`, `json: unknown field "nope"`},
	} {
		env := receiverEnv(t)
		if tc.routing == "MISSING" {
			env["GORDON_ROUTING_CONFIG_FILE"] = "/nonexistent"
		} else {
			env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", tc.routing)
		}
		if _, err := LoadReceiver(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: LoadReceiver = %v, want an error containing %q", name, err, tc.want)
		}
	}
}

// TestReceiverIgnoresRemovedV2Token: a deployment still setting the /v2/
// bearer token file starts, without opening it, and lists it as
// deprecated; the token turns nothing on.
func TestReceiverIgnoresRemovedV2Token(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_V2_TOKEN_FILE"] = "/nonexistent"
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatalf("LoadReceiver with the removed token file: %v", err)
	}
	if !reflect.DeepEqual(c.Deprecated, []string{"GORDON_V2_TOKEN_FILE"}) || c.V2Owner != "" {
		t.Fatalf("deprecated %v, v2 owner %q; want the token listed and v2 off", c.Deprecated, c.V2Owner)
	}
	if c, err := LoadReceiver(envOf(receiverEnv(t))); err != nil || c.Deprecated != nil {
		t.Fatalf("deprecated without it = %v, %v; want none", c.Deprecated, err)
	}
}

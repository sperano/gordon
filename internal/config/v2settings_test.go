package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
)

func receiverEnv(t *testing.T) map[string]string {
	return map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://r@db/g"),
		"GORDON_GITHUB_KEY_FILE": file(t, "gk", "k")}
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
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t,
		`{"default_variant":"claude-fable","policy":{"owner":"owner"}}`)
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.V2Owner != "owner" || c.Routing.DefaultVariant != "claude-fable" ||
		c.Routing.Policy.Trigger != profiletest.Defaults().Policy.Trigger {
		t.Fatalf("v2 owner %q, default variant %q, trigger %q; want the file's owner and default variant", c.V2Owner,
			c.Routing.DefaultVariant, c.Routing.Policy.Trigger)
	}
}

func TestReceiverV2Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		routing string
		want    string
	}{
		"empty owner":         {`{"policy":{"owner":""}}`, "GORDON_ROUTING_CONFIG_FILE: policy owner is required"},
		"empty file":          {"EMPTY", "GORDON_ROUTING_CONFIG_FILE: version is required: every run records it"},
		"unreadable routing":  {"MISSING", "GORDON_ROUTING_CONFIG_FILE: open /nonexistent"},
		"unknown routing key": {"UNKNOWN", `json: unknown field "nope"`},
	} {
		env := receiverEnv(t)
		switch tc.routing {
		case "MISSING":
			env["GORDON_ROUTING_CONFIG_FILE"] = "/nonexistent"
		case "EMPTY":
			env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{}`)
		case "UNKNOWN":
			env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, `{}`, map[string]string{"nope": "1"})
		default:
			env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, tc.routing)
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

// TestReceiverIgnoresRemovedWikiCommentKey: GORDON_WIKI_COMMENT_KEY_FILE is
// listed as deprecated, its file not opened and no key file configured.
func TestReceiverIgnoresRemovedWikiCommentKey(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_WIKI_COMMENT_KEY_FILE"] = "/nonexistent"
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"GORDON_WIKI_COMMENT_KEY_FILE"}; !slices.Equal(c.Deprecated, want) {
		t.Fatalf("deprecated %v, want %v", c.Deprecated, want)
	}
	for source, path := range c.KeyFiles {
		if path == "/nonexistent" {
			t.Fatalf("key file configured for %s", source)
		}
	}
}

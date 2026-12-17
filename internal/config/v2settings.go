package config

import "github.com/sperano/gordon/internal/profile"

// DefaultV2ListenAddr is the /v2/ listener's address: its own port, which
// only the Authentik gateway may reach (Hollingsworth's NetworkPolicy).
const DefaultV2ListenAddr = ":8081"

// RemovedReceiverVars are the receiver settings earlier releases read and
// this one ignores: GORDON_V2_TOKEN_FILE was the /v2/ bearer token, which
// Authentik forward-auth replaced (its file is not opened), and
// GORDON_VIKUNJA_KEY_FILE the key the Vikunja webhooks were signed with,
// which Gordon no longer receives (its file is not opened either). A
// deployment may still set them, so they are never refused; the receiver
// logs the ones set.
var RemovedReceiverVars = []string{"GORDON_V2_TOKEN_FILE", "GORDON_VIKUNJA_KEY_FILE"}

// v2Settings reads the routing configuration that turns on the receiver's
// /v2/ settings and transcript routes, and returns the owner, the only
// caller they answer (policy vikunja_owner: the owner signs in through
// Authentik, so its username is the Authentik one), with it. Without the
// file both are empty and those routes answer 503.
func (r *reader) v2Settings() (string, profile.Config) {
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		return "", profile.Config{}
	}
	routing := profile.Defaults()
	r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing)
	owner := routing.Policy.VikunjaOwner
	if owner == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE policy vikunja_owner is empty: /v2/ answers only the owner")
	}
	return owner, routing
}

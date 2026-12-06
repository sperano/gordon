package config

import "github.com/sperano/gordon/internal/profile"

// v2Settings reads the receiver's /v2/ settings token file and, when it
// is set, the routing configuration (required then: an edit checked
// against the built-in defaults could name an agent the deployment
// lacks).
func (r *reader) v2Settings() (string, profile.Config) {
	token := r.optionalSecretFile("GORDON_V2_TOKEN_FILE")
	if token == "" {
		return "", profile.Config{}
	}
	routing := profile.Defaults()
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE is required with GORDON_V2_TOKEN_FILE: settings edits are checked against it")
		return token, routing
	}
	r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing)
	return token, routing
}

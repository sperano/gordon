package profile

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// CapabilityClass is how the routing file classifies one of the
// installation's capabilities (its capabilities map).
type CapabilityClass struct {
	// Writes is true when the capability can change something outside
	// the pod: a read-only profile may not grant it, and a writing mode
	// needs a profile that grants one.
	Writes bool `json:"writes"`
}

// BuiltinCapabilities are the capabilities Gordon enforces semantics for,
// each writing. The routing file's capabilities map may not name one.
var BuiltinCapabilities = map[Capability]CapabilityClass{
	ClusterWrite: {Writes: true}, AWSApply: {Writes: true}, AnsibleApply: {Writes: true},
	PostMergeStep: {Writes: true},
}

// DefaultCapabilities is the classification a routing file without a
// capabilities map gets: the capabilities Hollingsworth's routing file
// granted before the map existed, so that file loads unchanged. A file
// that sets the map gets its map instead, whole.
var DefaultCapabilities = map[Capability]CapabilityClass{
	"github-write": {Writes: true}, "image-build-submit": {Writes: true},
	"github-readonly": {}, "cluster-read": {}, "namespace-read": {}, "postgres-test": {},
	"puckdb-prod-readonly": {}, "mactest": {},
}

// maxCapabilityName bounds a configured capability name.
const maxCapabilityName = 63

// capabilityName is what a configured capability name may hold.
var capabilityName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// Writes reports whether a capability can change state outside the pod;
// known is false for a capability neither built in nor classified by the
// configuration (its capabilities map, else DefaultCapabilities), which
// checkProfile refuses so a new grant fails closed.
func (c Config) Writes(capability Capability) (writing, known bool) {
	if class, ok := BuiltinCapabilities[capability]; ok {
		return class.Writes, true
	}
	classes := c.Capabilities
	if classes == nil {
		classes = DefaultCapabilities
	}
	class, known := classes[capability]
	return class.Writes, known
}

// ValidateCapabilities refuses a capabilities map that names a built-in
// capability (Gordon fixes its class) or a malformed name.
func (c Config) ValidateCapabilities() error {
	for _, name := range slices.Sorted(maps.Keys(c.Capabilities)) {
		if _, ok := BuiltinCapabilities[name]; ok {
			return fmt.Errorf("capabilities: %q is built in: Gordon classifies it", name)
		}
		if len(name) > maxCapabilityName || !capabilityName.MatchString(string(name)) {
			return fmt.Errorf("capabilities: %q must be 1 to %d characters of [a-z0-9-], "+
				"starting and ending with [a-z0-9]", name, maxCapabilityName)
		}
	}
	return nil
}

package dispatch

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Former names of the choice keys, still read so that a deployed
// configuration written before the rename loads.
const (
	legacyCoreChoicesKey   = "core_labels"
	legacyMemoryChoicesKey = "memory_labels"
	coreChoicesKey         = "core_choices"
	memoryChoicesKey       = "memory_choices"
)

// UnmarshalJSON decodes a Config, reading core_choices and
// memory_choices under their former names core_labels and memory_labels
// too; a configuration that sets both names of one field is refused.
// Like a plain decode, it keeps what c held for a field the JSON leaves
// out. A custom decode does not inherit the configuration decoder's
// DisallowUnknownFields, so it refuses unknown fields itself.
func (c *Config) UnmarshalJSON(b []byte) error {
	type plain Config
	var raw struct {
		plain
		LegacyCoreChoices   map[string]int    `json:"core_labels"`
		LegacyMemoryChoices map[string]string `json:"memory_labels"`
	}
	raw.plain = plain(*c)
	raw.CoreChoices, raw.MemoryChoices = nil, nil
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	cores, err := choicesUnderEitherKey(raw.CoreChoices, raw.LegacyCoreChoices, coreChoicesKey, legacyCoreChoicesKey)
	if err != nil {
		return err
	}
	memory, err := choicesUnderEitherKey(raw.MemoryChoices, raw.LegacyMemoryChoices, memoryChoicesKey, legacyMemoryChoicesKey)
	if err != nil {
		return err
	}
	prior := *c
	*c = Config(raw.plain)
	c.CoreChoices, c.MemoryChoices = decodedOrPrior(cores, prior.CoreChoices), decodedOrPrior(memory, prior.MemoryChoices)
	return nil
}

// choicesUnderEitherKey is the choices set under the current key or the
// legacy one, refusing a configuration that sets both.
func choicesUnderEitherKey[V any](current, legacy map[string]V, currentKey, legacyKey string) (map[string]V, error) {
	switch {
	case current != nil && legacy != nil:
		return nil, fmt.Errorf("dispatch config: %s and its former name %s are both set", currentKey, legacyKey)
	case legacy != nil:
		return legacy, nil
	default:
		return current, nil
	}
}

// decodedOrPrior is decoded, else prior when the JSON set neither name.
func decodedOrPrior[V any](decoded, prior map[string]V) map[string]V {
	if decoded == nil {
		return prior
	}
	return decoded
}

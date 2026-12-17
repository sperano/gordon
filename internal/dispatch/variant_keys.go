package dispatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Former name of a variant's MCP AgentConfig key, still read so that a
// deployed configuration written before the rename loads.
const (
	mcpAgentConfigKey       = "mcp_agent_config"
	legacyMCPAgentConfigKey = "vikunja_agent_config"
)

// UnmarshalJSON decodes a VariantSpec, reading mcp_agent_config under
// its former name vikunja_agent_config too; a variant that sets both is
// refused. A custom decode does not inherit the configuration decoder's
// DisallowUnknownFields, so it refuses unknown fields itself.
func (v *VariantSpec) UnmarshalJSON(b []byte) error {
	type plain VariantSpec
	raw := struct {
		*plain
		LegacyMCPAgentConfig *string `json:"vikunja_agent_config"`
	}{plain: (*plain)(v)}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if raw.LegacyMCPAgentConfig == nil {
		return nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	if setInAnyCase(keys, mcpAgentConfigKey) {
		return fmt.Errorf("dispatch config: variant %s and its former name %s are both set", mcpAgentConfigKey, legacyMCPAgentConfigKey)
	}
	v.MCPAgentConfig = *raw.LegacyMCPAgentConfig
	return nil
}

// setInAnyCase reports whether keys holds key in any letter case, the
// match encoding/json uses to set a struct field.
func setInAnyCase(keys map[string]json.RawMessage, key string) bool {
	for k := range keys {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

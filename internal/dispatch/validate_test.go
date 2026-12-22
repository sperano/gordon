package dispatch_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// TestValidateRefusesAnUnknownAgentConfigExpansion: an agent config
// entry starting with @ that names neither @project nor @mcp (the
// removed @vikunja among them) refuses the configuration instead of
// reaching Kelos as an AgentConfig name; the known ones validate.
func TestValidateRefusesAnUnknownAgentConfigExpansion(t *testing.T) {
	withEntry := func(entry string) error {
		cfg := fixture(t)
		fam := cfg.Families[run.TaskImplement]
		fam.AgentConfigs = []string{entry}
		cfg.Families[run.TaskImplement] = fam
		return cfg.Validate()
	}
	for _, entry := range []string{"@project", "@mcp", "base-{{.variant}}"} {
		if err := withEntry(entry); err != nil {
			t.Errorf("%s: Validate = %v, want nil", entry, err)
		}
	}
	for _, entry := range []string{"@vikunja", "@"} {
		want := `dispatch config: family task-implement: agent config "` + entry + `": unknown expansion, want @project or @mcp`
		if err := withEntry(entry); err == nil || err.Error() != want {
			t.Errorf("%s: Validate = %v, want %q", entry, err, want)
		}
	}
}

// TestVariantRefusesTheRemovedMCPKey: a variant still setting the
// removed vikunja_agent_config key is refused by the configuration's
// strict decoder, not read as its MCP AgentConfig nor silently dropped;
// mcp_agent_config decodes.
func TestVariantRefusesTheRemovedMCPKey(t *testing.T) {
	decode := func(variant string) (dispatch.Config, error) {
		var c dispatch.Config
		dec := json.NewDecoder(strings.NewReader(`{"variants": {"v": ` + variant + `}}`))
		dec.DisallowUnknownFields()
		return c, dec.Decode(&c)
	}
	c, err := decode(`{"mcp_agent_config": "gordon-mcp"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Variants["v"].MCPAgentConfig; got != "gordon-mcp" {
		t.Errorf("MCPAgentConfig = %q, want gordon-mcp", got)
	}
	want := `json: unknown field "vikunja_agent_config"`
	if _, err := decode(`{"vikunja_agent_config": "gordon-mcp"}`); err == nil || err.Error() != want {
		t.Errorf("err %v, want %q", err, want)
	}
}

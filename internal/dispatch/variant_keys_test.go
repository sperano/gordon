package dispatch_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestVariantDecodesMCPAgentConfigUnderEitherName: a variant's
// mcp_agent_config decodes under its former name vikunja_agent_config
// too.
func TestVariantDecodesMCPAgentConfigUnderEitherName(t *testing.T) {
	for _, doc := range []string{`{"mcp_agent_config":"mcp-fable"}`, `{"vikunja_agent_config":"mcp-fable"}`} {
		var v dispatch.VariantSpec
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			t.Fatal(err)
		}
		if v.MCPAgentConfig != "mcp-fable" {
			t.Errorf("%s: MCPAgentConfig = %q, want mcp-fable", doc, v.MCPAgentConfig)
		}
	}
}

// TestVariantRefusesBothNamesAndUnknownFields: both names of the key,
// an empty value or the current name in another letter case included,
// or an unknown key are refused.
func TestVariantRefusesBothNamesAndUnknownFields(t *testing.T) {
	for doc, want := range map[string]string{
		`{"mcp_agent_config":"","vikunja_agent_config":"x"}`: "dispatch config: variant mcp_agent_config and its former name " +
			"vikunja_agent_config are both set",
		`{"MCP_Agent_Config":"y","vikunja_agent_config":"x"}`: "dispatch config: variant mcp_agent_config and its former name " +
			"vikunja_agent_config are both set",
		`{"agent_config":"x"}`: `json: unknown field "agent_config"`,
	} {
		var v dispatch.VariantSpec
		if err := json.Unmarshal([]byte(doc), &v); err == nil || err.Error() != want {
			t.Errorf("Unmarshal(%s) = %v, want %q", doc, err, want)
		}
	}
}

// TestLegacyMCPEntryExpandsLikeTheCurrentOne: a family's agent config
// list naming @vikunja, @mcp's former name, validates and expands to the
// variant's MCP AgentConfig as @mcp does.
func TestLegacyMCPEntryExpandsLikeTheCurrentOne(t *testing.T) {
	refsWith := func(entry string) []string {
		cfg := fixture(t)
		fam := cfg.Families[run.TaskImplement]
		fam.AgentConfigs = []string{entry}
		cfg.Families[run.TaskImplement] = fam
		v := cfg.Variants["claude-fable"]
		v.MCPAgentConfig = "mcp-fable"
		cfg.Variants["claude-fable"] = v
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s: Validate = %v", entry, err)
		}
		routing := profiletest.Defaults()
		s := taskUpdated(blockedTask(gordonID), "claude-fable")
		dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
		ev, _ := event.Parse(s.delivery)
		dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.Prepare(context.Background(), inboxID, ev, s.state, &dec)
		if fd := dec.Families[0]; len(fd.Runs) != 1 {
			t.Fatalf("%s: %s %s, want one run", entry, fd.Outcome, fd.Reason)
		}
		var refs []string
		for _, r := range dec.Families[0].Runs[0].Task.Spec.Worker.AgentConfigRefs {
			refs = append(refs, r.Name)
		}
		return refs
	}
	want := []string{"mcp-fable"}
	for _, entry := range []string{dispatch.AgentConfigMCP, dispatch.LegacyAgentConfigMCP} {
		if got := refsWith(entry); !slices.Equal(got, want) {
			t.Errorf("%s: refs = %v, want %v", entry, got, want)
		}
	}
}

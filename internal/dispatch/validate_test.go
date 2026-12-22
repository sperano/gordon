package dispatch_test

import (
	"testing"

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

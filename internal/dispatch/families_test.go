package dispatch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// decodeFamilies decodes fams as the families of a configuration, as
// the worker's strict decoder does.
func decodeFamilies(t *testing.T, fams map[string]json.RawMessage) (dispatch.Families, error) {
	t.Helper()
	b, err := json.Marshal(fams)
	if err != nil {
		t.Fatal(err)
	}
	var out dispatch.Families
	err = json.Unmarshal(b, &out)
	return out, err
}

// TestFamiliesRefuseUnknownFields: the families' own decode keeps the
// configuration decoder's refusal of unknown fields.
func TestFamiliesRefuseUnknownFields(t *testing.T) {
	var out dispatch.Families
	err := json.Unmarshal([]byte(`{"task-implement": {"prompt": "p", "promtp": "typo"}}`), &out)
	if err == nil || err.Error() != `json: unknown field "promtp"` {
		t.Fatalf("err %v, want the unknown field refused", err)
	}
}

func TestFamiliesNull(t *testing.T) {
	out := dispatch.Families{run.TaskImplement: {}}
	if err := json.Unmarshal([]byte(`null`), &out); err != nil || out != nil {
		t.Fatalf("null decoded to %v, %v; want nil", out, err)
	}
}

// removedFamilyKeys are the keys of the discuss mode's task families,
// which the fixture still renders on purpose: a deployed configuration
// may carry them until Hollingsworth drops them.
var removedFamilyKeys = []string{"task-discuss", "task-followup-answer", "task-followup-discuss", "task-wake-discuss"}

// TestFamiliesDropTheRemovedDiscussFamilies: a configuration still
// rendering the discuss mode's families and its discuss profiles, loads and validates (the
// fixture itself does, with each still in it) with the families dropped:
// none is decided, none refuses the configuration as submitting no Task.
func TestFamiliesDropTheRemovedDiscussFamilies(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "hollingsworth.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range removedFamilyKeys {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("the fixture no longer renders the removed family %s: the tolerance is untested", key)
		}
	}
	cfg := fixture(t)
	for _, key := range removedFamilyKeys {
		if _, ok := cfg.Families[run.Family(key)]; ok {
			t.Errorf("family %s decoded, want it dropped", key)
		}
	}
	for _, profile := range []string{"discuss", "discuss-default", "puckdb-discuss", "mactest-discuss"} {
		if _, ok := cfg.Profiles[profile]; !ok {
			t.Errorf("profile %s missing: an unreferenced profile is kept", profile)
		}
	}
	// Any other unknown key is still refused, so a misspelled family, or
	// one under its Vikunja-era name, does not vanish silently.
	for _, key := range []string{"task-discus", "vikunja-implement", "vikunja-discuss"} {
		out, err := decodeFamilies(t, map[string]json.RawMessage{key: json.RawMessage(`{"prompt": "p"}`)})
		if err != nil {
			t.Fatal(err)
		}
		want := "dispatch config: family \"" + key + "\" submits no Task"
		if err := (dispatch.Config{Version: "v", Namespace: "kelos-agents", Families: out}).Validate(); err == nil || err.Error() != want {
			t.Errorf("family %s: err %v, want %q", key, err, want)
		}
	}
}

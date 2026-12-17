package dispatch_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// legacyKeyed is the fixture configuration with its task families keyed
// by the vikunja-* names the deployed configuration had before the
// rename, as a raw JSON object of families.
func legacyKeyed(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hollingsworth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	var fams map[string]json.RawMessage
	if err := json.Unmarshal(top["families"], &fams); err != nil {
		t.Fatal(err)
	}
	for name, raw := range maps.Clone(fams) {
		if legacy, ok := strings.CutPrefix(name, "task-"); ok && name != "task-command" {
			delete(fams, name)
			fams["vikunja-"+legacy] = raw
		}
	}
	return fams
}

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

// legacyLabelModeKeys are the label-mode templates' keys before the
// rename and the family each must load as.
var legacyLabelModeKeys = map[string]run.Family{
	"vikunja-ops":           dispatch.OpsFamily,
	"vikunja-aws-apply":     dispatch.AWSApplyFamily,
	"vikunja-ansible-apply": dispatch.AnsibleApplyFamily,
}

// withPrompt is the template raw with its prompt replaced by prompt.
func withPrompt(t *testing.T, raw json.RawMessage, prompt string) json.RawMessage {
	t.Helper()
	var tmpl map[string]any
	if err := json.Unmarshal(raw, &tmpl); err != nil {
		t.Fatal(err)
	}
	tmpl["prompt"] = prompt
	b, err := json.Marshal(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestFamiliesAcceptLegacyNames: a deployed configuration keying its
// templates by the old vikunja-* names loads as one keyed by the current
// names, each label-mode key as its own family.
func TestFamiliesAcceptLegacyNames(t *testing.T) {
	fams := legacyKeyed(t)
	for key := range legacyLabelModeKeys {
		fams[key] = withPrompt(t, fams["vikunja-implement"], key+" prompt")
	}
	got, err := decodeFamilies(t, fams)
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(maps.Keys(fixture(t).Families))
	want = append(want, slices.Collect(maps.Values(legacyLabelModeKeys))...)
	slices.Sort(want)
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Fatalf("families %q, want %q", keys, want)
	}
	if got[run.TaskImplement].Prompt != fixture(t).Families[run.TaskImplement].Prompt {
		t.Error("the legacy-keyed implement template is not the implement family's")
	}
	for key, family := range legacyLabelModeKeys {
		if got[family].Prompt != key+" prompt" {
			t.Errorf("family %s prompt = %q, want the %s template's", family, got[family].Prompt, key)
		}
	}
}

// TestFamiliesRefuseBothNames: one family configured under its legacy
// name and its current one is refused, not silently merged.
func TestFamiliesRefuseBothNames(t *testing.T) {
	fams := legacyKeyed(t)
	fams["task-followup"] = fams["vikunja-followup"]
	_, err := decodeFamilies(t, fams)
	want := "families: task-followup is configured under its legacy name and its current one"
	if err == nil || err.Error() != want {
		t.Fatalf("err %v, want %q", err, want)
	}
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
// rendering the discuss mode's families, under their current or their
// legacy names, and its discuss profiles, loads and validates (the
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
	legacy, err := decodeFamilies(t, legacyKeyed(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range removedFamilyKeys {
		for _, name := range []string{key, "vikunja-" + strings.TrimPrefix(key, "task-")} {
			if _, ok := legacy[run.Family(name)]; ok {
				t.Errorf("legacy-keyed family %s decoded, want it dropped", name)
			}
		}
	}
	if _, ok := legacy[run.TaskImplement]; !ok {
		t.Errorf("legacy-keyed families %v lack %s: the legacy names are not decoded", slices.Sorted(maps.Keys(legacy)), run.TaskImplement)
	}
	// Any other unknown key is still refused, so a misspelled family does
	// not vanish silently.
	var out dispatch.Families
	if err := json.Unmarshal([]byte(`{"task-discus": {"prompt": "p"}}`), &out); err != nil {
		t.Fatal(err)
	}
	want := "dispatch config: family \"task-discus\" submits no Task"
	if err := (dispatch.Config{Version: "v", Namespace: "kelos-agents", Families: out}).Validate(); err == nil || err.Error() != want {
		t.Fatalf("misspelled family: err %v, want %q", err, want)
	}
}

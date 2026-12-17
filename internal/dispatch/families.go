package dispatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/run"
)

// legacyFamilyKeys maps the name each task family's taskTemplate had
// while its runs came from Vikunja only to its current one. The deployed
// configuration may still key its templates by them; nothing stored
// carries them any more (the v1 migration 202612170134_gordon_names
// renamed the ledger's). The last three are the label-mode template keys
// (OpsFamily and its siblings).
var legacyFamilyKeys = map[string]run.Family{
	"vikunja-implement":     run.TaskImplement,
	"vikunja-followup":      run.TaskFollowUp,
	"vikunja-wake":          run.TaskWake,
	"vikunja-ops":           OpsFamily,
	"vikunja-aws-apply":     AWSApplyFamily,
	"vikunja-ansible-apply": AnsibleApplyFamily,
}

// removedFamilyKeys are the keys of the task families the discuss (plan)
// mode had, under their current and their legacy names: the mode is
// gone, and a deployed configuration that still renders their templates
// loads with them dropped (Families.UnmarshalJSON).
var removedFamilyKeys = []string{
	"task-discuss", "task-followup-answer", "task-followup-discuss", "task-wake-discuss",
	"vikunja-discuss", "vikunja-followup-answer", "vikunja-followup-discuss", "vikunja-wake-discuss",
}

// familyKey is the family a configuration key names: the current name
// for a legacy one, any other key as it is.
func familyKey(name string) run.Family {
	if f, ok := legacyFamilyKeys[name]; ok {
		return f
	}
	return run.Family(name)
}

// Families are the taskTemplates by family. A configuration may key a
// task family by its legacy vikunja-* name (legacyFamilyKeys), which
// decodes as the current one, so a deployed configuration written before
// the rename still loads; naming one family under both names is refused.
// The removed discuss mode's families (removedFamilyKeys) are dropped.
type Families map[run.Family]Family

// UnmarshalJSON decodes the templates, each key read by familyKey.
// A custom decode does not inherit the configuration decoder's
// DisallowUnknownFields, so it refuses unknown fields itself.
func (fs *Families) UnmarshalJSON(b []byte) error {
	var raw map[string]Family
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if raw == nil {
		*fs = nil
		return nil
	}
	out := make(Families, len(raw))
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if slices.Contains(removedFamilyKeys, name) {
			continue
		}
		f := familyKey(name)
		if _, dup := out[f]; dup {
			return fmt.Errorf("families: %s is configured under its legacy name and its current one", f)
		}
		out[f] = raw[name]
	}
	*fs = out
	return nil
}

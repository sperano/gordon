package dispatch

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/run"
)

// removedFamilyKeys are the keys of the task families the discuss (plan)
// mode had: the mode is gone, and a deployed configuration that still
// renders their templates loads with them dropped (Families.UnmarshalJSON).
var removedFamilyKeys = []string{
	"task-discuss", "task-followup-answer", "task-followup-discuss", "task-wake-discuss",
}

// Families are the taskTemplates by family. The removed discuss mode's
// families (removedFamilyKeys) are dropped.
type Families map[run.Family]Family

// UnmarshalJSON decodes the templates, dropping the removed families.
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
	for name, f := range raw {
		if !slices.Contains(removedFamilyKeys, name) {
			out[run.Family(name)] = f
		}
	}
	*fs = out
	return nil
}

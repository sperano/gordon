package dispatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/run"
)

// Families are the taskTemplates by family. A configuration may key a
// task family by its legacy vikunja-* name (run.ParseFamily), which
// decodes as the current one, so a deployed configuration written before
// the rename still loads; naming one family under both names is refused.
type Families map[run.Family]Family

// UnmarshalJSON decodes the templates, each key read by run.ParseFamily.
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
		f := run.ParseFamily(name)
		if _, dup := out[f]; dup {
			return fmt.Errorf("families: %s is configured under its legacy name and its current one", f)
		}
		out[f] = raw[name]
	}
	*fs = out
	return nil
}

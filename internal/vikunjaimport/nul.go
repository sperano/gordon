package vikunjaimport

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// nul is the character Postgres refuses in text and jsonb.
const nul = "\x00"

// escapedNUL is how JSON writes it.
var escapedNUL = []byte(`\u0000`)

// withoutNUL strips every NUL from the text t holds (title, description,
// entries) and from its snapshot's strings and keys, and reports whether
// it found one: Postgres refuses NUL in text and jsonb, so such a task
// would fail on every run.
func withoutNUL(t *store.ImportedTask) bool {
	found := false
	strip := func(s *string) {
		if strings.Contains(*s, nul) {
			*s, found = strings.ReplaceAll(*s, nul, ""), true
		}
	}
	strip(&t.Row.Title)
	strip(&t.Description)
	for i := range t.Entries {
		e := &t.Entries[i]
		for _, f := range []*string{&e.Author, &e.Detail, &e.Ref, &e.Body} {
			strip(f)
		}
	}
	if snap, ok := snapshotWithoutNUL(t.Snapshot); ok {
		t.Snapshot, found = snap, true
	}
	return found
}

// snapshotWithoutNUL is raw with every NUL stripped from its strings and
// keys, decoded and encoded again (so an escaped backslash before
// u0000, a literal text, is never mistaken for one), and true when it
// held one; raw and false otherwise, or when it is no JSON (the store
// refuses it, and the task is reported failed).
func snapshotWithoutNUL(raw json.RawMessage) (json.RawMessage, bool) {
	if !bytes.Contains(raw, escapedNUL) {
		return raw, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return raw, false
	}
	v, found := stripValue(v)
	if !found {
		return raw, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, false
	}
	return out, true
}

// stripValue strips NUL from v's strings and keys, reporting one found.
func stripValue(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		return strings.ReplaceAll(x, nul, ""), strings.Contains(x, nul)
	case []any:
		found := false
		for i, e := range x {
			var f bool
			x[i], f = stripValue(e)
			found = found || f
		}
		return x, found
	case map[string]any:
		out, found := make(map[string]any, len(x)), false
		for k, e := range x {
			e, f := stripValue(e)
			out[strings.ReplaceAll(k, nul, "")] = e
			found = found || f || strings.Contains(k, nul)
		}
		return out, found
	}
	return v, false
}

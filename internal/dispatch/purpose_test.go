package dispatch_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
)

// TestVariantPurposeDecodes: a variant's purpose is read from purpose;
// a variant without one keeps "".
func TestVariantPurposeDecodes(t *testing.T) {
	var v map[string]dispatch.VariantSpec
	dec := json.NewDecoder(strings.NewReader(`{"a":{"purpose":"Routine Go work"},"b":{}}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v["a"].Purpose != "Routine Go work" || v["b"].Purpose != "" {
		t.Fatalf("purposes = %q, %q", v["a"].Purpose, v["b"].Purpose)
	}
}

// TestValidateAcceptsAPurposeOfTheMaximum: one line of MaxPurposeBytes
// is valid.
func TestValidateAcceptsAPurposeOfTheMaximum(t *testing.T) {
	c := fixture(t)
	c.Variants["claude-opus"] = dispatch.VariantSpec{Purpose: strings.Repeat("p", dispatch.MaxPurposeBytes)}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate = %v", err)
	}
}

// TestValidateRefusesABadPurpose: a purpose of more than one line, over
// MaxPurposeBytes or padded with whitespace refuses the configuration,
// naming the variant.
func TestValidateRefusesABadPurpose(t *testing.T) {
	cases := map[string]struct{ purpose, want string }{
		"two lines":       {"Go work\nand more", "dispatch config: variant claude-opus: purpose is more than one line"},
		"carriage return": {"Go work\r", "dispatch config: variant claude-opus: purpose is more than one line"},
		"too long": {strings.Repeat("p", dispatch.MaxPurposeBytes+1),
			"dispatch config: variant claude-opus: purpose is 201 bytes, at most 200"},
		"padded": {" Go work", `dispatch config: variant claude-opus: purpose " Go work" has leading or trailing whitespace`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := fixture(t)
			c.Variants["claude-opus"] = dispatch.VariantSpec{Purpose: tc.purpose}
			if err := c.Validate(); err == nil || err.Error() != tc.want {
				t.Fatalf("Validate = %v, want %q", err, tc.want)
			}
		})
	}
}

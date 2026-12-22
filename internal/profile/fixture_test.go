package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// fixturePath is profiletest's routing fixture, which this package's own
// tests cannot import (profiletest imports profile), read from disk.
const fixturePath = "profiletest/routing.json"

// The fixture's version, default variant, profile names and Renovate
// major-task author and label (profiletest's).
const (
	LegacyVersion       = "hollingsworth-bf18aa5"
	defaultVariant      = "claude-opus"
	ProfileDefault      = "default"
	ProfileImageBuild   = "image-build-submitter"
	ProfilePuckDB       = "puckdb"
	ProfilePuckDBReview = "puckdb-review"
	ProfileMactest      = "mactest"
	RenovateAuthor      = "renovate[bot]"
	RenovateMajor       = "major"
)

// Defaults returns a fresh copy of the fixture configuration, decoded
// onto an empty one with unknown keys refused, as Gordon decodes its
// routing file.
func Defaults() Config {
	b, err := os.ReadFile(fixturePath)
	if err != nil {
		panic(fmt.Sprintf("profile: %s: %v", fixturePath, err))
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		panic(fmt.Sprintf("profile: %s: %v", fixturePath, err))
	}
	return c
}

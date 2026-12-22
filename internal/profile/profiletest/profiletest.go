// Package profiletest is the routing configuration tests start from:
// routing.json, a routing file as Hollingsworth's deployment renders it
// (helm/kelos/values-hollingsworth.yaml at sperano/hollingsworth bf18aa5,
// 2026-11-20, with the Gordon 02 execution profiles). Gordon itself
// starts from an empty configuration and reads every key from its
// deployed routing file; only tests import this package.
package profiletest

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/sperano/gordon/internal/profile"
)

// routing is the fixture routing file, decoded as Gordon decodes the
// deployed one.
//
//go:embed routing.json
var routing []byte

// LegacyVersion is the fixture's version key.
const LegacyVersion = "hollingsworth-bf18aa5"

// The fixture's profile names.
const (
	ProfileDefault      = "default"
	ProfileImageBuild   = "image-build-submitter"
	ProfilePuckDB       = "puckdb"
	ProfileReview       = "review"
	ProfilePuckDBReview = "puckdb-review"
	ProfileMactest      = "mactest"
)

// The author and label of the fixture's Renovate major-task rule.
const (
	RenovateAuthor = "renovate[bot]"
	RenovateMajor  = "major"
)

// Defaults returns a fresh copy of the fixture configuration, decoded
// onto an empty one with unknown keys refused, as Gordon decodes its
// routing file: maps and slices a test changes are its own.
func Defaults() profile.Config {
	var c profile.Config
	dec := json.NewDecoder(bytes.NewReader(routing))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		panic(fmt.Sprintf("profiletest: routing.json: %v", err))
	}
	return c
}

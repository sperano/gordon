package buildtask

import (
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// ErrNoTemplate refuses a build whose artifact has no Task template.
var ErrNoTemplate = errors.New("no build task template")

// Templates are the build Task templates by artifact: Image for the
// container images (image_build.py), TestFlight for the TestFlight
// uploads (mactest's testflight target); nil when the worker has none.
type Templates struct {
	Image      *Template
	TestFlight *Template
}

// For is the template of artifact a ("" is an image): ErrNoTemplate
// when the worker has none for it, or a names no artifact.
func (ts Templates) For(a store.BuildArtifact) (*Template, error) {
	var t *Template
	switch a {
	case "", store.BuildArtifactImage:
		t, a = ts.Image, store.BuildArtifactImage
	case store.BuildArtifactTestFlight:
		t = ts.TestFlight
	}
	if t == nil {
		return nil, fmt.Errorf("%w for %s builds", ErrNoTemplate, a)
	}
	return t, nil
}

// Any reports whether there is a template for some artifact.
func (ts Templates) Any() bool { return ts.Image != nil || ts.TestFlight != nil }

// Deadlines are the activeDeadlineSeconds of each artifact's template;
// an artifact without one is left out.
func (ts Templates) Deadlines() map[store.BuildArtifact]time.Duration {
	out := map[store.BuildArtifact]time.Duration{}
	if ts.Image != nil {
		out[store.BuildArtifactImage] = ts.Image.Deadline
	}
	if ts.TestFlight != nil {
		out[store.BuildArtifactTestFlight] = ts.TestFlight.Deadline
	}
	return out
}

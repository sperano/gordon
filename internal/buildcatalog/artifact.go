package buildcatalog

import (
	"errors"
	"fmt"
)

// Artifact is what an entry's build makes: a container image (the
// default) or a TestFlight upload of an iOS app.
type Artifact string

const (
	// ArtifactImage is a container image, pushed to a registry and pinned
	// by the image build runner: what an entry without artifact builds.
	ArtifactImage Artifact = "image"
	// ArtifactTestFlight is an iOS app archived and uploaded to TestFlight
	// by mactest's testflight target; it has no container platforms.
	ArtifactTestFlight Artifact = "testflight"
)

// DefaultTestFlightMaxAttempts is the onPush maxAttempts of a TestFlight
// entry that sets none: an upload is not idempotent (each attempt takes
// a new build number), so a failed one is reported, not repeated.
const DefaultTestFlightMaxAttempts = 1

// DefaultMaxAttemptsOf is the attempts per SHA of an artifact's build
// whose entry sets none (or has left the catalogue): one for TestFlight,
// DefaultMaxAttempts otherwise.
func DefaultMaxAttemptsOf(a Artifact) int {
	if a == ArtifactTestFlight {
		return DefaultTestFlightMaxAttempts
	}
	return DefaultMaxAttempts
}

// validateArtifact checks the artifact and the platforms it needs: an
// image has at least one linux platform, a TestFlight upload none (an
// empty list is none, like a missing one).
func (img Image) validateArtifact() error {
	switch img.Artifact {
	case ArtifactImage:
		return img.validatePlatforms()
	case ArtifactTestFlight:
		if len(img.Platforms) > 0 {
			return errors.New("platforms is set: a testflight artifact builds no container")
		}
		return nil
	}
	return fmt.Errorf("artifact %q is neither %s nor %s", img.Artifact, ArtifactImage, ArtifactTestFlight)
}

func (img Image) validatePlatforms() error {
	if len(img.Platforms) == 0 {
		return errors.New("platforms is empty")
	}
	for _, p := range img.Platforms {
		if !platformPattern.MatchString(p) {
			return fmt.Errorf("platform %q is neither linux/amd64 nor linux/arm64", p)
		}
	}
	return nil
}

package profiletest

import (
	"os/exec"
	"strings"
	"testing"
)

// gordonCommand is the binary Gordon's image runs.
const gordonCommand = "github.com/sperano/gordon/cmd/gordon"

// TestGordonDoesNotImportTheFixture: the binary never links the fixture,
// so no routing key can fall back to it.
func TestGordonDoesNotImportTheFixture(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", gordonCommand).Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", gordonCommand, err)
	}
	self := "github.com/sperano/gordon/internal/profile/profiletest"
	for _, dep := range strings.Fields(string(out)) {
		if dep == self {
			t.Fatalf("%s imports %s", gordonCommand, self)
		}
	}
}

// TestDefaultsAreFresh: each call returns its own maps, so a test
// changing one does not change the next one's.
func TestDefaultsAreFresh(t *testing.T) {
	a := Defaults()
	a.Profiles[ProfileDefault] = a.Profiles[ProfileReview]
	a.Projects[0].Profiles["implement"] = ProfilePuckDB
	b := Defaults()
	if b.Profiles[ProfileDefault].ServiceAccount != "" || b.Projects[0].Profiles["implement"] != ProfileImageBuild {
		t.Fatalf("Defaults() after a change: profile %+v, project profiles %v", b.Profiles[ProfileDefault], b.Projects[0].Profiles)
	}
}

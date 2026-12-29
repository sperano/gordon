package buildcatalog

import (
	"reflect"
	"testing"
)

// testFlight edits the sample into a TestFlight entry: no platforms.
func testFlight(fields map[string]any) func(map[string]any) {
	return func(e map[string]any) {
		e["artifact"] = "testflight"
		delete(e, "platforms")
		for k, v := range fields {
			e[k] = v
		}
	}
}

func lookupSample(t *testing.T, edit func(map[string]any)) Image {
	t.Helper()
	c, err := Load(catalogueWith(t, edit))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	img, err := c.Lookup("sample", "hollingsworth")
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestLoadTypesATestFlightEntryWithOneAttempt(t *testing.T) {
	img := lookupSample(t, testFlight(map[string]any{
		"onPush": map[string]any{"branches": []any{"main"}, "requiredChecks": []any{"test"}},
	}))
	want := Image{
		Name:        "sample",
		Repository:  "sperano/sample",
		Environment: "hollingsworth",
		Artifact:    ArtifactTestFlight,
		Branches:    []string{"main"},
		OnPush: &OnPush{
			Branches:       []string{"main"},
			RequiredChecks: []string{"test"},
			QuietSeconds:   DefaultQuietSeconds,
			MaxWaitSeconds: DefaultMaxWaitSeconds,
			MaxAttempts:    DefaultTestFlightMaxAttempts,
		},
	}
	if !reflect.DeepEqual(img, want) {
		t.Fatalf("sample = %+v (onPush %+v), want %+v (onPush %+v)", img, *img.OnPush, want, *want.OnPush)
	}
}

func TestLoadKeepsATestFlightEntrysExplicitAttempts(t *testing.T) {
	img := lookupSample(t, testFlight(map[string]any{
		"onPush": map[string]any{"branches": []any{"main"}, "maxAttempts": 2},
	}))
	if img.OnPush.MaxAttempts != 2 {
		t.Fatalf("maxAttempts = %d, want 2", img.OnPush.MaxAttempts)
	}
}

func TestLoadTypesAnEntryWithoutArtifactAsAnImage(t *testing.T) {
	img := lookupSample(t, onPush(nil))
	if img.Artifact != ArtifactImage || img.OnPush.MaxAttempts != DefaultMaxAttempts {
		t.Fatalf("artifact %q, maxAttempts %d; want %q, %d", img.Artifact, img.OnPush.MaxAttempts,
			ArtifactImage, DefaultMaxAttempts)
	}
}

func TestDefaultMaxAttemptsOf(t *testing.T) {
	cases := map[Artifact]int{ArtifactImage: 3, ArtifactTestFlight: 1, "": 3}
	for a, want := range cases {
		if got := DefaultMaxAttemptsOf(a); got != want {
			t.Errorf("DefaultMaxAttemptsOf(%q) = %d, want %d", a, got, want)
		}
	}
}

func TestLoadAcceptsATestFlightEntryWithAnEmptyPlatformsList(t *testing.T) {
	img := lookupSample(t, testFlight(map[string]any{"platforms": []any{}}))
	if img.Artifact != ArtifactTestFlight || len(img.Platforms) != 0 {
		t.Fatalf("artifact %q, platforms %q; want %q, none", img.Artifact, img.Platforms, ArtifactTestFlight)
	}
}

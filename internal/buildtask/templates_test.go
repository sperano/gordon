package buildtask

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

func TestTemplatesForPicksTheArtifactsTemplate(t *testing.T) {
	image, upload := &Template{Deadline: time.Hour}, &Template{Deadline: 40 * time.Minute}
	ts := Templates{Image: image, TestFlight: upload}
	for a, want := range map[store.BuildArtifact]*Template{
		"": image, store.BuildArtifactImage: image, store.BuildArtifactTestFlight: upload,
	} {
		got, err := ts.For(a)
		if err != nil || got != want {
			t.Errorf("For(%q) = %p, %v; want %p", a, got, err, want)
		}
	}
}

func TestTemplatesForRefusesAnArtifactWithoutOne(t *testing.T) {
	cases := []struct {
		ts   Templates
		a    store.BuildArtifact
		want string
	}{
		{Templates{TestFlight: &Template{}}, "", "no build task template for image builds"},
		{Templates{TestFlight: &Template{}}, store.BuildArtifactImage, "no build task template for image builds"},
		{Templates{Image: &Template{}}, store.BuildArtifactTestFlight, "no build task template for testflight builds"},
		{Templates{Image: &Template{}, TestFlight: &Template{}}, "apk", "no build task template for apk builds"},
	}
	for _, tc := range cases {
		_, err := tc.ts.For(tc.a)
		if !errors.Is(err, ErrNoTemplate) || err.Error() != tc.want {
			t.Errorf("For(%q) = %v, want %q", tc.a, err, tc.want)
		}
	}
}

func TestTemplatesAnyAndDeadlines(t *testing.T) {
	cases := []struct {
		name string
		ts   Templates
		any  bool
		want map[store.BuildArtifact]time.Duration
	}{
		{"none", Templates{}, false, map[store.BuildArtifact]time.Duration{}},
		{"image only", Templates{Image: &Template{Deadline: time.Hour}}, true,
			map[store.BuildArtifact]time.Duration{store.BuildArtifactImage: time.Hour}},
		{"testflight only", Templates{TestFlight: &Template{Deadline: time.Minute}}, true,
			map[store.BuildArtifact]time.Duration{store.BuildArtifactTestFlight: time.Minute}},
		{"both", Templates{Image: &Template{Deadline: time.Hour}, TestFlight: &Template{Deadline: time.Minute}}, true,
			map[store.BuildArtifact]time.Duration{store.BuildArtifactImage: time.Hour, store.BuildArtifactTestFlight: time.Minute}},
	}
	for _, tc := range cases {
		if got := tc.ts.Any(); got != tc.any {
			t.Errorf("%s: Any() = %v, want %v", tc.name, got, tc.any)
		}
		if got := tc.ts.Deadlines(); !maps.Equal(got, tc.want) {
			t.Errorf("%s: Deadlines() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

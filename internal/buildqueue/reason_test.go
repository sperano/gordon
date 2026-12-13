package buildqueue

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

func TestShownReason(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	east := time.FixedZone("east", int(time.Hour/time.Second))
	later := now.Add(5 * time.Minute).In(east)
	earlier := now.Add(-time.Second)
	tests := []struct {
		name string
		b    store.ImageBuild
		want string
	}{
		{"queued inside the window", store.ImageBuild{State: store.BuildQueued, NotBefore: &later},
			"quiet window until 2026-11-28T12:05:00Z"},
		{"window ends now", store.ImageBuild{State: store.BuildQueued, NotBefore: &now}, ""},
		{"window ended", store.ImageBuild{State: store.BuildQueued, NotBefore: &earlier}, ""},
		{"no window", store.ImageBuild{State: store.BuildQueued}, ""},
		{"own reason wins", store.ImageBuild{State: store.BuildQueued, NotBefore: &later, Reason: "start failed: boom"},
			"start failed: boom"},
		{"not queued", store.ImageBuild{State: store.BuildCancelled, NotBefore: &later}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShownReason(tt.b, now); got != tt.want {
				t.Fatalf("ShownReason = %q, want %q", got, tt.want)
			}
		})
	}
}

package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakeBuildReader answers FindRequest from builds (by request id), else
// err, else store.ErrBuildNotFound; asked records the ids read.
type fakeBuildReader struct {
	builds map[string]store.ImageBuild
	err    error
	asked  []string
}

func (f *fakeBuildReader) FindRequest(_ context.Context, id string) (store.ImageBuild, error) {
	f.asked = append(f.asked, id)
	if b, ok := f.builds[id]; ok {
		return b, nil
	}
	if f.err != nil {
		return store.ImageBuild{}, f.err
	}
	return store.ImageBuild{}, fmt.Errorf("%w: %s", store.ErrBuildNotFound, id)
}

func cancelBuildCommand(t *testing.T, id string) event.Event {
	t.Helper()
	ev, err := event.ParseCommand([]byte(`{"key":"web-c-1","command":"cancel-build","build":"` + id + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestReadBuild(t *testing.T) {
	running := store.ImageBuild{ID: "push-aaaa-1", Image: "app", Environment: "prod", State: store.BuildRunning}
	done := store.ImageBuild{ID: "b-2", Image: "app", Environment: "prod", State: store.BuildCancelled}
	builds := &fakeBuildReader{builds: map[string]store.ImageBuild{"push-bbbb-1": running, "b-2": done}}
	var log bytes.Buffer
	r := changesReader(t, nil, &log)
	r.ImageBuilds = builds
	for name, tc := range map[string]struct {
		id   string
		want *route.BuildRef
	}{
		"merged id":  {"push-bbbb-1", &route.BuildRef{ID: "push-aaaa-1", Image: "app", Environment: "prod", State: "running"}},
		"finished":   {"b-2", &route.BuildRef{ID: "b-2", Image: "app", Environment: "prod", State: "cancelled", Finished: true}},
		"none found": {"b-3", nil},
	} {
		t.Run(name, func(t *testing.T) {
			st, err := r.Read(context.Background(), cancelBuildCommand(t, tc.id), replay.Ledger{})
			if err != nil || !st.BuildRead {
				t.Fatalf("Read = %+v, %v; want the build read", st, err)
			}
			if (st.Build == nil) != (tc.want == nil) || st.Build != nil && *st.Build != *tc.want {
				t.Fatalf("build %+v, want %+v", st.Build, tc.want)
			}
		})
	}
}

func TestReadBuildFailures(t *testing.T) {
	boom := errors.New("connection refused")
	var log bytes.Buffer
	r := changesReader(t, nil, &log)
	r.ImageBuilds = &fakeBuildReader{err: boom}
	st, err := r.Read(context.Background(), cancelBuildCommand(t, "b-1"), replay.Ledger{})
	if !errors.Is(err, boom) || st.BuildRead || st.Build != nil {
		t.Fatalf("Read = %+v, %v; want unread and the error", st, err)
	}
	r.ImageBuilds = nil
	st, err = r.Read(context.Background(), cancelBuildCommand(t, "b-1"), replay.Ledger{})
	if !errors.Is(err, errNoBuildReader) || st.BuildRead {
		t.Fatalf("Read without a reader = %+v, %v; want errNoBuildReader", st, err)
	}
}

// TestReadBuildNotWhileBuildsAreOff: without a catalogue the router
// refuses the command unread.
func TestReadBuildNotWhileBuildsAreOff(t *testing.T) {
	builds := &fakeBuildReader{}
	var log bytes.Buffer
	r := changesReader(t, nil, &log)
	r.Builds, r.ImageBuilds = nil, builds
	st, err := r.Read(context.Background(), cancelBuildCommand(t, "b-1"), replay.Ledger{})
	if err != nil || st.BuildRead || len(builds.asked) != 0 {
		t.Fatalf("Read = %+v, %v, asked %v; want nothing read", st, err, builds.asked)
	}
}

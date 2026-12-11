package dispatch_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// gordonOnlyKeys tells the keys of Gordon-only tasks, or fails.
type gordonOnlyKeys struct {
	keys map[int64]bool
	err  error
}

func (g gordonOnlyKeys) IsGordonOnly(_ context.Context, key int64) (bool, error) {
	return g.keys[key], g.err
}

// TestKeyedCommentsAsksVikunjaOnlyForItsTasks: a Gordon-only task has
// no comments and Vikunja is not asked; any other task's are Vikunja's;
// a failed check fails the read.
func TestKeyedCommentsAsksVikunjaOnlyForItsTasks(t *testing.T) {
	ctx := context.Background()
	vikunja := &countingComments{body: `[{"id":1}]`}
	k := dispatch.KeyedComments{Vikunja: vikunja, Gordon: gordonOnlyKeys{keys: map[int64]bool{300: true}}}
	if got, err := k.Comments(ctx, 300, 10); err != nil || string(got) != "[]" || vikunja.reads != 0 {
		t.Fatalf("Gordon-only: %s, %v, %d Vikunja reads; want [] and none", got, err, vikunja.reads)
	}
	if got, err := k.Comments(ctx, 2309, 10); err != nil || string(got) != `[{"id":1}]` || vikunja.maxBytes != 10 {
		t.Fatalf("Vikunja task: %s, %v, budget %d", got, err, vikunja.maxBytes)
	}
	down := errors.New("db down")
	k.Gordon = gordonOnlyKeys{err: down}
	if _, err := k.Comments(ctx, 2309, 10); !errors.Is(err, down) {
		t.Fatalf("failed check: %v", err)
	}
}

// TestGordonOnlyDatum: a run's gordon_only is the fresh task's: true for
// a task only Gordon holds, false for one Vikunja holds.
func TestGordonOnlyDatum(t *testing.T) {
	for _, only := range []bool{false, true} {
		cfg := fixture(t)
		f := cfg.Families[run.TaskImplement]
		f.Prompt = "only={{.gordon_only}} task={{.task}}"
		cfg.Families[run.TaskImplement] = f
		s := taskUpdated(vikunjaTask(gordonID), "claude-opus")
		s.state.Task.GordonOnly = only
		dec := prepareWith(t, cfg, &countingComments{}, s)
		want := "only=false"
		if only {
			want = "only=true"
		}
		if prompt := dec.Families[0].Runs[0].Task.Spec.Prompt; !strings.HasPrefix(prompt, want+" task=") {
			t.Fatalf("prompt %q, want %s", prompt, want)
		}
	}
}

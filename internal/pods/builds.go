package pods

import (
	"context"

	"github.com/sperano/gordon/internal/fonderie"
)

// Builds is fonderie's build queues as the web mode relays them
// (*fonderie.Relay): what describes an image build's pod, which the
// runs table never names.
type Builds interface {
	State(ctx context.Context) fonderie.State
}

// shortSHALength is the characters of a commit a description shows (the
// builds page's too).
const shortSHALength = 7

// buildsByTask are the builds of b's latest snapshot by their Kelos Task
// name: running, pending and finished. Nil b, no snapshot yet or no
// build with a Task name gives none.
func buildsByTask(ctx context.Context, b Builds) map[string]fonderie.Build {
	if b == nil {
		return nil
	}
	snap := b.State(ctx).Snapshot
	if snap == nil {
		return nil
	}
	out := map[string]fonderie.Build{}
	add := func(build fonderie.Build) {
		if build.TaskName != "" {
			out[build.TaskName] = build
		}
	}
	for _, q := range snap.Queues {
		for _, build := range q.Finished {
			add(build)
		}
		for _, build := range q.Pending {
			add(build)
		}
		if q.Running != nil {
			add(*q.Running)
		}
	}
	return out
}

// describeBuild describes the pod of image build b: its image and
// environment, the ref (or, without one, the branch) and commit it
// builds, and what requested it; a branch beside a ref shows only when
// it differs from it.
func describeBuild(b fonderie.Build) Description {
	text := "image build of " + b.Image
	if b.Environment != "" {
		text += " for " + b.Environment
	}
	switch {
	case b.Ref == "" && b.Branch != "":
		text += ", " + b.Branch
	case b.Ref != "":
		text += ", " + b.Ref
		if b.Branch != "" && b.Branch != b.Ref {
			text += " (" + b.Branch + ")"
		}
	}
	if b.SHA != "" {
		text += " at " + shortSHA(b.SHA)
	}
	if b.Source != "" {
		text += " (" + b.Source + ")"
	}
	return Description{Kind: KindRun, Text: text}
}

func shortSHA(sha string) string {
	if len(sha) <= shortSHALength {
		return sha
	}
	return sha[:shortSHALength]
}

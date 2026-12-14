package pods

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// Builds reads the image builds by their Kelos Task name
// (store.Store.BuildsByTask): what describes an image build's pod, which
// the runs table never names. A name no build has is left out.
type Builds interface {
	BuildsByTask(ctx context.Context, names []string) (map[string]store.ImageBuild, error)
}

// shortSHALength is the characters of a commit a description shows (the
// builds page's too).
const shortSHALength = 7

// describeBuild describes the pod of image build b: its image and
// environment, the ref (or, without one, the branch) and commit it
// builds, and what requested it; a branch beside a ref shows only when
// it differs from it.
func describeBuild(b store.ImageBuild) Description {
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
		text += " (" + string(b.Source) + ")"
	}
	return Description{Kind: KindRun, Text: text}
}

func shortSHA(sha string) string {
	if len(sha) <= shortSHALength {
		return sha
	}
	return sha[:shortSHALength]
}

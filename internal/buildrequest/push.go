package buildrequest

import (
	"slices"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/sperano/gordon/internal/buildcatalog"
)

const (
	// PushRequesterPrefix starts a push request's requester, before the
	// pusher's name.
	PushRequesterPrefix = "github:"
	// UnknownPusher is the pusher of a push that names none.
	UnknownPusher = "unknown"
	// ReconcileRequester is the requester of every reconcile request.
	ReconcileRequester = "gordon:reconcile"
)

// RepositoryImages lists, in the catalogue's order, the images with
// onPush automation of repository, whatever their branches.
func RepositoryImages(images []buildcatalog.Image, repository string) []buildcatalog.Image {
	var out []buildcatalog.Image
	for _, img := range images {
		if img.OnPush != nil && img.Repository == repository {
			out = append(out, img)
		}
	}
	return out
}

// BranchImages keeps, in order, the images whose onPush.branches hold
// branch. images must have onPush.
func BranchImages(images []buildcatalog.Image, branch string) []buildcatalog.Image {
	var out []buildcatalog.Image
	for _, img := range images {
		if slices.Contains(img.OnPush.Branches, branch) {
			out = append(out, img)
		}
	}
	return out
}

// HasFilePatterns reports whether img's push builds depend on the changed
// files. img must have onPush.
func HasFilePatterns(img buildcatalog.Image) bool {
	fp := img.OnPush.FilePatterns
	return len(fp.Include) > 0 || len(fp.Exclude) > 0
}

// Admitted keeps, in order, the images whose onPush.filePatterns admit
// files. images must have onPush.
func Admitted(images []buildcatalog.Image, files []string) []buildcatalog.Image {
	var out []buildcatalog.Image
	for _, img := range images {
		fp := img.OnPush.FilePatterns
		if MatchesFilePaths(files, fp.Include, fp.Exclude) {
			out = append(out, img)
		}
	}
	return out
}

// MatchesFilePaths is Kelos' filePatterns rule (kelos internal/source
// MatchesFilePaths), with its doublestar globs: without patterns every
// push passes; otherwise the files matching an exclude glob are removed,
// and a push passes when a file remains and, with include globs, a
// remaining file matches one.
func MatchesFilePaths(files, include, exclude []string) bool {
	if len(include) == 0 && len(exclude) == 0 {
		return true
	}
	remaining := slices.DeleteFunc(slices.Clone(files), func(f string) bool { return matchesAny(exclude, f) })
	if len(remaining) == 0 {
		return false
	}
	if len(include) == 0 {
		return true
	}
	return slices.ContainsFunc(remaining, func(f string) bool { return matchesAny(include, f) })
}

// matchesAny reports whether file matches one of globs; a malformed glob
// matches nothing, as in Kelos.
func matchesAny(globs []string, file string) bool {
	return slices.ContainsFunc(globs, func(g string) bool {
		ok, _ := doublestar.Match(g, file)
		return ok
	})
}

// PushRequest is the branch-head request a push of sha to branch, by
// pusher, makes for img.
func PushRequest(img buildcatalog.Image, branch, sha, pusher string) Request {
	return Request{
		ID:    HeadID(PushIDPrefix, img.Name, img.Environment, sha),
		Image: img.Name, Environment: img.Environment, Kind: KindBranchHead,
		Branch: branch, SHA: sha, RequestedBy: PushRequesterPrefix + trimmedOr(pusher, UnknownPusher),
		Source: SourcePush,
	}
}

// ReconcileRequest is the branch-head request the reconcile ticker makes
// for img's branch head sha.
func ReconcileRequest(img buildcatalog.Image, branch, sha string) Request {
	return Request{
		ID:    HeadID(ReconcileIDPrefix, img.Name, img.Environment, sha),
		Image: img.Name, Environment: img.Environment, Kind: KindBranchHead,
		Branch: branch, SHA: sha, RequestedBy: ReconcileRequester, Source: SourceReconcile,
	}
}

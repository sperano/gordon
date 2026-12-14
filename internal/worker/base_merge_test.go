package worker

import "testing"

// TestSameChanges pins what a merge may change against the base: the
// reviewed files, each with the reviewed status and rename source and
// the reviewed blob or, where the base changed the file too, the reviewed
// hunks wherever they now start.
func TestSameChanges(t *testing.T) {
	file := func(name, status, sha, patch string) ChangedFile {
		return ChangedFile{Filename: name, Status: status, SHA: sha, Patch: patch}
	}
	ownPatch := "@@ -1,3 +1,3 @@ func a\n x\n-y\n+z"
	movedPatch := "@@ -40,3 +40,3 @@ func a\n x\n-y\n+z"
	renamed := func(from string) ChangedFile {
		return ChangedFile{Filename: "r.go", Status: "renamed", SHA: "f5", PreviousFilename: from}
	}
	own := []ChangedFile{file("a.go", "modified", "f1", ownPatch), file("b.go", "added", "f2", "@@ -0,0 +1 @@\n+b"),
		renamed("old/r.go")}
	base := []ChangedFile{file("a.go", "modified", "f8", "")}
	cases := []struct {
		name string
		now  []ChangedFile
		want bool
	}{
		{"same blobs", own, true},
		{"shared file, hunks moved", []ChangedFile{file("a.go", "modified", "f3", movedPatch), own[1], own[2]}, true},
		{"shared file, other hunks", []ChangedFile{file("a.go", "modified", "f3", "@@ -40,3 +40,3 @@\n x\n-y\n+w"), own[1], own[2]}, false},
		{"shared file, no patch", []ChangedFile{file("a.go", "modified", "f3", ""), own[1], own[2]}, false},
		{"unshared file, other blob", []ChangedFile{own[0], file("b.go", "added", "f4", "@@ -0,0 +1 @@\n+b"), own[2]}, false},
		{"other status", []ChangedFile{own[0], file("b.go", "modified", "f2", ""), own[2]}, false},
		{"other file", []ChangedFile{own[0], file("c.go", "added", "f2", ""), own[2]}, false},
		{"one file less", own[:2], false},
		{"same rename", []ChangedFile{own[0], own[1], renamed("old/r.go")}, true},
		{"rename from another file", []ChangedFile{own[0], own[1], renamed("other/r.go")}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sameChanges(own, c.now, base); got != c.want {
				t.Errorf("sameChanges = %v, want %v", got, c.want)
			}
		})
	}
}

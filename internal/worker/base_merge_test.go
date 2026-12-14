package worker

import "testing"

// TestSameChanges pins what a merge may change against the base: the
// reviewed files, each with the reviewed blob or, where the base changed
// the file too, the reviewed hunks wherever they now start.
func TestSameChanges(t *testing.T) {
	file := func(name, status, sha, patch string) ChangedFile {
		return ChangedFile{Filename: name, Status: status, SHA: sha, Patch: patch}
	}
	ownPatch := "@@ -1,3 +1,3 @@ func a\n x\n-y\n+z"
	movedPatch := "@@ -40,3 +40,3 @@ func a\n x\n-y\n+z"
	own := []ChangedFile{file("a.go", "modified", "f1", ownPatch), file("b.go", "added", "f2", "@@ -0,0 +1 @@\n+b")}
	base := []ChangedFile{file("a.go", "modified", "f8", "")}
	cases := []struct {
		name string
		now  []ChangedFile
		want bool
	}{
		{"same blobs", own, true},
		{"shared file, hunks moved", []ChangedFile{file("a.go", "modified", "f3", movedPatch), own[1]}, true},
		{"shared file, other hunks", []ChangedFile{file("a.go", "modified", "f3", "@@ -40,3 +40,3 @@\n x\n-y\n+w"), own[1]}, false},
		{"shared file, no patch", []ChangedFile{file("a.go", "modified", "f3", ""), own[1]}, false},
		{"unshared file, other blob", []ChangedFile{own[0], file("b.go", "added", "f4", "@@ -0,0 +1 @@\n+b")}, false},
		{"other status", []ChangedFile{own[0], file("b.go", "modified", "f2", "")}, false},
		{"other file", []ChangedFile{own[0], file("c.go", "added", "f2", "")}, false},
		{"one file less", own[:1], false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sameChanges(own, c.now, base); got != c.want {
				t.Errorf("sameChanges = %v, want %v", got, c.want)
			}
		})
	}
}

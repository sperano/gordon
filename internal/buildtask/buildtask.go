// Package buildtask is the Kelos Task of an image build (fonderie's
// internal/kelos moved into Gordon): the template Hollingsworth gives
// the worker and its checks, the Task's name and Gordon's labels on it,
// and the runner's result read back from an ended Task. It talks to no
// API: internal/buildrun creates, deletes and observes the Tasks. It never
// chooses what a Task runs: the template carries the image,
// ServiceAccount, mounts and profile labels; Gordon fills only the request
// fields, the name, the namespace and its own labels.
package buildtask

import (
	"strconv"

	"github.com/sperano/gordon/internal/kelos"
)

// Labels Gordon puts on a build's Task: LabelBuild (the build id)
// selects them, LabelAttempt is the attempt. A Task of that name is
// adopted only when both are the build's.
const (
	// reservedPrefix starts every label Gordon owns: a template may set
	// none.
	reservedPrefix = "gordon.spe.quebec/"
	LabelBuild     = reservedPrefix + "image-build"
	LabelAttempt   = reservedPrefix + "image-build-attempt"
)

// Owner is the build attempt a Task's labels name.
type Owner struct {
	BuildID string
	Attempt int
}

// Labels are the labels that mark a Task as o's.
func (o Owner) Labels() map[string]string {
	return map[string]string{LabelBuild: o.BuildID, LabelAttempt: strconv.Itoa(o.Attempt)}
}

// OwnerOf reads the build attempt t's labels name; false when either is
// missing or the attempt is no positive number.
func OwnerOf(t kelos.Task) (Owner, bool) {
	id := t.Metadata.Labels[LabelBuild]
	attempt, err := strconv.Atoi(t.Metadata.Labels[LabelAttempt])
	if id == "" || err != nil || attempt < 1 {
		return Owner{}, false
	}
	return Owner{BuildID: id, Attempt: attempt}, true
}

// Owns reports whether t's labels are both o's.
func (o Owner) Owns(t kelos.Task) bool {
	got, ok := OwnerOf(t)
	return ok && got == o
}

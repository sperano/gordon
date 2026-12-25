package route_test

import "github.com/sperano/gordon/internal/tasklabel"

// The Task label and annotation keys the readiness gate reads.
var (
	taskLabel     = tasklabel.Name(tasklabel.Task)
	roleLabel     = tasklabel.Name(tasklabel.Role)
	prKey         = tasklabel.Name(tasklabel.PR)
	repositoryKey = tasklabel.Name(tasklabel.Repository)
	shaKey        = tasklabel.Name(tasklabel.SHA)
)

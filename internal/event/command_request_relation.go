package event

import (
	"fmt"
	"slices"
)

// CommandRequestRelation is a new task's relation to the task an
// earlier create-task makes, known by that command's project and key
// before the task exists: the new task stands to it as Kind says.
type CommandRequestRelation struct {
	Kind    RelationKind `json:"kind"`
	Project string       `json:"project"`
	Key     string       `json:"key"`
}

// RequestRelationKinds are the kinds a request relation takes: no
// parent or subtask, which a create-task of its own would make.
var RequestRelationKinds = []RelationKind{RelationRelated, RelationBlockedBy, RelationBlocking}

// validRequestRelations checks a new task's request relations: each of
// RequestRelationKinds, naming a valid project and key, each
// create-task once.
func (n CommandNewTask) validRequestRelations() error {
	for i, r := range n.RequestRelations {
		switch {
		case !slices.Contains(RequestRelationKinds, r.Kind):
			return fmt.Errorf("%w: request relation kind %q: one of %v", ErrMalformed, r.Kind, RequestRelationKinds)
		case validProjectName(r.Project) != nil:
			return validProjectName(r.Project)
		case !validKey(r.Key):
			return errBadKey()
		case slices.ContainsFunc(n.RequestRelations[:i], func(o CommandRequestRelation) bool {
			return o.Project == r.Project && o.Key == r.Key
		}):
			return fmt.Errorf("%w: create-task %s/%s is related twice", ErrMalformed, r.Project, r.Key)
		}
	}
	return nil
}

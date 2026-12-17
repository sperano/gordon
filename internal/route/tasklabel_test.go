package route_test

import (
	"strings"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/tasklabel"
)

// The Task label and annotation keys the readiness gate reads, under the
// new prefix; withLegacyKeys moves them to the legacy one.
var (
	taskLabel     = tasklabel.Name(tasklabel.Task)
	roleLabel     = tasklabel.Name(tasklabel.Role)
	prKey         = tasklabel.Name(tasklabel.PR)
	repositoryKey = tasklabel.Name(tasklabel.Repository)
	shaKey        = tasklabel.Name(tasklabel.SHA)
)

// legacyKeys is m with every key under tasklabel.Prefix moved to
// tasklabel.LegacyPrefix.
func legacyKeys(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range m {
		if rest, ok := strings.CutPrefix(k, tasklabel.Prefix); ok {
			k = tasklabel.LegacyPrefix + rest
		}
		out[k] = v
	}
	return out
}

// withLegacyKeys is rd with its Kelos Tasks' keys moved to the legacy
// prefix: a Task rendered before the rename.
func withLegacyKeys(rd route.Readiness) route.Readiness {
	tasks := make([]route.KelosTask, len(rd.Tasks))
	for i, t := range rd.Tasks {
		t.Labels, t.Annotations = legacyKeys(t.Labels), legacyKeys(t.Annotations)
		tasks[i] = t
	}
	rd.Tasks = tasks
	return rd
}

// keyed is a readiness state and the prefix its Kelos Tasks' keys use.
type keyed struct {
	prefix string
	rd     route.Readiness
}

// bothKeys is rd with its Tasks' keys under the new prefix, then the
// legacy one.
func bothKeys(rd route.Readiness) []keyed {
	return []keyed{{"new keys", rd}, {"legacy keys", withLegacyKeys(rd)}}
}

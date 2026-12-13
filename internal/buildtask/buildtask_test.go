package buildtask

import (
	"maps"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

func labelled(labels map[string]string) kelos.Task {
	return kelos.Task{Metadata: kelos.Metadata{Name: "t", Labels: labels}}
}

func TestOwnerOf(t *testing.T) {
	cases := map[string]struct {
		labels map[string]string
		want   Owner
		ok     bool
	}{
		"both":          {map[string]string{LabelBuild: "m1", LabelAttempt: "2"}, Owner{"m1", 2}, true},
		"no build":      {map[string]string{LabelAttempt: "2"}, Owner{}, false},
		"empty build":   {map[string]string{LabelBuild: "", LabelAttempt: "2"}, Owner{}, false},
		"no attempt":    {map[string]string{LabelBuild: "m1"}, Owner{}, false},
		"attempt zero":  {map[string]string{LabelBuild: "m1", LabelAttempt: "0"}, Owner{}, false},
		"attempt words": {map[string]string{LabelBuild: "m1", LabelAttempt: "two"}, Owner{}, false},
		"no labels":     {nil, Owner{}, false},
	}
	for name, c := range cases {
		got, ok := OwnerOf(labelled(c.labels))
		if got != c.want || ok != c.ok {
			t.Errorf("%s: OwnerOf = %+v, %v; want %+v, %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestOwnsNeedsBothLabels(t *testing.T) {
	o := Owner{BuildID: "m1", Attempt: 2}
	if want := map[string]string{LabelBuild: "m1", LabelAttempt: "2"}; !maps.Equal(o.Labels(), want) {
		t.Fatalf("Labels = %v, want %v", o.Labels(), want)
	}
	for name, c := range map[string]struct {
		labels map[string]string
		want   bool
	}{
		"same":          {o.Labels(), true},
		"other build":   {map[string]string{LabelBuild: "m2", LabelAttempt: "2"}, false},
		"other attempt": {map[string]string{LabelBuild: "m1", LabelAttempt: "1"}, false},
		"unlabelled":    {nil, false},
	} {
		if got := o.Owns(labelled(c.labels)); got != c.want {
			t.Errorf("%s: Owns = %v, want %v", name, got, c.want)
		}
	}
}

package submit

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/tasklabel"
)

// TestListEachListsATaskBothSelectorsSelectOnce: a Task labelled under
// both prefixes is listed once, after the first selector's Tasks and
// before the second selector's own.
func TestListEachListsATaskBothSelectorsSelectOnce(t *testing.T) {
	srv := kelostest.New(route.KelosNamespace)
	t.Cleanup(srv.Close)
	api := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	srv.Put(agentTask("new", "7", "", kelos.PhaseRunning))
	srv.Put(dualPrefixAgentTask("dual", "7", kelos.PhaseRunning))
	srv.Put(legacyAgentTask("legacy", "7", "", kelos.PhaseRunning))
	tasks, err := listEach(context.Background(), api, []string{tasklabel.Prefix + tasklabel.Task + "=7",
		tasklabel.LegacyPrefix + tasklabel.Task + "=7"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tk := range tasks {
		got = append(got, tk.Metadata.Name)
	}
	if want := []string{"new", "dual", "legacy"}; !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
}

// failingSelector is a TaskAPI whose List fails on the selector it names.
type failingSelector struct {
	TaskAPI
	fail string
	err  error
}

func (f failingSelector) List(_ context.Context, sel string) ([]kelos.Task, error) {
	if sel == f.fail {
		return nil, f.err
	}
	return []kelos.Task{{Metadata: kelos.Metadata{Name: sel}}}, nil
}

// TestListEachFailsOnAnySelectorsError: a failing second selector fails
// the whole listing, the first selector's Tasks dropped.
func TestListEachFailsOnAnySelectorsError(t *testing.T) {
	boom := errors.New("boom")
	tasks, err := listEach(context.Background(), failingSelector{fail: "b", err: boom}, []string{"a", "b"})
	if !errors.Is(err, boom) || tasks != nil {
		t.Fatalf("listEach = %v, %v, want nil, boom", tasks, err)
	}
}

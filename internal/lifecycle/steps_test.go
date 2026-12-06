package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
)

// TestStepsNoticesPostTheDecisionsText: a post-merge steps notice posts
// the text its decision rendered, once, with its action marker.
func TestStepsNoticesPostTheDecisionsText(t *testing.T) {
	for _, kind := range []string{notice.StepsWaiting, notice.StepsFailed, notice.StepsDone} {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		ex := executor(f, nil)
		a := action.New(action.PostNotice, action.VikunjaTask(5), kind)
		a.Key += ":vik-5-sillage-step1-01234567"
		a.Detail = "<p>" + kind + " text</p>" + notice.Marker(kind, "")
		for range 2 {
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
		}
		if cs := f.comments[5]; len(cs) != 1 || cs[0].Comment != a.Detail+notice.ActionMarker(a.Key) {
			t.Fatalf("%s comments %+v, want the decision's text once", kind, cs)
		}
	}
}

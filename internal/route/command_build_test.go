package route_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func cancelBuildDelivery(t *testing.T, id string) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "web-c-1", Name: event.CommandCancelBuild, Build: id})
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Body: raw}
}

func cancelBuildEvent(t *testing.T, id string) event.Event {
	t.Helper()
	ev, err := event.ParseCommand(cancelBuildDelivery(t, id).Body)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestCancelBuildReadsItsBuild: the build is read only while image
// builds are on.
func TestCancelBuildReadsItsBuild(t *testing.T) {
	ev := cancelBuildEvent(t, "b-1")
	if got := buildRouter(t).Reads(ev); got != (route.Reads{Build: "b-1"}) {
		t.Errorf("reads %+v, want the build", got)
	}
	if got := router().Reads(ev); got != (route.Reads{}) {
		t.Errorf("reads while builds are off %+v, want none", got)
	}
}

func TestCancelBuildActsOnAnActiveBuild(t *testing.T) {
	st := route.State{BuildRead: true, Build: &route.BuildRef{ID: "push-0a1b2c3d4e5f-708c91", Image: "app",
		Environment: "lab", State: "queued"}}
	d := buildRouter(t).DecideAuthenticated(cancelBuildDelivery(t, "push-0a1b2c3d4e5f-708c91"), st, replay.Ledger{})
	if d.Outcome != route.Act || d.DeliveryKey != "command/global/web-c-1" || len(d.Families) != 1 {
		t.Fatalf("decision %+v, want one acted global command", d)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := action.CancelBuild("app", "lab", "push-0a1b2c3d4e5f-708c91", "eric", "web-c-1")
	if len(fd.Actions) != 1 || fd.Actions[0] != want {
		t.Fatalf("actions %+v, want %+v", fd.Actions, want)
	}
}

// TestCancelBuildOfAMergedIDCancelsTheMergingRow: the action names the
// row the reader found, not the id the command sent.
func TestCancelBuildOfAMergedIDCancelsTheMergingRow(t *testing.T) {
	st := route.State{BuildRead: true, Build: &route.BuildRef{ID: "push-aaaa-1", Image: "app", Environment: "lab",
		State: "waiting"}}
	d := buildRouter(t).DecideAuthenticated(cancelBuildDelivery(t, "push-bbbb-1"), st, replay.Ledger{})
	if fd := d.Families[0]; len(fd.Actions) != 1 || fd.Actions[0].Value != "push-aaaa-1" {
		t.Fatalf("actions %+v, want the merging row's cancel", fd.Actions)
	}
}

func TestCancelBuildRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		r       route.Router
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		"image builds off": {router(), route.State{}, route.Ignore, route.ReasonImageBuildsOff},
		"unread":           {buildRouter(t), route.State{}, route.Retry, route.ReasonStateUnavailable},
		"no such build":    {buildRouter(t), route.State{BuildRead: true}, route.Ignore, route.ReasonBuildNotFound},
		"finished": {buildRouter(t), route.State{BuildRead: true, Build: &route.BuildRef{ID: "b-1", Image: "app",
			Environment: "lab", State: "succeeded", Finished: true}}, route.Ignore, route.ReasonBuildFinished},
	} {
		t.Run(name, func(t *testing.T) {
			d := tc.r.DecideAuthenticated(cancelBuildDelivery(t, "b-1"), tc.st, replay.Ledger{})
			if len(d.Families) != 1 {
				t.Fatalf("decision %+v, want one family", d)
			}
			expectFamily(t, d.Families[0], run.TaskCommand, tc.outcome, tc.reason)
			if len(d.Families[0].Actions) != 0 {
				t.Fatalf("actions %+v, want none", d.Families[0].Actions)
			}
		})
	}
}

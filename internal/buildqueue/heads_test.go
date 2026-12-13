package buildqueue_test

import (
	"context"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
)

func reconcileReq(id, sha string) buildqueue.Request {
	r := push(id, "main", sha)
	r.Source, r.RequestedBy = store.BuildSourceReconcile, "fonderie:reconcile"
	return r
}

// finishedRow is a branch-head row of app on main, finished at sec.
func finishedRow(id, sha string, state store.BuildState, sec int) store.ImageBuild {
	b := headRow(id, "main", state)
	b.SHA, b.Ref = sha, sha
	at := t0.Add(time.Duration(sec) * time.Second)
	b.FinishedAt = &at
	return b
}

func TestSubmitNewHeadQueuesAnUnknownHead(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		h.insert(t, finishedRow("old", shaA, store.BuildSucceeded, 1))
		b, outcome, err := h.s.SubmitNewHead(context.Background(), reconcileReq("r1", shaB))
		if err != nil || outcome != buildqueue.OutcomeCreated || b.ID != "r1" {
			t.Fatalf("SubmitNewHead = %s, %v, %v; want r1 created", b.ID, outcome, err)
		}
		if got := h.get(t, "r1"); got.SHA != shaB || got.Source != store.BuildSourceReconcile {
			t.Fatalf("row = %+v, want sha B from reconcile", got)
		}
	})
}

func TestSubmitNewHeadSkipsAKnownHead(t *testing.T) {
	running := headRow("run", "main", store.BuildRunning)
	queued := headRow("q", "main", store.BuildQueued)
	manualSame := row("man", "app", store.BuildWaiting, 0)
	manualSame.SHA = shaA
	queuedOther := headRow("qb", "main", store.BuildQueued)
	queuedOther.SHA, queuedOther.Ref = shaB, shaB
	cases := []struct {
		name string
		rows []store.ImageBuild
		want string
	}{
		{"pending", []store.ImageBuild{queued}, "q"},
		{"running", []store.ImageBuild{running}, "run"},
		{"pending manual of the sha", []store.ImageBuild{manualSame}, "man"},
		{"last succeeded", []store.ImageBuild{finishedRow("ok", shaA, store.BuildSucceeded, 2),
			finishedRow("older", shaB, store.BuildSucceeded, 1)}, "ok"},
		{"last superseded", []store.ImageBuild{finishedRow("sup", shaA, store.BuildSuperseded, 1)}, "sup"},
		{"last built before a failure", []store.ImageBuild{finishedRow("ok", shaA, store.BuildSucceeded, 1),
			finishedRow("bad", shaB, store.BuildFailed, 2)}, "ok"},
		{"pending of the branch at another sha", []store.ImageBuild{queuedOther}, "qb"},
		{"cancelled", []store.ImageBuild{finishedRow("gone", shaA, store.BuildCancelled, 1)}, "gone"},
		{"latest cancelled", []store.ImageBuild{finishedRow("gone", shaA, store.BuildCancelled, 1),
			finishedRow("gone2", shaA, store.BuildCancelled, 2), finishedRow("built", shaB, store.BuildSucceeded, 3)}, "gone2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, h *harness) {
				for _, b := range tc.rows {
					h.insert(t, b)
				}
				b, outcome, err := h.s.SubmitNewHead(context.Background(), reconcileReq("r1", shaA))
				if err != nil || outcome != buildqueue.OutcomeKnown || b.ID != tc.want {
					t.Fatalf("SubmitNewHead = %s, %v, %v; want %s known", b.ID, outcome, err, tc.want)
				}
				if _, err := h.s.Get(context.Background(), "r1"); err == nil {
					t.Fatal("r1 was stored")
				}
			})
		})
	}
}

func TestSubmitNewHeadQueuesPastARunningRowAtAnotherSHA(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		running := headRow("run", "main", store.BuildRunning)
		running.SHA, running.Ref = shaB, shaB
		h.insert(t, running)
		b, outcome, err := h.s.SubmitNewHead(context.Background(), reconcileReq("r1", shaA))
		if err != nil || outcome != buildqueue.OutcomeCreated || b.ID != "r1" {
			t.Fatalf("SubmitNewHead = %s, %v, %v; want r1 created: only a pending row "+
				"of the branch at another sha holds the head back", b.ID, outcome, err)
		}
	})
}

func TestSubmitNewHeadIgnoresOtherKeysAndOlderBuilds(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		other := headRow("other", "main", store.BuildQueued)
		other.Image = "plain"
		h.insert(t, other)
		otherEnv := finishedRow("lab", shaA, store.BuildCancelled, 3)
		otherEnv.Environment = "lab"
		h.insert(t, otherEnv)
		dev := headRow("dev", "dev", store.BuildQueued)
		dev.SHA, dev.Ref = shaC, shaC
		h.insert(t, dev)
		h.insert(t, finishedRow("old", shaA, store.BuildSucceeded, 1))
		h.insert(t, finishedRow("new", shaB, store.BuildSucceeded, 2))
		h.insert(t, finishedRow("gone", shaC, store.BuildCancelled, 4))
		_, outcome, err := h.s.SubmitNewHead(context.Background(), reconcileReq("r1", shaA))
		if err != nil || outcome != buildqueue.OutcomeCreated {
			t.Fatalf("SubmitNewHead = %v, %v; want created: A is not the last built, "+
				"and only another environment or sha was cancelled", outcome, err)
		}
	})
}

func TestLastBuilt(t *testing.T) {
	eachStore(t, func(t *testing.T, h *harness) {
		ctx := context.Background()
		if _, found, err := h.s.LastBuilt(ctx, "app", "prod"); err != nil || found {
			t.Fatalf("LastBuilt on an empty key = %v, %v; want not found", found, err)
		}
		h.insert(t, finishedRow("ok", shaA, store.BuildSucceeded, 1))
		h.insert(t, finishedRow("bad", shaB, store.BuildFailed, 2))
		h.insert(t, finishedRow("gone", shaC, store.BuildCancelled, 3))
		b, found, err := h.s.LastBuilt(ctx, "app", "prod")
		if err != nil || !found || b.ID != "ok" {
			t.Fatalf("LastBuilt = %s, %v, %v; want ok", b.ID, found, err)
		}
	})
}

func TestHeadRequestID(t *testing.T) {
	// The suffix is the first 6 hex digits of SHA-256("app\x00prod"),
	// e61b11..., and of SHA-256("app\x00lab"), 708c91...
	if got := buildqueue.HeadRequestID("push", "app", "prod", shaA); got != "push-aaaaaaaaaaaa-e61b11" {
		t.Fatalf("HeadRequestID = %q, want push-aaaaaaaaaaaa-e61b11", got)
	}
	if got := buildqueue.HeadRequestID("reconcile", "app", "lab", shaB); got != "reconcile-bbbbbbbbbbbb-708c91" {
		t.Fatalf("HeadRequestID = %q, want reconcile-bbbbbbbbbbbb-708c91", got)
	}
	if got := buildqueue.HeadRequestID("reconcile", "a-long-image-name-20", "env", shaA); !store.ValidBuildID(got) {
		t.Fatalf("HeadRequestID = %q is not a valid request id", got)
	}
}

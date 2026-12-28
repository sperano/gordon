package worker

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// ciRuns are PR 4's head checks: vigie's CI check with conclusion,
// its reviewer passed.
func ciRuns(conclusion string) []event.CheckRun {
	return []event.CheckRun{{ID: 1, Name: "check", Status: "completed", Conclusion: conclusion},
		{ID: 2, Name: "review/pr-challenger", Status: "completed", Conclusion: "success"}}
}

// ciReader reads PR 4 with ciRuns(conclusion), no review bots (so the
// linked task is read for nothing else), its linked task's row naming
// claude-sonnet, and accounts.
func ciReader(conclusion string, accounts AccountSettingsReader) (*readinessFakes, StateReader) {
	cfg := profiletest.Defaults()
	cfg.Policy.ReviewBots = nil
	f := &readinessFakes{runs: ciRuns(conclusion),
		linked: &store.LinkedTask{Project: "vigie", Agent: "claude-sonnet", Resources: route.Resources{Cores: "4"}}}
	sr := readinessReader(f, cfg, candidatePR(4, rdHead))
	sr.Accounts, sr.Now = accounts, accountsClock
	return f, sr
}

// TestStateReaderReadsTheCIFixesLinkedTask: a head whose configured CI
// check failed reads its linked task (row and labels) and the accounts
// off, which a CI fix runs with.
func TestStateReaderReadsTheCIFixesLinkedTask(t *testing.T) {
	accounts := accountsFixture()
	f, sr := ciReader("failure", accounts)
	sr.Tasks.(*fakeTasks).tasks[54] = event.Task{ID: 54, Labels: []string{"arm64"}}
	st, err := sr.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil || len(st.Readiness) != 1 {
		t.Fatalf("state %+v, %v", st, err)
	}
	want := &route.PRTask{Ref: run.GordonRef(54), Row: true, Agent: "claude-sonnet", Labels: []string{"arm64"},
		Resources: route.Resources{Cores: "4"}}
	if got := st.Readiness[0].PRTask; !reflect.DeepEqual(got, want) {
		t.Errorf("linked task %+v, want %+v", got, want)
	}
	if !slices.Contains(f.reads, "linked 54@vigie") || accounts.reads != 1 || !reflect.DeepEqual(st.OffAccounts, wantOff) {
		t.Errorf("reads %v, %d account reads, off %q", f.reads, accounts.reads, st.OffAccounts)
	}
}

// TestStateReaderSkipsTheLinkedTaskWithCIGreen: no CI failure, no
// linked task or accounts read.
func TestStateReaderSkipsTheLinkedTaskWithCIGreen(t *testing.T) {
	accounts := accountsFixture()
	f, sr := ciReader("success", accounts)
	st, err := sr.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil || len(st.Readiness) != 1 {
		t.Fatalf("state %+v, %v", st, err)
	}
	if st.Readiness[0].PRTask != nil || slices.Contains(f.reads, "linked 54@vigie") || accounts.reads != 0 {
		t.Errorf("linked %+v, reads %v, %d account reads; want none", st.Readiness[0].PRTask, f.reads, accounts.reads)
	}
}

// TestStateReaderCIFixReadFailures: a failed linked task or accounts
// read leaves the readiness unread.
func TestStateReaderCIFixReadFailures(t *testing.T) {
	f, sr := ciReader("failure", nil)
	f.failOn = "linked 54@vigie"
	if st, err := sr.Read(context.Background(), readinessEvent(4), replay.Ledger{}); err == nil || st.ReadinessRead {
		t.Errorf("linked task down: %+v, %v; want unread and the error", st, err)
	}
	down := errors.New("settings down")
	_, sr = ciReader("failure", &fakeAccountSettings{err: down})
	if st, err := sr.Read(context.Background(), readinessEvent(4), replay.Ledger{}); !errors.Is(err, down) || st.ReadinessRead {
		t.Errorf("settings down: %+v, %v; want unread and %v", st, err, down)
	}
}

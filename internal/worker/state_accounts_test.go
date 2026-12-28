package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakeAccountSettings serves the accounts' settings and counts its reads.
type fakeAccountSettings struct {
	settings route.AccountSettings
	err      error
	reads    int
}

func (f *fakeAccountSettings) AccountSettings(context.Context) (route.AccountSettings, error) {
	f.reads++
	return f.settings, f.err
}

// accountsClock is 2027-01-15 23:30 in Los Angeles, already the 16th in
// UTC.
func accountsClock() time.Time { return time.Date(2027, 1, 16, 7, 30, 0, 0, time.UTC) }

// accountsFixture has secondary off, tertiary on to the clock's day in
// Los Angeles and quaternary on only until the day before.
func accountsFixture() *fakeAccountSettings {
	return &fakeAccountSettings{settings: route.AccountSettings{
		"secondary":  {},
		"tertiary":   {Enabled: true, EnabledUntil: "2027-01-15"},
		"quaternary": {Enabled: true, EnabledUntil: "2027-01-14"},
	}}
}

// wantOff are the accounts accountsFixture leaves off at accountsClock.
var wantOff = []string{"quaternary", "secondary"}

// TestStateReaderReadsTheAccountsOffWithATaskRow: a task read with its
// row's choices comes with the accounts off at the reader's clock; a
// failed settings read fails the read; without a reader none is off.
func TestStateReaderReadsTheAccountsOffWithATaskRow(t *testing.T) {
	cfg := profiletest.Defaults()
	accounts := accountsFixture()
	sr := StateReader{Config: cfg, Tasks: taskFive(), Resources: &fakeResources{}, Accounts: accounts, Now: accountsClock}
	st, err := sr.Read(context.Background(), taskUpdatedEvent(cfg), replay.Ledger{})
	if err != nil || !reflect.DeepEqual(st.OffAccounts, wantOff) || accounts.reads != 1 {
		t.Fatalf("off %q (%v) after %d reads, want %q once", st.OffAccounts, err, accounts.reads, wantOff)
	}
	down := errors.New("settings down")
	sr.Accounts = &fakeAccountSettings{err: down}
	if _, err := sr.Read(context.Background(), taskUpdatedEvent(cfg), replay.Ledger{}); !errors.Is(err, down) {
		t.Errorf("failed settings read: %v, want %v", err, down)
	}
	sr.Accounts = nil
	if st, err := sr.Read(context.Background(), taskUpdatedEvent(cfg), replay.Ledger{}); err != nil || st.OffAccounts != nil {
		t.Errorf("no reader: off %q (%v), want none", st.OffAccounts, err)
	}
}

// TestStateReaderSkipsTheAccountsWithoutARow: a task read without its
// row's choices (no reader) reads no account settings.
func TestStateReaderSkipsTheAccountsWithoutARow(t *testing.T) {
	cfg := profiletest.Defaults()
	accounts := accountsFixture()
	st, err := StateReader{Config: cfg, Tasks: taskFive(), Accounts: accounts, Now: accountsClock}.Read(
		context.Background(), taskUpdatedEvent(cfg), replay.Ledger{})
	if err != nil || st.OffAccounts != nil || accounts.reads != 0 {
		t.Errorf("off %q (%v) after %d reads, want no read", st.OffAccounts, err, accounts.reads)
	}
}

// TestStateReaderReadsTheAccountsOffWithALinkedTask: a request on a pull
// request reads the accounts off with its linked task.
func TestStateReaderReadsTheAccountsOffWithALinkedTask(t *testing.T) {
	cfg := profiletest.Defaults()
	proj := cfg.Projects[0].Name
	prs := fixedPRs{pr: event.PullRequest{Number: 3, Repository: cfg.Projects[0].Repository, Author: cfg.Policy.GitHubOwner,
		State: event.PullRequestOpen, HeadRef: "kelos/task-5"}}
	linked := &fakeLinked{projects: map[int64]string{5: proj}}
	st, err := StateReader{Config: cfg, PRs: prs, Linked: linked, Tasks: taskFive(), Accounts: accountsFixture(),
		Now: accountsClock}.Read(context.Background(), prCommentEvent(cfg), replay.Ledger{})
	if err != nil || st.PRTask == nil || !reflect.DeepEqual(st.OffAccounts, wantOff) {
		t.Fatalf("linked task %+v off %q (%v), want %q", st.PRTask, st.OffAccounts, err, wantOff)
	}
}

// TestStateReaderReadsTheAccountsOffWithACreateTask: a create-task's
// defaults carry the accounts off; a failed settings read leaves them
// unread and fails the read.
func TestStateReaderReadsTheAccountsOffWithACreateTask(t *testing.T) {
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(),
		Defaults: &fakeDefaults{autoMerge: map[string]bool{"sillage": true}}, Accounts: accountsFixture(), Now: accountsClock}
	st, err := sr.Read(context.Background(), createIn(t, "sillage"), replay.Ledger{})
	if err != nil || st.Defaults == nil || !reflect.DeepEqual(st.Defaults.OffAccounts, wantOff) {
		t.Fatalf("defaults %+v (%v), want off %q", st.Defaults, err, wantOff)
	}
	down := errors.New("settings down")
	sr.Accounts = &fakeAccountSettings{err: down}
	st, err = sr.Read(context.Background(), createIn(t, "sillage"), replay.Ledger{})
	if !errors.Is(err, down) || st.Defaults != nil {
		t.Errorf("failed settings read: defaults %+v, %v; want unread and %v", st.Defaults, err, down)
	}
}

package restart

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// The accounts of claude-code in these tests, and their Secrets.
const (
	mainAccount  = "main"
	spareAccount = "spare"
	mainSecret   = "claude-oauth-main"
	spareSecret  = "claude-oauth-spare"
)

// accountReader is a fake AccountSettingsReader.
type accountReader struct {
	settings route.AccountSettings
	err      error
}

func (a accountReader) AccountSettings(context.Context) (route.AccountSettings, error) {
	return a.settings, a.err
}

// accountReaper is reaper whose claude-code runner lists main (its
// default) and spare, reading accounts, and the stopped run's Task on
// spare.
func accountReaper(st *fakeStore, accounts AccountSettingsReader) *Reaper {
	name := "grdn-5-gordon-impl-opus"
	st.failed = []store.FailedRun{implRun(name, 9, 5, 0)}
	task := stopTask(name, 9, implLabels("5"), "2026-11-20T08:00:00Z", now.Add(-time.Hour))
	task.Metadata.Labels[dispatch.AccountLabel] = spareAccount
	task.Spec.Worker = &kelos.Worker{Type: "claude-code",
		Credentials: &kelos.Credentials{Type: "oauth", SecretRef: &kelos.Ref{Name: spareSecret}}}
	r, _ := reaper(st, []kelos.Task{task})
	runner := r.Config.Runners["claude-code"]
	runner.Accounts = map[string]string{mainAccount: mainSecret, spareAccount: spareSecret}
	runner.DefaultAccount = mainAccount
	r.Config.Runners["claude-code"] = runner
	r.Accounts = accounts
	return r
}

// TestRestartLeavesAnOffAccount: a limit stop on an account the owner
// turned off restarts on its runner's default account, its profile
// recording the account replaced; one on an account still on keeps it.
func TestRestartLeavesAnOffAccount(t *testing.T) {
	cases := []struct {
		name            string
		settings        route.AccountSettings
		secret, account string
		replaced        string
	}{
		{"off", route.AccountSettings{spareAccount: {Enabled: false}}, mainSecret, mainAccount, spareAccount},
		{"past its end", route.AccountSettings{spareAccount: {Enabled: true, EnabledUntil: "2026-11-19"}}, mainSecret,
			mainAccount, spareAccount},
		{"on", route.AccountSettings{spareAccount: {Enabled: true, EnabledUntil: "2026-11-20"}}, spareSecret,
			spareAccount, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeStore{}
			r := accountReaper(st, accountReader{settings: tc.settings})
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(st.decisions) != 1 || st.decisions[0].restart == nil {
				t.Fatalf("decisions %+v", st.decisions)
			}
			rn := st.decisions[0].restart
			if got := rn.Task.Spec.Worker.Credentials.SecretRef.Name; got != tc.secret {
				t.Errorf("secretRef %q, want %q", got, tc.secret)
			}
			if got := rn.Task.Metadata.Labels[dispatch.AccountLabel]; got != tc.account {
				t.Errorf("account label %q, want %q", got, tc.account)
			}
			if rn.Profile.AccountOff != tc.replaced {
				t.Errorf("profile account off %q, want %q", rn.Profile.AccountOff, tc.replaced)
			}
		})
	}
}

// TestRestartWaitsForTheAccountSettings: a failed read of the accounts'
// settings decides nothing (the next pass retries) and fails the pass.
func TestRestartWaitsForTheAccountSettings(t *testing.T) {
	st := &fakeStore{}
	boom := errors.New("boom")
	r := accountReaper(st, accountReader{err: boom})
	if err := r.Once(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("pass error %v, want %v", err, boom)
	}
	if len(st.decisions) != 0 {
		t.Errorf("decisions %+v", st.decisions)
	}
}

package submit

import (
	"io"
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// Credential Secrets of the test runner: its credential_secret and its
// two accounts'.
const (
	runnerSecret    = "claude-oauth"
	primarySecret   = "claude-oauth-primary"
	secondarySecret = "claude-oauth-secondary"
)

// accountSecrets maps a test account to its credential Secret; no
// account ("") runs on the runner's credential_secret.
var accountSecrets = map[string]string{"": runnerSecret, "primary": primarySecret, "secondary": secondarySecret}

// onSecret is running's Task on credential Secret secret, labelled with
// account ("" for none).
func onSecret(name, account, secret string) kelos.Task {
	t := running(name, "claude-opus", "vigie", "", kelos.PhaseRunning)
	t.Spec.Worker.Credentials = &kelos.Credentials{Type: "oauth", SecretRef: &kelos.Ref{Name: secret}}
	if account != "" {
		t.Metadata.Labels[dispatch.AccountLabel] = account
	}
	return t
}

// onAccount is running's Task of account ("" for none) on its Secret, as
// dispatch builds it.
func onAccount(name, account string) kelos.Task {
	return onSecret(name, account, accountSecrets[account])
}

// accountRun is a claude-opus submission of account ("" for none).
func accountRun(account string) store.SubmitRun {
	t := onAccount("new-run", account)
	t.Status = nil
	return store.SubmitRun{Name: "new-run", Variant: "claude-opus", Task: &t}
}

// TestVariantLimitIsPerAccount: the variant limit counts the variant's
// Tasks of the run's account alone, so each account is a budget of its
// own; a run of no account counts only the Tasks of none, and a run of
// an account also counts an unlabelled Task (one started before its
// runner listed accounts) on its account's credential Secret.
func TestVariantLimitIsPerAccount(t *testing.T) {
	e := &Executor{Limits: dispatch.Limits{Default: 1}, Metrics: metrics.New(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cases := []struct {
		name    string
		account string
		tasks   []kelos.Task
		want    *notice.Hold
	}{
		{"other account's Task holds no slot", "primary", []kelos.Task{onAccount("t1", "secondary")}, nil},
		{"own account's Task holds the slot", "primary", []kelos.Task{onAccount("t1", "primary"), onAccount("t2", "secondary")},
			&notice.Hold{Run: "new-run", Reason: notice.HoldLimit, Variant: "claude-opus", Account: "primary", Running: 1, Limit: 1}},
		{"Task of no account holds no account's slot", "secondary", []kelos.Task{onAccount("t1", "")}, nil},
		{"no account: an account's Task holds no slot", "", []kelos.Task{onAccount("t1", "primary")}, nil},
		{"no account: a Task of none holds the slot", "", []kelos.Task{onAccount("t1", ""), onAccount("t2", "primary")},
			&notice.Hold{Run: "new-run", Reason: notice.HoldLimit, Variant: "claude-opus", Running: 1, Limit: 1}},
		{"unlabelled Task on the account's Secret holds its slot", "primary", []kelos.Task{onSecret("t1", "", primarySecret)},
			&notice.Hold{Run: "new-run", Reason: notice.HoldLimit, Variant: "claude-opus", Account: "primary", Running: 1, Limit: 1}},
		{"unlabelled Task on another Secret holds no account's slot", "primary", []kelos.Task{onSecret("t1", "", runnerSecret)},
			nil},
		{"Task without credentials holds no account's slot", "primary", []kelos.Task{
			running("t1", "claude-opus", "vigie", "", kelos.PhaseRunning)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := e.admitTasks(accountRun(tc.account), tc.tasks)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("held %+v, want admitted", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Fatalf("hold %+v, want %+v", got, *tc.want)
			}
		})
	}
}

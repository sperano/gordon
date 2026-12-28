package dispatch

import (
	"slices"

	"github.com/sperano/gordon/internal/profile"
)

// accountProfile is the run's profile with the credential Secret of the
// account it runs on: its task row's account (sourceResources), else its
// runner's default account, else the runner's credential_secret
// (profile.Runner.Credential). A run of a runner without accounts, or of
// no variant (a model-free step), keeps its profile; a task account
// its runner no longer lists refuses the run, rather than falling back
// on the default. A task account the runner lists but the global
// settings no longer offer (route.State.OffAccounts) is not refused: the
// run takes the runner's default instead, and its profile records the
// account it replaced (profile.Resolved.AccountOff).
func (b Builder) accountProfile(in Input) (profile.Resolved, error) {
	prof := in.Run.Profile
	runner, ok := b.Routing.RunnerOf(prof.Variant)
	if !ok {
		return prof, nil
	}
	choice, off := offeredChoice(runner, sourceResources(in).Account, in.State.OffAccounts)
	secret, account, ok := runner.Credential(choice)
	if !ok {
		return prof, refuse(CodeUnknownAccount, "the task chooses account %q, which runner %s does not list",
			choice, runner.Type)
	}
	prof.CredentialSecret, prof.Account, prof.AccountOff = secret, account, off
	return prof, nil
}

// offeredChoice is a run's account choice once the accounts off are
// left out: choice, or none (the runner's default) when runner lists it,
// it is not the default and it is off, the choice then also its off.
func offeredChoice(runner profile.Runner, choice string, offAccounts []string) (account, off string) {
	_, listed := runner.Accounts[choice]
	if listed && choice != runner.DefaultAccount && slices.Contains(offAccounts, choice) {
		return "", choice
	}
	return choice, ""
}

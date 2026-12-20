package dispatch

import "github.com/sperano/gordon/internal/profile"

// accountProfile is the run's profile with the credential Secret of the
// account it runs on: its task row's account (sourceResources), else its
// runner's default account, else the runner's credential_secret
// (profile.Runner.Credential). A run of a runner without accounts, or of
// no variant (a model-free step), keeps its profile; a task account
// its runner no longer lists refuses the run, rather than falling back
// on the default.
func (b Builder) accountProfile(in Input) (profile.Resolved, error) {
	prof := in.Run.Profile
	runner, ok := b.Routing.RunnerOf(prof.Variant)
	if !ok {
		return prof, nil
	}
	choice := sourceResources(in).Account
	secret, account, ok := runner.Credential(choice)
	if !ok {
		return prof, refuse(CodeUnknownAccount, "the task chooses account %q, which runner %s does not list",
			choice, runner.Type)
	}
	prof.CredentialSecret, prof.Account = secret, account
	return prof, nil
}

package settings

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// ErrInvalidAccounts wraps every refusal of ValidateAccounts.
var ErrInvalidAccounts = errors.New("invalid account settings")

// ValidateAccounts checks an edit of the subscription accounts' settings
// against cfg: each account is one a runner lists, its end date a date
// (route.AccountDateLayout), and no runner's default_account is turned
// off or given an end, which would leave the runs of tasks choosing none
// without a credential. Every refusal wraps ErrInvalidAccounts and names
// the account; accounts are checked by name.
func ValidateAccounts(cfg profile.Config, a route.AccountSettings) error {
	for _, name := range slices.Sorted(maps.Keys(a)) {
		if err := validateAccount(cfg, name, a[name]); err != nil {
			return err
		}
	}
	return nil
}

func validateAccount(cfg profile.Config, name string, s route.AccountSetting) error {
	runners := accountRunners(cfg, name)
	if len(runners) == 0 {
		return fmt.Errorf("%w: account %q: no runner lists it", ErrInvalidAccounts, name)
	}
	if _, ok := route.AccountEnd(s.EnabledUntil); s.EnabledUntil != "" && !ok {
		return fmt.Errorf("%w: account %q: enabled_until %q: want a date, %s", ErrInvalidAccounts, name,
			s.EnabledUntil, route.AccountDateLayout)
	}
	if s.Enabled && s.EnabledUntil == "" {
		return nil
	}
	for _, runner := range runners {
		if cfg.Runners[runner].DefaultAccount == name {
			return fmt.Errorf("%w: account %q: runner %s's default_account cannot be turned off", ErrInvalidAccounts,
				name, runner)
		}
	}
	return nil
}

// accountRunners are the names of cfg's runners that list account,
// sorted.
func accountRunners(cfg profile.Config, account string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Runners)) {
		if _, ok := cfg.Runners[name].Accounts[account]; ok {
			out = append(out, name)
		}
	}
	return out
}

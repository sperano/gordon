package graph

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/route"
)

// ErrDuplicateAccount refuses a settings edit naming an account twice.
var ErrDuplicateAccount = errors.New("account named twice")

// accountSettingsEdit is an edit's accounts' settings as the store
// writes them: nil (keep the stored ones) for nil, ErrDuplicateAccount
// for an account named twice. settings.ValidateAccounts checks the rest.
func accountSettingsEdit(in []AccountSettingInput) (route.AccountSettings, error) {
	if in == nil {
		return nil, nil
	}
	out := make(route.AccountSettings, len(in))
	for _, a := range in {
		if _, dup := out[a.Name]; dup {
			return nil, fmt.Errorf("account %q: %w", a.Name, ErrDuplicateAccount)
		}
		out[a.Name] = route.AccountSetting{Enabled: a.Enabled, EnabledUntil: deref(a.EnabledUntil)}
	}
	return out, nil
}

// accountSettingsOf are every account a configured runner lists, by
// name, with its stored setting (on, with no end, when it has none),
// whether it is a runner's default and whether it is offered at r's
// clock; never nil.
func (r *Resolver) accountSettingsOf(stored route.AccountSettings) []AccountSetting {
	defaults := map[string]bool{}
	names := map[string]bool{}
	for _, runner := range r.Routing.Runners {
		for name := range runner.Accounts {
			names[name] = true
		}
		if runner.DefaultAccount != "" {
			defaults[runner.DefaultAccount] = true
		}
	}
	now := r.now()
	out := make([]AccountSetting, 0, len(names))
	for _, name := range slices.Sorted(maps.Keys(names)) {
		s, ok := stored[name]
		if !ok {
			s = route.AccountSetting{Enabled: true}
		}
		out = append(out, AccountSetting{Name: name, Enabled: s.Enabled, EnabledUntil: optional(s.EnabledUntil),
			Default: defaults[name], Offered: s.OfferedAt(now)})
	}
	return out
}

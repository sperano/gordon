package route

import (
	"encoding/json"
	"slices"
	"time"
	// The image is FROM scratch: the owner's zone comes with the binary.
	_ "time/tzdata"
)

// AccountZone is the zone an account's EnabledUntil date is read in: the
// owner's.
const AccountZone = "America/Los_Angeles"

// AccountDateLayout is the layout of an EnabledUntil date.
const AccountDateLayout = time.DateOnly

// accountZone is AccountZone, loaded once (embedded: never fails).
var accountZone = mustZone(AccountZone)

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// AccountSetting is the owner's setting of one subscription account (the
// global settings' accounts): Enabled is whether it is on, EnabledUntil
// the last day ("2006-01-02", AccountZone) it stays on, "" for no end.
type AccountSetting struct {
	Enabled      bool   `json:"enabled"`
	EnabledUntil string `json:"enabled_until,omitempty"`
}

// UnmarshalJSON reads a setting whose enabled is left out as on.
func (s *AccountSetting) UnmarshalJSON(b []byte) error {
	type plain AccountSetting
	p := plain{Enabled: true}
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = AccountSetting(p)
	return nil
}

// AccountSettings are the accounts' settings by account name; an account
// it does not name is on, with no end.
type AccountSettings map[string]AccountSetting

// AccountEnd is the instant the account of a setting with EnabledUntil
// until is no longer offered: the start of the next day in AccountZone.
// ok is false for a date that does not parse.
func AccountEnd(until string) (end time.Time, ok bool) {
	day, err := time.ParseInLocation(AccountDateLayout, until, accountZone)
	if err != nil {
		return time.Time{}, false
	}
	return day.AddDate(0, 0, 1), true
}

// OfferedAt reports whether the account is offered at now: it is enabled
// and now is before the end of its EnabledUntil day. A date that does
// not parse (the settings' writes refuse it) offers nothing.
func (s AccountSetting) OfferedAt(now time.Time) bool {
	if !s.Enabled {
		return false
	}
	if s.EnabledUntil == "" {
		return true
	}
	end, ok := AccountEnd(s.EnabledUntil)
	return ok && now.Before(end)
}

// OffAt are the accounts the settings name that are not offered at now,
// sorted; nil when every account is.
func (s AccountSettings) OffAt(now time.Time) []string {
	var off []string
	for name, setting := range s {
		if !setting.OfferedAt(now) {
			off = append(off, name)
		}
	}
	slices.Sort(off)
	return off
}

package route_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/route"
)

// laTime is the instant of the wall time s (2006-01-02 15:04) in
// America/Los_Angeles.
func laTime(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(route.AccountZone)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// TestAccountSettingOfferedAt: an account is offered while it is enabled
// and before the end of its last day in Los Angeles, whatever the UTC
// date says; one turned off, or with a date that does not parse, is not.
func TestAccountSettingOfferedAt(t *testing.T) {
	until := route.AccountSetting{Enabled: true, EnabledUntil: "2027-01-15"}
	cases := []struct {
		name    string
		setting route.AccountSetting
		at      string
		want    bool
	}{
		{"on, no end", route.AccountSetting{Enabled: true}, "2027-01-15 12:00", true},
		{"off", route.AccountSetting{}, "2027-01-15 12:00", false},
		{"off with a later end", route.AccountSetting{EnabledUntil: "2027-02-01"}, "2027-01-15 12:00", false},
		{"before the day", until, "2027-01-14 23:59", true},
		{"on the day, already the next day in UTC", until, "2027-01-15 23:59", true},
		{"after the day", until, "2027-01-16 00:00", false},
		{"bad date", route.AccountSetting{Enabled: true, EnabledUntil: "2027-13-01"}, "2027-01-15 12:00", false},
	}
	for _, c := range cases {
		if got := c.setting.OfferedAt(laTime(t, c.at)); got != c.want {
			t.Errorf("%s: OfferedAt(%s) = %v, want %v", c.name, c.at, got, c.want)
		}
	}
}

// TestAccountEndIsTheNextLAMidnight: the end of a day is the next
// midnight in Los Angeles, in UTC 08:00 in winter and 07:00 in summer.
func TestAccountEndIsTheNextLAMidnight(t *testing.T) {
	for until, want := range map[string]string{
		"2027-01-15": "2027-01-16T08:00:00Z",
		"2027-07-15": "2027-07-16T07:00:00Z",
	} {
		end, ok := route.AccountEnd(until)
		if !ok || end.UTC().Format(time.RFC3339) != want {
			t.Errorf("AccountEnd(%s) = %s, %v; want %s", until, end.UTC().Format(time.RFC3339), ok, want)
		}
	}
	if _, ok := route.AccountEnd("15/01/2027"); ok {
		t.Error("AccountEnd of a date in another layout parsed")
	}
}

// TestAccountSettingsOffAt: the accounts not offered, sorted; none when
// every one is.
func TestAccountSettingsOffAt(t *testing.T) {
	s := route.AccountSettings{
		"zeta":    {},
		"primary": {Enabled: true},
		"alpha":   {Enabled: true, EnabledUntil: "2027-01-14"},
		"beta":    {Enabled: true, EnabledUntil: "2027-01-15"},
	}
	if got, want := s.OffAt(laTime(t, "2027-01-15 08:00")), []string{"alpha", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("OffAt = %q, want %q", got, want)
	}
	if got := (route.AccountSettings{"primary": {Enabled: true}}).OffAt(laTime(t, "2027-01-15 08:00")); got != nil {
		t.Errorf("OffAt of accounts all on = %q, want nil", got)
	}
}

// TestAccountSettingJSON: a setting that leaves enabled out is on; one
// that says reads as it says.
func TestAccountSettingJSON(t *testing.T) {
	var s route.AccountSettings
	if err := json.Unmarshal([]byte(`{"a":{"enabled_until":"2027-01-15"},"b":{"enabled":false},"c":{}}`), &s); err != nil {
		t.Fatal(err)
	}
	want := route.AccountSettings{"a": {Enabled: true, EnabledUntil: "2027-01-15"}, "b": {}, "c": {Enabled: true}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("decoded %+v, want %+v", s, want)
	}
	if err := json.Unmarshal([]byte(`{"a":{"enabled":"yes"}}`), &s); err == nil {
		t.Error("a non-boolean enabled decoded")
	}
}

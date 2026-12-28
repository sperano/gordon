package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// accountSettingsMigration adds the subscription accounts' settings.
const accountSettingsMigration = "202612280032_account_settings.sql"

// TestMigrateAccountSettings: a database migrated up to the accounts'
// settings applies them on top with none, every account on.
func TestMigrateAccountSettings(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, accountSettingsMigration); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if g, err := s.GlobalSettings(ctx); err != nil || !reflect.DeepEqual(g.Accounts, route.AccountSettings{}) {
		t.Fatalf("GlobalSettings accounts = %+v, %v; want none", g.Accounts, err)
	}
	if a, err := s.AccountSettings(ctx); err != nil || !reflect.DeepEqual(a, route.AccountSettings{}) {
		t.Fatalf("AccountSettings = %+v, %v; want none", a, err)
	}
}

// TestUpdateGlobalSettingsAccounts: an edit's accounts replace the
// stored ones, read back as written; an edit without them, with or
// without the resource defaults, keeps them.
func TestUpdateGlobalSettingsAccounts(t *testing.T) {
	s, _ := storetest.Open(t)
	want := route.AccountSettings{"secondary": {}, "tertiary": {Enabled: true, EnabledUntil: "2027-01-31"}}
	got, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: true, Accounts: want, UpdatedBy: settingsEditor})
	if err != nil || !reflect.DeepEqual(got.Accounts, want) {
		t.Fatalf("UpdateGlobalSettings accounts = %+v, %v; want %+v", got.Accounts, err, want)
	}
	if _, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, UpdatedBy: settingsEditor}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, Resources: &store.ResourceDefaults{},
		UpdatedBy: settingsEditor}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.AccountSettings(ctx); err != nil || !reflect.DeepEqual(a, want) {
		t.Fatalf("AccountSettings after edits without accounts = %+v, %v; want %+v kept", a, err, want)
	}
	none := route.AccountSettings{}
	if got, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, Accounts: none,
		UpdatedBy: settingsEditor}); err != nil || !reflect.DeepEqual(got.Accounts, none) {
		t.Fatalf("UpdateGlobalSettings of no accounts = %+v, %v; want none", got.Accounts, err)
	}
}

// accountSettingsCheck is the migration's CHECK on the accounts column,
// as PostgreSQL names an unnamed column constraint.
const accountSettingsCheck = "global_settings_accounts_check"

// TestAccountSettingsColumnIsAnObject: the column's CHECK refuses JSON
// that is not an object, the stored settings kept.
func TestAccountSettingsColumnIsAnObject(t *testing.T) {
	s, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `UPDATE global_settings SET accounts = '[]'`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != checkViolation || pgErr.ConstraintName != accountSettingsCheck {
		t.Fatalf("storing an array = %v, want a %s violation of %s", err, checkViolation, accountSettingsCheck)
	}
	if a, err := s.AccountSettings(ctx); err != nil || !reflect.DeepEqual(a, route.AccountSettings{}) {
		t.Fatalf("AccountSettings after the refused update = %+v, %v; want none", a, err)
	}
}

// TestGrantAccountSettings: the receiver and the web role write the
// accounts' settings; the worker reads them.
func TestGrantAccountSettings(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver, web := role(t, dbURL), role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver, Web: web}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		role    string
		account string
	}{{receiver, "secondary"}, {web, "tertiary"}} {
		rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, c.role, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		a := route.AccountSettings{c.account: {}}
		if _, err := rs.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: true, Accounts: a,
			UpdatedBy: settingsEditor}); err != nil {
			t.Errorf("%s: UpdateGlobalSettings = %v, want written", c.account, err)
		}
		rs.Close()
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if a, err := ws.AccountSettings(ctx); err != nil || !reflect.DeepEqual(a, route.AccountSettings{"tertiary": {}}) {
		t.Fatalf("worker AccountSettings = %+v, %v; want the web role's", a, err)
	}
}

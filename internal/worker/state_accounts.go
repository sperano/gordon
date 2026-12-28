package worker

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/route"
)

// AccountSettingsReader reads the subscription accounts' settings
// (store.Store.AccountSettings).
type AccountSettingsReader interface {
	AccountSettings(ctx context.Context) (route.AccountSettings, error)
}

// now is the reader's clock: Now, else the wall clock's.
func (s StateReader) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// offAccounts are the accounts the global settings do not offer at the
// reader's clock (route.AccountSettings.OffAt); none without a reader.
func (s StateReader) offAccounts(ctx context.Context) ([]string, error) {
	if s.Accounts == nil {
		return nil, nil
	}
	a, err := s.Accounts.AccountSettings(ctx)
	if err != nil {
		return nil, err
	}
	return a.OffAt(s.now()), nil
}

// readOffAccounts reads the accounts off into st, for a decision that
// read a task row's or a linked task's account choice; a failure fails
// the read, so the decision is retried rather than run on an account the
// owner turned off.
func (s StateReader) readOffAccounts(ctx context.Context, st *route.State) error {
	off, err := s.offAccounts(ctx)
	if err != nil {
		return err
	}
	st.OffAccounts = off
	return nil
}

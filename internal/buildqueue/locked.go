package buildqueue

import "context"

// locked runs fn in a locked transaction (Store.Locked) and returns what
// it returned once the transaction committed.
func locked[T any](ctx context.Context, st Store, fn func(Tx) (T, error)) (T, error) {
	var out T
	err := st.Locked(ctx, func(tx Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

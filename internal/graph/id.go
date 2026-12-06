package graph

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

// ID is the GraphQL ID scalar as Gordon's ids: a positive int64, written
// as a string (the GraphQL convention, in JSON too, so the event stream's
// data reads like the schema's) and read from a string or an integer.
type ID int64

// MarshalGQL writes id as a JSON string.
func (id ID) MarshalGQL(w io.Writer) {
	io.WriteString(w, strconv.Quote(strconv.FormatInt(int64(id), 10))) //nolint:errcheck // the response writer reports it
}

// MarshalJSON writes id as a JSON string.
func (id ID) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(strconv.FormatInt(int64(id), 10))), nil
}

// UnmarshalGQL reads an id from a string or an integer, refusing anything
// that is not a positive int64.
func (id *ID) UnmarshalGQL(v any) error {
	var n int64
	var err error
	switch v := v.(type) {
	case string:
		n, err = strconv.ParseInt(v, 10, 64)
	case json.Number:
		n, err = v.Int64()
	case int:
		n = int64(v)
	case int64:
		n = v
	default:
		return fmt.Errorf("%w, not %T", ErrBadID, v)
	}
	if err != nil || n <= 0 {
		return ErrBadID
	}
	*id = ID(n)
	return nil
}

package vikunjaimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"reflect"
)

// sameJSON reports whether two JSON documents hold the same value: key
// order, insignificant whitespace and a number's spelling (1e2, 100) do
// not count, as jsonb normalizes all three. An invalid document is
// never the same as anything.
func sameJSON(a, b []byte) bool {
	va, errA := canonicalJSON(a)
	vb, errB := canonicalJSON(b)
	return errA == nil && errB == nil && reflect.DeepEqual(va, vb)
}

// canonicalJSON decodes raw with its numbers as exact rationals (no
// float rounding of a large id), maps unordered.
func canonicalJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("data after the JSON value")
	}
	return exactNumbers(v), nil
}

// exactNumber is a JSON number's exact value, spelled canonically: never
// equal to a string of the same text.
type exactNumber string

// exactNumbers replaces every json.Number in v by its exactNumber.
func exactNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		r, ok := new(big.Rat).SetString(string(x))
		if !ok {
			return exactNumber(x)
		}
		return exactNumber(r.RatString())
	case map[string]any:
		for k, e := range x {
			x[k] = exactNumbers(e)
		}
	case []any:
		for i, e := range x {
			x[i] = exactNumbers(e)
		}
	}
	return v
}

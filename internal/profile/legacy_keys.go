package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Former names of routing keys, from when Gordon read its tasks from
// Vikunja, still read so that a deployed routing file written before
// the rename loads. A file setting both names of one key is refused.
const (
	ownerKey             = "owner"
	legacyOwnerKey       = "vikunja_owner"
	serviceUserKey       = "service_user"
	legacyServiceUserKey = "vikunja_service_user"
	projectIDKey         = "id"
	legacyProjectIDKey   = "vikunja_id"
	policyScope          = "policy."
	projectScope         = "project "
)

// UnmarshalJSON decodes a Policy, reading owner and service_user under
// their former names vikunja_owner and vikunja_service_user too. Like a
// plain decode, it keeps what p held for a key the JSON leaves out (the
// built-in defaults). A custom decode does not inherit the configuration
// decoder's DisallowUnknownFields, so it refuses unknown fields itself.
func (p *Policy) UnmarshalJSON(b []byte) error {
	type plain Policy
	raw := struct {
		*plain
		LegacyOwner       *string `json:"vikunja_owner"`
		LegacyServiceUser *string `json:"vikunja_service_user"`
	}{plain: (*plain)(p)}
	keys, err := decodeKeyed(b, &raw)
	if err != nil {
		return err
	}
	if err := underEitherKey(keys, &p.Owner, raw.LegacyOwner, policyScope, ownerKey, legacyOwnerKey); err != nil {
		return err
	}
	return underEitherKey(keys, &p.ServiceUser, raw.LegacyServiceUser, policyScope, serviceUserKey, legacyServiceUserKey)
}

// UnmarshalJSON decodes a Project, reading id under its former name
// vikunja_id too, and refusing unknown fields as UnmarshalJSON of Policy
// does.
func (p *Project) UnmarshalJSON(b []byte) error {
	type plain Project
	raw := struct {
		*plain
		LegacyID *int64 `json:"vikunja_id"`
	}{plain: (*plain)(p)}
	keys, err := decodeKeyed(b, &raw)
	if err != nil {
		return err
	}
	return underEitherKey(keys, &p.ID, raw.LegacyID, projectScope, projectIDKey, legacyProjectIDKey)
}

// decodeKeyed decodes the object b into out, refusing unknown fields,
// and answers the keys b sets.
func decodeKeyed(b []byte, out any) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return nil, err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return nil, err
	}
	return keys, nil
}

// underEitherKey sets *field to legacy when the JSON set the key under
// its former name, refusing JSON that sets both names; scope prefixes
// the names in the error. The current name is looked up in any letter
// case, as encoding/json matches it.
func underEitherKey[V any](keys map[string]json.RawMessage, field, legacy *V, scope, key, legacyKey string) error {
	if legacy == nil {
		return nil
	}
	if hasKeyFold(keys, key) {
		return fmt.Errorf("routing config: %s%s and its former name %s%s are both set", scope, key, scope, legacyKey)
	}
	*field = *legacy
	return nil
}

// hasKeyFold reports whether keys holds key in any letter case, the
// match encoding/json uses to set a struct field.
func hasKeyFold(keys map[string]json.RawMessage, key string) bool {
	for k := range keys {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

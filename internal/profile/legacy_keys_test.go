package profile_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
)

// TestPolicyAndProjectDecodeUnderEitherName: policy owner and
// service_user and a project's id decode under their names and their
// former ones, vikunja_owner, vikunja_service_user and vikunja_id.
func TestPolicyAndProjectDecodeUnderEitherName(t *testing.T) {
	for name, doc := range map[string]string{
		"new names": `{"policy":{"owner":"alice","service_user":"bot"},
			"projects":[{"name":"gordon","id":147}]}`,
		"former names": `{"policy":{"vikunja_owner":"alice","vikunja_service_user":"bot"},
			"projects":[{"name":"gordon","vikunja_id":147}]}`,
		"mixed": `{"policy":{"owner":"alice","vikunja_service_user":"bot"},
			"projects":[{"name":"gordon","vikunja_id":147}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var cfg profile.Config
			if err := json.Unmarshal([]byte(doc), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Policy.Owner != "alice" || cfg.Policy.ServiceUser != "bot" {
				t.Errorf("owner, service user = %q, %q; want alice, bot", cfg.Policy.Owner, cfg.Policy.ServiceUser)
			}
			if len(cfg.Projects) != 1 || cfg.Projects[0].ID != 147 {
				t.Errorf("projects = %+v, want gordon with id 147", cfg.Projects)
			}
		})
	}
}

// TestPolicyAndProjectRefuseBothNames: a key set under its name and its
// former one is refused, an empty value or the current name in another
// letter case included.
func TestPolicyAndProjectRefuseBothNames(t *testing.T) {
	for doc, want := range map[string]string{
		`{"policy":{"owner":"","vikunja_owner":"alice"}}`: "routing config: policy.owner and its former name policy.vikunja_owner are both set",
		`{"policy":{"service_user":"bot","vikunja_service_user":""}}`: "routing config: policy.service_user and its former name " +
			"policy.vikunja_service_user are both set",
		`{"projects":[{"id":0,"vikunja_id":7}]}`:             "routing config: project id and its former name project vikunja_id are both set",
		`{"projects":[{"ID":3,"vikunja_id":7}]}`:             "routing config: project id and its former name project vikunja_id are both set",
		`{"policy":{"Owner":"bob","vikunja_owner":"alice"}}`: "routing config: policy.owner and its former name policy.vikunja_owner are both set",
	} {
		var cfg profile.Config
		if err := json.Unmarshal([]byte(doc), &cfg); err == nil || err.Error() != want {
			t.Errorf("Unmarshal(%s) = %v, want %q", doc, err, want)
		}
	}
}

// TestPolicyDecodeKeepsDefaults: a key the JSON leaves out keeps its
// default, under either name of the key it sets.
func TestPolicyDecodeKeepsDefaults(t *testing.T) {
	for _, doc := range []string{`{"policy":{"vikunja_owner":"alice"}}`, `{"policy":{"owner":"alice"}}`} {
		cfg := profiletest.Defaults()
		if err := json.Unmarshal([]byte(doc), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Policy.Owner != "alice" || cfg.Policy.ServiceUser != "gordon" || cfg.Policy.Trigger != "/gordon" {
			t.Errorf("%s: owner, service user, trigger = %q, %q, %q; want alice, gordon, /gordon",
				doc, cfg.Policy.Owner, cfg.Policy.ServiceUser, cfg.Policy.Trigger)
		}
	}
}

// TestPolicyAndProjectRefuseUnknownFields: their custom decodes refuse
// an unknown key, as the routing file's decoder does elsewhere.
func TestPolicyAndProjectRefuseUnknownFields(t *testing.T) {
	for doc, want := range map[string]string{
		`{"policy":{"ownr":"alice"}}`:  `json: unknown field "ownr"`,
		`{"projects":[{"vikunja":7}]}`: `json: unknown field "vikunja"`,
	} {
		var cfg profile.Config
		if err := json.Unmarshal([]byte(doc), &cfg); err == nil || err.Error() != want {
			t.Errorf("Unmarshal(%s) = %v, want %q", doc, err, want)
		}
	}
}

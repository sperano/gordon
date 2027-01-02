package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
)

// TestWorkerRequiresItsWriters: Gordon executes every family, so the
// worker refuses to start without what their writes and reads need.
func TestWorkerRequiresItsWriters(t *testing.T) {
	cases := map[string]string{
		"GORDON_DISPATCH_CONFIG_FILE": "GORDON_DISPATCH_CONFIG_FILE is required: nothing could be submitted",
		"GORDON_GITHUB_APP_DIR":       "GORDON_GITHUB_APP_DIR is required: Gordon's GitHub writes and reads need it",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			delete(env, name)
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("LoadWorker = %v, want %q", err, want)
			}
		})
	}
}

// TestWorkerIgnoresRemovedSettings: a deployment still setting shadow
// mode, the ownership table, the read-only GitHub token, the cost
// notices' Sillage API and pacing, the Vikunja reconciliation's
// request window, Lucarne's API, the Lucarne and Sillage links or the
// start notice's former name, whatever their values (neither file is
// even opened), starts and lists them as deprecated.
func TestWorkerIgnoresRemovedSettings(t *testing.T) {
	cases := map[string]struct {
		set  map[string]string
		want []string
	}{
		// Vikunja is no longer read or written: its settings are tolerated
		// whatever they hold (no file is opened, no URL parsed).
		"vikunja reader and writer": {map[string]string{"GORDON_VIKUNJA_URL": "https://vikunja.example/api/v1/",
			"GORDON_VIKUNJA_TOKEN_FILE": file(t, "vt", "vtoken\n"), "GORDON_VIKUNJA_WRITE_TOKEN_FILE": file(t, "wt", "wtoken\n"),
			"GORDON_VIKUNJA_RECONCILE_INTERVAL": "5m"},
			[]string{"GORDON_VIKUNJA_URL", "GORDON_VIKUNJA_TOKEN_FILE", "GORDON_VIKUNJA_WRITE_TOKEN_FILE",
				"GORDON_VIKUNJA_RECONCILE_INTERVAL"}},
		"vikunja settings invalid": {map[string]string{"GORDON_VIKUNJA_URL": "ftp://admin:hunter2@v",
			"GORDON_VIKUNJA_TOKEN_FILE": "/nonexistent", "GORDON_VIKUNJA_WRITE_TOKEN_FILE": "/nonexistent",
			"GORDON_VIKUNJA_RECONCILE_INTERVAL": "-1m"},
			[]string{"GORDON_VIKUNJA_URL", "GORDON_VIKUNJA_TOKEN_FILE", "GORDON_VIKUNJA_WRITE_TOKEN_FILE",
				"GORDON_VIKUNJA_RECONCILE_INTERVAL"}},
		"previous chart": {map[string]string{"GORDON_SHADOW": "false", "GORDON_OWNERSHIP_FILE": file(t, "o.json",
			`{"rules":[{"project":"*","family":"pr-review","owner":"gordon","evidence":["replay-parity"]}]}`)},
			[]string{"GORDON_SHADOW", "GORDON_OWNERSHIP_FILE"}},
		"shadow on": {map[string]string{"GORDON_SHADOW": "true"}, []string{"GORDON_SHADOW"}},
		"invalid values": {map[string]string{"GORDON_SHADOW": "maybe", "GORDON_SHADOW_WINDOW": "soon", "GORDON_OWNERSHIP_FILE": "/nonexistent"},
			[]string{"GORDON_SHADOW", "GORDON_SHADOW_WINDOW", "GORDON_OWNERSHIP_FILE"}},
		"unknown rule keys": {map[string]string{"GORDON_OWNERSHIP_FILE": file(t, "o2.json", `{"rules":[],"cutover":true}`)},
			[]string{"GORDON_OWNERSHIP_FILE"}},
		"read-only token":  {map[string]string{"GORDON_GITHUB_TOKEN_FILE": file(t, "gt", "gtoken")}, []string{"GORDON_GITHUB_TOKEN_FILE"}},
		"unreadable token": {map[string]string{"GORDON_GITHUB_TOKEN_FILE": "/nonexistent"}, []string{"GORDON_GITHUB_TOKEN_FILE"}},
		"cost notices": {map[string]string{"GORDON_SILLAGE_API_URL": "sillage", "GORDON_COST_WAIT": "2h", "GORDON_COST_DEADLINE": "1h",
			"GORDON_COST_REFRESH": "often", "GORDON_COST_LIVE_FOR": "-1s"},
			[]string{"GORDON_SILLAGE_API_URL", "GORDON_COST_WAIT", "GORDON_COST_DEADLINE", "GORDON_COST_REFRESH", "GORDON_COST_LIVE_FOR"}},
		"request window inverted": {map[string]string{"GORDON_FOLLOWUP_LOOKBACK": "1m", "GORDON_FOLLOWUP_REDISPATCH_AFTER": "2m"},
			[]string{"GORDON_FOLLOWUP_LOOKBACK", "GORDON_FOLLOWUP_REDISPATCH_AFTER"}},
		// Without GORDON_LUCARNE_CLUSTER, which the API URL used to need.
		"lucarne api": {map[string]string{"GORDON_LUCARNE_API_URL": "not a url"}, []string{"GORDON_LUCARNE_API_URL"}},
		"notice links": {map[string]string{"GORDON_LUCARNE_URL": "lucarne", "GORDON_SILLAGE_URL": "sillage"},
			[]string{"GORDON_LUCARNE_URL", "GORDON_SILLAGE_URL"}},
		// The start notice's former name, whatever its value.
		"start notice former name": {map[string]string{"GORDON_VIKUNJA_START_NOTICE": "loud"},
			[]string{"GORDON_VIKUNJA_START_NOTICE"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			for k, v := range tc.set {
				env[k] = v
			}
			c, err := LoadWorker(envOf(env))
			if err != nil {
				t.Fatalf("LoadWorker = %v, want the removed settings ignored", err)
			}
			if !slices.Equal(c.Deprecated, tc.want) {
				t.Fatalf("deprecated %v, want %v", c.Deprecated, tc.want)
			}
		})
	}
}

// TestWorkerLoadsWithoutVikunja: none of the Vikunja settings is needed,
// the write token included.
func TestWorkerLoadsWithoutVikunja(t *testing.T) {
	env := workerEnv(t)
	for _, k := range []string{"GORDON_VIKUNJA_URL", "GORDON_VIKUNJA_TOKEN_FILE", "GORDON_VIKUNJA_WRITE_TOKEN_FILE"} {
		if _, set := env[k]; set {
			t.Fatalf("workerEnv sets %s", k)
		}
	}
	c, err := LoadWorker(envOf(env))
	if err != nil || c.Deprecated != nil {
		t.Fatalf("LoadWorker = %v, deprecated %v; want it loaded with none", err, c.Deprecated)
	}
}

// TestReceiverIgnoresRemovedVikunjaKey: GORDON_VIKUNJA_KEY_FILE is tolerated
// whatever it names (the file is not opened) and gives no source a key.
func TestReceiverIgnoresRemovedVikunjaKey(t *testing.T) {
	env := receiverEnv(t)
	env["GORDON_VIKUNJA_KEY_FILE"] = "/nonexistent"
	c, err := LoadReceiver(envOf(env))
	if err != nil {
		t.Fatalf("LoadReceiver = %v, want the removed key file ignored", err)
	}
	if want := []string{"GORDON_VIKUNJA_KEY_FILE"}; !slices.Equal(c.Deprecated, want) {
		t.Fatalf("deprecated %v, want %v", c.Deprecated, want)
	}
	if _, has := c.KeyFiles[event.SourceTask]; has || len(c.KeyFiles) != 1 {
		t.Fatalf("key files %v, want only the GitHub one", c.KeyFiles)
	}
}

// TestWorkerIgnoresRemovedImageBuilds: a routing file still carrying the
// image_builds catalogue earlier releases read loads, with the catalogue
// dropped and named as a removed routing field; one without it names none.
func TestWorkerIgnoresRemovedImageBuilds(t *testing.T) {
	env := workerEnv(t)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.RemovedRouting != nil {
		t.Fatalf("removed routing %v, want none", c.RemovedRouting)
	}
	catalogue := `{"policy":{"pr_readiness":true},"image_builds":{"profile":"image-build-runner","workspace":"merge-close-stub",` +
		`"runner":{"type":"opencode","image":"builder:1","credential_type":"none"},` +
		`"images":[{"name":"lucarne","repository":"sperano/lucarne","environment":"hollingsworth","branches":["main"]}]}}`
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, catalogue)
	if c, err = LoadWorker(envOf(env)); err != nil {
		t.Fatalf("LoadWorker = %v, want image_builds ignored", err)
	}
	if want := []string{"image_builds"}; !slices.Equal(c.RemovedRouting, want) {
		t.Fatalf("removed routing %v, want %v", c.RemovedRouting, want)
	}
	if c.Routing.RemovedImageBuilds != nil {
		t.Fatalf("catalogue kept: %s", c.Routing.RemovedImageBuilds)
	}
}

// TestWorkerIgnoresRemovedPolicyLabels: a routing file still setting the
// discuss, in-progress, owner-inbox and queued labels, the cancel reaction or the
// variant, fix-suggestions, draft or no-review labels, the Doing, Review
// and backlog buckets or Vikunja's web base loads,
// with each cleared and named as a removed routing field (in a fixed
// order); an empty one names nothing.
func TestWorkerIgnoresRemovedPolicyLabels(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true,`+
		`"discuss_label":"discuss","queued_label":"queued","cancel_reaction":"👎","in_progress_label":"in progress","action_needed_label":"action-needed",`+
		`"variant_label_prefix":"kelos:","fix_suggestions_label":"kelos:fix-suggestions",`+
		`"draft_label":"kelos:follow-up","no_review_label":"kelos:no-review",`+
		`"doing_bucket":"Doing","review_bucket":"Review","backlog_bucket":"To-Do",`+
		`"vikunja_web_url":"https://vikunja.example"}}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatalf("LoadWorker = %v, want the removed policy fields ignored", err)
	}
	want := []string{RemovedDiscussLabelField, RemovedInProgressField, RemovedActionNeededField, RemovedQueuedLabelField, RemovedCancelReactionField,
		RemovedVariantPrefixField, RemovedFixSuggestionsField, RemovedDraftLabelField, RemovedNoReviewLabelField,
		RemovedDoingBucketField, RemovedReviewBucketField, RemovedBacklogBucketField, RemovedVikunjaWebURLField}
	if !slices.Equal(c.RemovedRouting, want) {
		t.Fatalf("removed routing %v, want %v", c.RemovedRouting, want)
	}
	p := c.Routing.Policy
	if p.RemovedDiscussLabel != "" || p.RemovedInProgressLabel != "" || p.RemovedActionNeededLabel != "" || p.RemovedQueuedLabel != "" || p.RemovedCancelReaction != "" ||
		p.RemovedVariantLabelPrefix != "" || p.RemovedFixSuggestionsLabel != "" || p.RemovedDraftLabel != "" ||
		p.RemovedNoReviewLabel != "" || p.RemovedDoingBucket != "" || p.RemovedReviewBucket != "" ||
		p.RemovedBacklogBucket != "" || p.RemovedVikunjaWebURL != "" {
		t.Fatalf("removed policy fields kept: %+v", p)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true,"queued_label":""}}`)
	if c, err = LoadWorker(envOf(env)); err != nil || c.RemovedRouting != nil {
		t.Fatalf("LoadWorker = %v, removed routing %v; want none named", err, c.RemovedRouting)
	}
}

// TestWorkerIgnoresRetiredLabelModeKeys: a routing file setting any of
// the retired label modes' six keys loads, with that key cleared and
// named alone as a removed routing field.
func TestWorkerIgnoresRetiredLabelModeKeys(t *testing.T) {
	for key, field := range map[string]string{
		"ops_label":           "policy.ops_label",
		"ops_owner":           "policy.ops_owner",
		"aws_apply_label":     "policy.aws_apply_label",
		"aws_apply_owner":     "policy.aws_apply_owner",
		"ansible_apply_label": "policy.ansible_apply_label",
		"ansible_apply_owner": "policy.ansible_apply_owner",
	} {
		t.Run(key, func(t *testing.T) {
			env := workerEnv(t)
			env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true,"`+key+`":"set"}}`)
			c, err := LoadWorker(envOf(env))
			if err != nil {
				t.Fatalf("LoadWorker = %v, want %s ignored", err, key)
			}
			if want := []string{field}; !slices.Equal(c.RemovedRouting, want) {
				t.Fatalf("removed routing %v, want %v", c.RemovedRouting, want)
			}
			p := c.Routing.Policy
			if p.RemovedOpsLabel != "" || p.RemovedOpsOwner != "" || p.RemovedAWSApplyLabel != "" ||
				p.RemovedAWSApplyOwner != "" || p.RemovedAnsibleApplyLabel != "" || p.RemovedAnsibleApplyOwner != "" {
				t.Fatalf("removed policy fields kept: %+v", p)
			}
		})
	}
}

// TestWorkerIgnoresVikunjaEraRoutingNames: a routing file still setting
// the policy's vikunja_owner and vikunja_service_user, or a project's
// vikunja_id, loads with each cleared and named as a removed routing
// field; the former names no longer stand in for owner, service_user or
// id, which keep their current keys' values.
func TestWorkerIgnoresVikunjaEraRoutingNames(t *testing.T) {
	projects := profiletest.Defaults().Projects
	wantID := projects[0].ID
	projects[0].RemovedVikunjaID = wantID + 1
	raw, err := json.Marshal(projects)
	if err != nil {
		t.Fatal(err)
	}
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t,
		`{"policy":{"pr_readiness":true,"vikunja_owner":"mallory","vikunja_service_user":"impostor"}}`,
		map[string]string{"projects": string(raw)})
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatalf("LoadWorker = %v, want the Vikunja-era names ignored", err)
	}
	want := []string{RemovedVikunjaOwnerField, RemovedVikunjaServiceField, RemovedVikunjaIDField}
	if !slices.Equal(c.RemovedRouting, want) {
		t.Fatalf("removed routing %v, want %v", c.RemovedRouting, want)
	}
	p := c.Routing.Policy
	if p.Owner != "eric" || p.ServiceUser != "gordon" || p.RemovedVikunjaOwner != "" || p.RemovedVikunjaServiceUser != "" {
		t.Fatalf("policy owner %q, service user %q, removed %q %q; want eric, gordon and the removed cleared",
			p.Owner, p.ServiceUser, p.RemovedVikunjaOwner, p.RemovedVikunjaServiceUser)
	}
	if got := c.Routing.Projects[0]; got.ID != wantID || got.RemovedVikunjaID != 0 {
		t.Fatalf("project %s id %d, vikunja_id %d; want %d and 0", got.Name, got.ID, got.RemovedVikunjaID, wantID)
	}
}

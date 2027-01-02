package config

import "github.com/sperano/gordon/internal/profile"

// RemovedWorkerVars are the worker settings earlier releases read and
// this one ignores: shadow mode (GORDON_SHADOW, GORDON_SHADOW_WINDOW) and
// the ownership table (GORDON_OWNERSHIP_FILE, whose file is not opened);
// Gordon executes every family unconditionally. GORDON_GITHUB_TOKEN_FILE
// was the read-only GitHub token: the worker reads GitHub as the App
// (GORDON_GITHUB_APP_DIR) and opens no token file. GORDON_SILLAGE_API_URL
// and GORDON_COST_* paced the completion cost notices, which Lucarne's
// run page replaced. GORDON_FOLLOWUP_LOOKBACK and
// GORDON_FOLLOWUP_REDISPATCH_AFTER bounded the deleted Vikunja
// reconciliation's recovery of owner requests. GORDON_LUCARNE_API_URL
// was Lucarne's API, which the run events were read from: the worker
// reads them from the pods (GORDON_RUN_EVENTS). GORDON_LUCARNE_URL and
// GORDON_SILLAGE_URL were the notices' run and activity links: they link
// the task's page in Gordon's web app (GORDON_WEB_URL). GORDON_VIKUNJA_URL,
// GORDON_VIKUNJA_TOKEN_FILE, GORDON_VIKUNJA_WRITE_TOKEN_FILE and
// GORDON_VIKUNJA_RECONCILE_INTERVAL were Vikunja's API, the worker's read
// and write tokens and the task sync's interval: Gordon no longer reads
// or writes Vikunja, and the deleted gordon import-vikunja, which last
// read GORDON_VIKUNJA_URL and GORDON_VIKUNJA_TOKEN_FILE, went with it.
// GORDON_VIKUNJA_START_NOTICE is StartNoticeVar's former name. A
// deployment may still set them, so they are never refused; the worker
// logs the ones set.
var RemovedWorkerVars = []string{"GORDON_SHADOW", "GORDON_SHADOW_WINDOW", "GORDON_OWNERSHIP_FILE", "GORDON_GITHUB_TOKEN_FILE",
	"GORDON_SILLAGE_API_URL", "GORDON_COST_WAIT", "GORDON_COST_DEADLINE", "GORDON_COST_REFRESH", "GORDON_COST_LIVE_FOR",
	"GORDON_FOLLOWUP_LOOKBACK", "GORDON_FOLLOWUP_REDISPATCH_AFTER", "GORDON_LUCARNE_API_URL",
	"GORDON_LUCARNE_URL", "GORDON_SILLAGE_URL", "GORDON_VIKUNJA_URL", "GORDON_VIKUNJA_TOKEN_FILE",
	"GORDON_VIKUNJA_WRITE_TOKEN_FILE", "GORDON_VIKUNJA_RECONCILE_INTERVAL", "GORDON_VIKUNJA_START_NOTICE"}

// RemovedWebVars are the web mode settings earlier releases read and
// this one ignores: GORDON_FONDERIE_URL and GORDON_FONDERIE_TOKEN_FILE
// were fonderie's API and bearer token, whose build queues the web mode
// relayed: it reads Gordon's own image builds from the store (its token
// file is not opened). A deployment may still set them, so they are
// never refused; the web mode logs the ones set.
var RemovedWebVars = []string{"GORDON_FONDERIE_URL", "GORDON_FONDERIE_TOKEN_FILE"}

// removed lists the names of vars that are set, in vars' order.
func (r *reader) removed(vars []string) []string {
	var out []string
	for _, name := range vars {
		if r.str(name, "") != "" {
			out = append(out, name)
		}
	}
	return out
}

// Removed routing fields. image_builds is the push image-build catalogue:
// push builds follow the image build catalogue file instead. The policy's
// discuss_label named the label of the discuss (plan) task mode, whose
// runs answered read-only: the mode is gone (a task is ask, do or ops) and the label is inert. The policy's
// in_progress_label, action_needed_label and queued_label named the
// labels of Gordon's state the status label replaced. A routing file
// rendered before Hollingsworth dropped them still loads. The policy's
// cancel_reaction withdrew a request from the deleted Vikunja
// reconciliation's recovery. Its variant_label_prefix named the
// `kelos:<variant>` pull request labels: a pull request run takes its
// linked task's agent. Its fix_suggestions_label named the label the
// linked task's fix-suggestions flag replaced, and its draft_label the
// label a follow-up added before drafting its pull request, which it now
// drafts directly. Its no_review_label skipped the review of an
// image-build or onboarding pull request, which its head branch decides
// alone. Its doing_bucket, review_bucket and backlog_bucket named the
// Vikunja Kanban buckets, which no task Gordon reads has. Its
// vikunja_web_url was the base the chain notices linked without
// Gordon's web app: they link only Gordon's pages. Its vikunja_owner and
// vikunja_service_user, and a project's vikunja_id, are the Vikunja-era
// names of owner, service_user and id: only the current names are read.
// Its ops_label, aws_apply_label, ansible_apply_label and their *_owner
// keys were the retired label modes': a task names its mode and ops
// target.
const (
	RemovedImageBuildsField    = "image_builds"
	RemovedDiscussLabelField   = "policy.discuss_label"
	RemovedInProgressField     = "policy.in_progress_label"
	RemovedActionNeededField   = "policy.action_needed_label"
	RemovedQueuedLabelField    = "policy.queued_label"
	RemovedCancelReactionField = "policy.cancel_reaction"
	RemovedVariantPrefixField  = "policy.variant_label_prefix"
	RemovedFixSuggestionsField = "policy.fix_suggestions_label"
	RemovedDraftLabelField     = "policy.draft_label"
	RemovedNoReviewLabelField  = "policy.no_review_label"
	RemovedDoingBucketField    = "policy.doing_bucket"
	RemovedReviewBucketField   = "policy.review_bucket"
	RemovedBacklogBucketField  = "policy.backlog_bucket"
	RemovedVikunjaWebURLField  = "policy.vikunja_web_url"
	RemovedVikunjaOwnerField   = "policy.vikunja_owner"
	RemovedVikunjaServiceField = "policy.vikunja_service_user"
	RemovedVikunjaIDField      = "projects.vikunja_id"

	RemovedOpsLabelField          = "policy.ops_label"
	RemovedOpsOwnerField          = "policy.ops_owner"
	RemovedAWSApplyLabelField     = "policy.aws_apply_label"
	RemovedAWSApplyOwnerField     = "policy.aws_apply_owner"
	RemovedAnsibleApplyLabelField = "policy.ansible_apply_label"
	RemovedAnsibleApplyOwnerField = "policy.ansible_apply_owner"
)

// removedRouting lists the removed routing fields cfg sets, in a fixed
// order, and clears them, so nothing keeps their content.
func removedRouting(cfg *profile.Config) []string {
	var out []string
	if len(cfg.RemovedImageBuilds) > 0 {
		cfg.RemovedImageBuilds = nil
		out = append(out, RemovedImageBuildsField)
	}
	p := &cfg.Policy
	for _, f := range []struct {
		name  string
		value *string
	}{
		{RemovedDiscussLabelField, &p.RemovedDiscussLabel},
		{RemovedInProgressField, &p.RemovedInProgressLabel},
		{RemovedActionNeededField, &p.RemovedActionNeededLabel},
		{RemovedQueuedLabelField, &p.RemovedQueuedLabel},
		{RemovedCancelReactionField, &p.RemovedCancelReaction},
		{RemovedVariantPrefixField, &p.RemovedVariantLabelPrefix},
		{RemovedFixSuggestionsField, &p.RemovedFixSuggestionsLabel},
		{RemovedDraftLabelField, &p.RemovedDraftLabel},
		{RemovedNoReviewLabelField, &p.RemovedNoReviewLabel},
		{RemovedDoingBucketField, &p.RemovedDoingBucket},
		{RemovedReviewBucketField, &p.RemovedReviewBucket},
		{RemovedBacklogBucketField, &p.RemovedBacklogBucket},
		{RemovedVikunjaWebURLField, &p.RemovedVikunjaWebURL},
		{RemovedVikunjaOwnerField, &p.RemovedVikunjaOwner},
		{RemovedVikunjaServiceField, &p.RemovedVikunjaServiceUser},
		{RemovedOpsLabelField, &p.RemovedOpsLabel},
		{RemovedOpsOwnerField, &p.RemovedOpsOwner},
		{RemovedAWSApplyLabelField, &p.RemovedAWSApplyLabel},
		{RemovedAWSApplyOwnerField, &p.RemovedAWSApplyOwner},
		{RemovedAnsibleApplyLabelField, &p.RemovedAnsibleApplyLabel},
		{RemovedAnsibleApplyOwnerField, &p.RemovedAnsibleApplyOwner},
	} {
		if *f.value != "" {
			*f.value = ""
			out = append(out, f.name)
		}
	}
	if removedProjectIDs(cfg.Projects) {
		out = append(out, RemovedVikunjaIDField)
	}
	return out
}

// removedProjectIDs clears every project's vikunja_id and reports
// whether any set one.
func removedProjectIDs(projects []profile.Project) bool {
	set := false
	for i := range projects {
		if projects[i].RemovedVikunjaID != 0 {
			projects[i].RemovedVikunjaID = 0
			set = true
		}
	}
	return set
}

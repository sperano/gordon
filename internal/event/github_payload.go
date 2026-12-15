package event

// GitHubEventPullRequest is the X-GitHub-Event of a pull_request delivery.
const GitHubEventPullRequest = "pull_request"

// ActionSynchronize is the pull_request action of a push to its head: the
// review family reviews the head it names.
const ActionSynchronize = "synchronize"

// PullRequestPayload is a pull_request webhook body for pr with action,
// as GitHub sends it (the fields ParseGitHub reads): what a synthetic
// pull_request delivery carries.
func PullRequestPayload(action string, pr PullRequest) any {
	merged := pr.Merged
	p := githubPullRequest{Number: pr.Number, Title: pr.Title, HTMLURL: pr.URL, State: pr.State, Draft: pr.Draft,
		Merged: &merged, User: githubUser{Login: pr.Author},
		Head: githubRef{Ref: pr.HeadRef, SHA: pr.HeadSHA}, Base: githubRef{Ref: pr.BaseRef, SHA: pr.BaseSHA}}
	if pr.HeadRepo != "" {
		p.Head.Repo = &struct {
			FullName string `json:"full_name"`
		}{pr.HeadRepo}
	}
	p.Labels = make([]struct {
		Name string `json:"name"`
	}, len(pr.Labels))
	for i, l := range pr.Labels {
		p.Labels[i].Name = l
	}
	body := githubBody{Action: action, PullRequest: &p}
	body.Repository.FullName = pr.Repository
	return body
}

// SiblingResolvePayload is the synthetic pull_request body of pr's
// speculative resolution against r (ActionSiblingResolve).
func SiblingResolvePayload(pr PullRequest, r SiblingResolve) any {
	body := PullRequestPayload(ActionSiblingResolve, pr).(githubBody)
	body.Gordon = &gordonFields{Sibling: r.Sibling, SiblingHead: r.SiblingHead}
	return body
}

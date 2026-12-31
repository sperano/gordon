package event

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestHeaderCaseInsensitive(t *testing.T) {
	d := Delivery{Headers: map[string]string{"x-github-event": "push"}}
	if got := d.Header("X-GitHub-Event"); got != "push" {
		t.Errorf("Header = %q, want push", got)
	}
	if got := d.Header("X-Missing"); got != "" {
		t.Errorf("missing header = %q, want empty", got)
	}
}

func TestParseTaskUpdate(t *testing.T) {
	ev, err := ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// sha256 of the compacted data object, first 16 bytes, from Python hashlib.
	want := Event{Source: SourceTask, Kind: TaskUpdated,
		DeliveryKey: "task/updated/7/873ed02d6450dbd5ab19ff5931ae4b5c", RequestKey: "task/7",
		OnTask: &OnTask{Task: Task{ID: 7, ProjectID: 3}}}
	if !reflect.DeepEqual(ev, want) {
		t.Fatalf("event %+v\nwant %+v", ev, want)
	}
	if got := ev.Scope(); got != "task/project/3" {
		t.Errorf("scope %q, want task/project/3", got)
	}
}

// TestParseTaskUpdateFields: a body carrying the task's fields and a doer
// (as Vikunja's webhook did) gives them to the event.
func TestParseTaskUpdateFields(t *testing.T) {
	ev, err := ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3,` +
		`"title":"Ship it","description":"<p>now</p>","done":true,"labels":[{"title":"ops"}],` +
		`"assignees":[{"username":"claude-opus"}],"created_by":{"username":"eric"}},"doer":{"username":"eric"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Task{ID: 7, ProjectID: 3, Title: "Ship it", Description: "<p>now</p>", Done: true,
		Labels: []string{"ops"}, Assignees: []string{"claude-opus"}, CreatedBy: "eric"}
	if !reflect.DeepEqual(ev.OnTask.Task, want) || ev.Actor != "eric" {
		t.Fatalf("task %+v by %q\nwant %+v by eric", ev.OnTask.Task, ev.Actor, want)
	}
}

// TestParseTaskUpdateDigestIgnoresFormatting pins that a re-formatted
// body of the same data gets the same delivery key: the digest is of the
// compacted data.
func TestParseTaskUpdateDigestIgnoresFormatting(t *testing.T) {
	pretty := []byte("{\"event_name\": \"task.updated\",\n  \"data\": {\n    \"task\": {\"id\": 7, \"project_id\": 3}\n  }\n}")
	ev, err := ParseTaskUpdate(pretty)
	if err != nil {
		t.Fatal(err)
	}
	// The same key as TestParseTaskUpdate's compact body.
	const key = "task/updated/7/873ed02d6450dbd5ab19ff5931ae4b5c"
	if ev.DeliveryKey != key {
		t.Errorf("delivery key %q, want %q", ev.DeliveryKey, key)
	}
}

func TestParseTaskUpdateRefusals(t *testing.T) {
	cases := map[string]struct {
		body string
		want error
	}{
		"not json":      {`{`, ErrMalformed},
		"data not obj":  {`{"event_name":"task.updated","data":[1]}`, ErrMalformed},
		"no data":       {`{"event_name":"task.updated"}`, ErrMalformed},
		"no task":       {`{"event_name":"task.updated","data":{}}`, ErrMalformed},
		"no task id":    {`{"event_name":"task.updated","data":{"task":{}}}`, ErrMalformed},
		"zero task id":  {`{"event_name":"task.updated","data":{"task":{"id":0}}}`, ErrMalformed},
		"negative id":   {`{"event_name":"task.updated","data":{"task":{"id":-1}}}`, ErrMalformed},
		"project event": {`{"event_name":"project.updated","data":{"project":{"id":3}}}`, ErrUnsupported},
		"other no data": {`{"event_name":"task.deleted"}`, ErrUnsupported},
		// Vikunja's webhooks are no task update's.
		"task created":    {`{"event_name":"task.created","data":{"task":{"id":1}}}`, ErrUnsupported},
		"comment created": {`{"event_name":"task.comment.created","data":{"task":{"id":1},"comment":{"id":2}}}`, ErrUnsupported},
	}
	for name, c := range cases {
		if _, err := ParseTaskUpdate([]byte(c.body)); !errors.Is(err, c.want) {
			t.Errorf("%s: err %v, want %v", name, err, c.want)
		}
	}
}

func github(event, guid, body string) Delivery {
	return Delivery{Source: SourceGitHub, Body: []byte(body),
		Headers: map[string]string{GitHubEventHeader: event, GitHubDeliveryHeader: guid}}
}

func TestParseGitHubIssueComment(t *testing.T) {
	ev, err := ParseGitHub(github("issue_comment", "g1", `{"action":"created","sender":{"login":"sperano"},`+
		`"repository":{"full_name":"sperano/vigie"},"issue":{"number":4},"comment":{"id":11,"body":"/gordon"}}`))
	if err != nil {
		t.Fatal(err)
	}
	gh := ev.GitHub
	if ev.DeliveryKey != "github/delivery/g1" || ev.RequestKey != "github/sperano/vigie/c/11" {
		t.Errorf("keys %q %q", ev.DeliveryKey, ev.RequestKey)
	}
	if gh.OnPullRequest || gh.CommentKind != CommentKindIssue || gh.PullRequest.Number != 4 || ev.Actor != "sperano" {
		t.Errorf("event %+v github %+v", ev, gh)
	}
}

func TestParseGitHubIssueCommentOnPullRequest(t *testing.T) {
	ev, err := ParseGitHub(github("issue_comment", "g5", `{"action":"created","sender":{"login":"sperano"},`+
		`"repository":{"full_name":"sperano/vigie"},"issue":{"number":6,"pull_request":{}},`+
		`"comment":{"id":12,"node_id":"IC_12","body":"/gordon","html_url":"https://github.com/sperano/vigie/pull/6#issuecomment-12"}}`))
	if err != nil {
		t.Fatal(err)
	}
	gh := ev.GitHub
	if !gh.OnPullRequest || gh.PullRequest.Number != 6 || gh.PullRequest.Repository != "sperano/vigie" {
		t.Errorf("github %+v, want on pull request sperano/vigie#6", gh)
	}
	if ev.RequestKey != "github/sperano/vigie/c/12" || gh.CommentNodeID != "IC_12" ||
		gh.CommentURL != "https://github.com/sperano/vigie/pull/6#issuecomment-12" || gh.ReviewID != 0 {
		t.Errorf("request key %q, node id %q, comment url %q, review id %d", ev.RequestKey, gh.CommentNodeID,
			gh.CommentURL, gh.ReviewID)
	}
}

func TestParseGitHubReviewAndPullRequest(t *testing.T) {
	pr := `"pull_request":{"number":3,"title":"Fix","html_url":"https://github.com/sperano/vigie/pull/3","state":"open","user":{"login":"sperano"},` +
		`"head":{"ref":"kelos/vikunja-9","sha":"abc","repo":{"full_name":"sperano/vigie"}},"base":{"ref":"main"},"labels":[{"name":"kelos:gpt-sol"}]}`
	repo := `"repository":{"full_name":"sperano/vigie"}`
	review, err := ParseGitHub(github("pull_request_review", "g2", `{"action":"submitted",`+repo+`,"review":{"id":21,"node_id":"PRR_21","body":"b","html_url":"u21"},`+pr+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if review.RequestKey != "github/sperano/vigie/r/21" || review.GitHub.CommentKind != CommentKindReview ||
		!review.GitHub.OnPullRequest || review.GitHub.CommentNodeID != "PRR_21" || review.GitHub.CommentURL != "u21" {
		t.Errorf("review %+v", review)
	}
	inline, err := ParseGitHub(github("pull_request_review_comment", "g3", `{"action":"created",`+repo+`,"comment":{"id":31,"node_id":"PRRC_31","body":"b","html_url":"u31","pull_request_review_id":21},`+pr+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if inline.RequestKey != "github/sperano/vigie/l/31" || inline.GitHub.CommentNodeID != "PRRC_31" ||
		inline.GitHub.CommentURL != "u31" || inline.GitHub.ReviewID != 21 {
		t.Errorf("inline request key %q", inline.RequestKey)
	}
	opened, err := ParseGitHub(github("pull_request", "g4", `{"action":"opened",`+repo+`,`+pr+`}`))
	if err != nil {
		t.Fatal(err)
	}
	want := PullRequest{Repository: "sperano/vigie", Number: 3, Title: "Fix", URL: "https://github.com/sperano/vigie/pull/3",
		State: "open", Author: "sperano",
		HeadRef: "kelos/vikunja-9", HeadSHA: "abc", HeadRepo: "sperano/vigie", BaseRef: "main", Labels: []string{"kelos:gpt-sol"}}
	got := opened.GitHub.PullRequest
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pull request %+v, want %+v", got, want)
	}
	if opened.RequestKey != "github/sperano/vigie/pull/3/opened/abc" {
		t.Errorf("pull request key %q", opened.RequestKey)
	}
}

func TestParseGitHubRefusals(t *testing.T) {
	repo := `"repository":{"full_name":"sperano/vigie"}`
	cases := map[string]struct {
		d    Delivery
		want error
	}{
		"unknown event":     {github("star", "g", `{}`), ErrUnsupported},
		"no delivery id":    {github("push", "", `{}`), ErrMalformed},
		"not json":          {github("push", "g", `{`), ErrMalformed},
		"no repository":     {github("push", "g", `{}`), ErrMalformed},
		"comment no body":   {github("issue_comment", "g", `{"action":"created",`+repo+`}`), ErrMalformed},
		"review no pr":      {github("pull_request_review", "g", `{`+repo+`,"review":{"id":1}}`), ErrMalformed},
		"inline no pr":      {github("pull_request_review_comment", "g", `{`+repo+`,"comment":{"id":1}}`), ErrMalformed},
		"pr no pr":          {github("pull_request", "g", `{`+repo+`}`), ErrMalformed},
		"closed no merged":  {github("pull_request", "g", `{"action":"closed",`+repo+`,"pull_request":{"number":3,"state":"closed"}}`), ErrMalformed},
		"pr marker not obj": {github("issue_comment", "g", `{"action":"created",`+repo+`,"issue":{"number":4,"pull_request":true},"comment":{"id":1,"body":"b"}}`), ErrMalformed},
		"comment id zero":   {github("issue_comment", "g", `{"action":"created",`+repo+`,"issue":{"number":4},"comment":{"id":0}}`), ErrMalformed},
		"issue no number":   {github("issue_comment", "g", `{"action":"created",`+repo+`,"issue":{},"comment":{"id":1}}`), ErrMalformed},
		"review id zero":    {github("pull_request_review", "g", `{`+repo+`,"review":{"id":0},"pull_request":{"number":3}}`), ErrMalformed},
		"inline id zero":    {github("pull_request_review_comment", "g", `{`+repo+`,"comment":{},"pull_request":{"number":3}}`), ErrMalformed},
		"pr no number":      {github("pull_request", "g", `{`+repo+`,"pull_request":{"state":"open"}}`), ErrMalformed},
	}
	for name, c := range cases {
		if _, err := ParseGitHub(c.d); !errors.Is(err, c.want) {
			t.Errorf("%s: err %v, want %v", name, err, c.want)
		}
	}
	push, err := ParseGitHub(github("push", "g", `{`+repo+`}`))
	if err != nil || push.Kind != GitHubPush || push.RequestKey != "" {
		t.Errorf("push %+v err %v", push, err)
	}
}

func TestTaskHelpers(t *testing.T) {
	task := Task{Labels: []string{"chain"}}
	if !task.HasLabel("chain") || task.HasLabel("discuss") {
		t.Errorf("helpers on %+v", task)
	}
	if !(PullRequest{Labels: []string{"kelos:no-review"}}).HasLabel("kelos:no-review") {
		t.Error("PullRequest.HasLabel")
	}
}

func TestParseGitHubClosedPullRequestMerged(t *testing.T) {
	repo := `"repository":{"full_name":"sperano/vigie"}`
	for _, merged := range []bool{true, false} {
		body := fmt.Sprintf(`{"action":"closed",%s,"pull_request":{"number":3,"state":"closed","merged":%t}}`, repo, merged)
		ev, err := ParseGitHub(github("pull_request", "g", body))
		if err != nil {
			t.Fatalf("merged %t: %v", merged, err)
		}
		if ev.GitHub.PullRequest.Merged != merged {
			t.Errorf("merged = %t, want %t", ev.GitHub.PullRequest.Merged, merged)
		}
	}
}

func TestParseBySource(t *testing.T) {
	if _, err := Parse(Delivery{Source: SourceWikiComment, Body: []byte(`{}`)}); !errors.Is(err, ErrUnsupported) ||
		!strings.Contains(err.Error(), `"wiki-comment"`) {
		t.Fatalf("Parse(wiki-comment) = %v, want unsupported naming the source", err)
	}
	if _, err := Parse(Delivery{Source: "vikunja", Body: []byte(`{"event_name":"task.updated","data":{"task":{"id":1}}}`)}); !errors.Is(err, ErrUnsupported) ||
		!strings.Contains(err.Error(), `"vikunja"`) {
		t.Fatalf("Parse(vikunja) = %v, want unsupported naming the source", err)
	}
	ev, err := Parse(Delivery{Source: SourceTask, Body: []byte(`{"event_name":"task.updated","data":{"task":{"id":1}}}`)})
	if err != nil || ev.Kind != TaskUpdated {
		t.Fatalf("Parse(task) = %+v, %v", ev, err)
	}
	ev, err = Parse(Delivery{Source: SourceGitHub, Headers: map[string]string{GitHubEventHeader: "push",
		GitHubDeliveryHeader: "g"}, Body: []byte(`{"repository":{"full_name":"a/b"}}`)})
	if err != nil || ev.Kind != GitHubPush {
		t.Fatalf("Parse(github) = %+v, %v", ev, err)
	}
}

func TestParseTaskUpdateSynthetic(t *testing.T) {
	ev, err := ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3},` +
		`"gordon":{"requeue":"vikunja/task.updated/5/x","depth":1}}}`))
	if err != nil || ev.OnTask.Synthetic == nil || ev.OnTask.Synthetic.Requeue != "vikunja/task.updated/5/x" ||
		ev.OnTask.Synthetic.Depth != 1 {
		t.Fatalf("synthetic %+v, %v", ev.OnTask, err)
	}
	_, err = ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3},` +
		`"gordon":{"requeue":"k","depth":-1000000}}}`))
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("negative depth: %v, want ErrMalformed", err)
	}
	blocker, err := ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3},` +
		`"gordon":{"requeue":"vikunja/task.updated/5/x","depth":1,"blocker":5}}}`))
	if err != nil || blocker.OnTask.Synthetic == nil || blocker.OnTask.Synthetic.Blocker != 5 ||
		blocker.DeliveryKey == ev.DeliveryKey {
		t.Fatalf("a blocker's requeue %+v, %v: want blocker 5, its own key", blocker.OnTask, err)
	}
	if ev.OnTask.Synthetic.Blocker != 0 {
		t.Fatalf("a requeue naming no blocker reads blocker %d", ev.OnTask.Synthetic.Blocker)
	}
	plain, err := ParseTaskUpdate([]byte(`{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3}}}`))
	if err != nil || plain.OnTask.Synthetic != nil || plain.DeliveryKey == ev.DeliveryKey {
		t.Fatalf("plain delivery %+v, %v: no marker, its own key", plain.OnTask, err)
	}
}

// TestParseGitHubConflict: only a synthetic delivery's Workspace counts;
// the base SHA is kept.
func TestParseGitHubConflict(t *testing.T) {
	body := `{"action":"gordon-conflict","repository":{"full_name":"sperano/vigie"},"gordon":{"workspace":"vigie"},` +
		`"pull_request":{"number":3,"state":"open","user":{"login":"sperano"},"head":{"ref":"kelos/vikunja-9","sha":"abc"},` +
		`"base":{"ref":"main","sha":"b45e"}}}`
	d := github("pull_request", "g5", body)
	webhook, err := ParseGitHub(d)
	if err != nil {
		t.Fatal(err)
	}
	if webhook.GitHub.Synthetic || webhook.GitHub.ConflictWorkspace != "" || webhook.GitHub.PullRequest.BaseSHA != "b45e" {
		t.Errorf("webhook %+v", webhook.GitHub)
	}
	d.Headers[SyntheticHeader] = "reconcile"
	synthetic, err := ParseGitHub(d)
	if err != nil {
		t.Fatal(err)
	}
	if !synthetic.GitHub.Synthetic || synthetic.GitHub.ConflictWorkspace != "vigie" || synthetic.Action != ActionConflict ||
		synthetic.RequestKey != "github/sperano/vigie/pull/3/gordon-conflict/abc" {
		t.Errorf("synthetic %+v, request %q", synthetic.GitHub, synthetic.RequestKey)
	}
}

const (
	pushSHA = "0123456789abcdef0123456789abcdef01234567"
	pushOld = "89abcdef0123456789abcdef0123456789abcdef"
)

func TestParseGitHubPush(t *testing.T) {
	ev, err := ParseGitHub(github("push", "g7", `{"ref":"refs/heads/main","before":"`+pushOld+`","after":"`+pushSHA+`",`+
		`"created":true,"pusher":{"name":"eric"},`+
		`"repository":{"full_name":"sperano/vigie"},"sender":{"login":"sperano"},"commits":[`+
		`{"added":["a.go"],"removed":["b.go"],"modified":["c.go","a.go"]},{"added":[],"removed":[],"modified":["b.go","d.go"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &Push{Ref: "refs/heads/main", Before: pushOld, After: pushSHA, Created: true, Pusher: "eric",
		Files: []string{"a.go", "b.go", "c.go", "d.go"}}
	if ev.Kind != GitHubPush || ev.RequestKey != "" || ev.DeliveryKey != "github/delivery/g7" || !reflect.DeepEqual(ev.GitHub.Push, want) {
		t.Errorf("push %+v %+v, want %+v", ev, ev.GitHub.Push, want)
	}
	if b := ev.GitHub.Push.Branch(); b != "main" || !ev.GitHub.Push.Valid() {
		t.Errorf("branch %q valid %v", b, ev.GitHub.Push.Valid())
	}
	tag, err := ParseGitHub(github("push", "g8", `{"ref":"refs/tags/v1","after":"`+strings.Repeat("0", 40)+`","deleted":true,`+
		`"repository":{"full_name":"sperano/vigie"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if p := tag.GitHub.Push; !p.Deleted || p.Branch() != "" || p.Files != nil {
		t.Errorf("tag deletion %+v branch %q", p, p.Branch())
	}
}

func TestPushNoBefore(t *testing.T) {
	for name, c := range map[string]struct {
		p    Push
		want bool
	}{
		"before":       {Push{Before: pushOld}, false},
		"created flag": {Push{Before: pushOld, Created: true}, true},
		"zero before":  {Push{Before: strings.Repeat("0", 40)}, true},
		"no before":    {Push{}, true},
	} {
		if got := c.p.NoBefore(); got != c.want {
			t.Errorf("%s: NoBefore() = %v, want %v", name, got, c.want)
		}
	}
}

func TestPushValid(t *testing.T) {
	for name, c := range map[string]struct {
		p    Push
		want bool
	}{
		"sha-1":        {Push{Ref: "refs/heads/main", After: pushSHA}, true},
		"sha-256":      {Push{Ref: "refs/heads/main", After: strings.Repeat("ab", 32)}, true},
		"no ref":       {Push{After: pushSHA}, false},
		"no after":     {Push{Ref: "refs/heads/main"}, false},
		"short after":  {Push{Ref: "refs/heads/main", After: "0123456789ab"}, false},
		"upper after":  {Push{Ref: "refs/heads/main", After: strings.ToUpper(pushSHA)}, false},
		"after suffix": {Push{Ref: "refs/heads/main", After: pushSHA + "\nx"}, false},
	} {
		if got := c.p.Valid(); got != c.want {
			t.Errorf("%s: Valid() = %v, want %v", name, got, c.want)
		}
	}
}

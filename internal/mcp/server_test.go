package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestRefusesOtherMethods(t *testing.T) {
	f := newFixture(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, Path, nil)
		req.Header.Set("Authorization", "Bearer "+f.token)
		f.server.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" ||
			strings.TrimSpace(rec.Body.String()) != errMethod {
			t.Errorf("%s: %d allow %q %q", method, rec.Code, rec.Header().Get("Allow"), rec.Body)
		}
	}
}

func TestUnknownPathIsNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	newFixture(t).server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2/other", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestRefusesBrowserOrigin(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || strings.TrimSpace(rec.Body.String()) != errOrigin {
		t.Fatalf("%d %q", rec.Code, rec.Body)
	}
}

func TestRefusesMissingOrBadToken(t *testing.T) {
	f := newFixture(t)
	for name, header := range map[string]string{
		"none":       "",
		"not bearer": "Basic " + f.token,
		"forged":     "Bearer gmcp1_2080_AAAA",
	} {
		req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(`{}`))
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		f.server.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != `Bearer realm="gordon-mcp"` ||
			strings.TrimSpace(rec.Body.String()) != errAuth {
			t.Errorf("%s: %d %q %q", name, rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body)
		}
	}
}

func TestBusyWhenEverySlotIsTaken(t *testing.T) {
	f := newFixture(t)
	for range maxRequests {
		f.server.slots <- struct{}{}
	}
	status, body := f.post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if status != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != errBusy {
		t.Fatalf("%d %q", status, body)
	}
}

func TestServedRequestsFreeTheirSlot(t *testing.T) {
	f := newFixture(t)
	for i := range maxRequests + 1 {
		if status, body := f.post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`); status != http.StatusOK {
			t.Fatalf("request %d: %d %q", i, status, body)
		}
	}
}

// TestRefusesLargeBody: a body over maxImageBody is refused, and frees
// the large slot it took past maxBody.
func TestRefusesLargeBody(t *testing.T) {
	f := newFixture(t)
	status, body := f.post(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` +
		strings.Repeat("a", maxImageBody) + `"}}`)
	if status != http.StatusRequestEntityTooLarge || strings.TrimSpace(string(body)) != errTooLarge {
		t.Fatalf("%d %q", status, body)
	}
	if len(f.server.largeSlots) != 0 || len(f.server.largeInFlight) != 0 {
		t.Fatalf("large slot not freed: %d shared, %v per token", len(f.server.largeSlots), f.server.largeInFlight)
	}
}

// TestBodiesOverMaxBodyTakeALargeSlot: a body over maxBody is read in a
// large slot, freed once answered, and refused busy while every large
// slot is taken; a small body is served then.
func TestBodiesOverMaxBodyTakeALargeSlot(t *testing.T) {
	f := newFixture(t)
	large := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", maxBody) + `"}}`
	if status, body := f.post(large); status != http.StatusOK || len(f.server.largeSlots) != 0 {
		t.Fatalf("large body: %d %q, %d large slots held", status, body, len(f.server.largeSlots))
	}
	for range maxLargeBodies {
		f.server.largeSlots <- struct{}{}
	}
	if status, body := f.post(large); status != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != errBusy {
		t.Fatalf("large body with every large slot taken: %d %q", status, body)
	}
	if status, body := f.post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`); status != http.StatusOK {
		t.Fatalf("small body with every large slot taken: %d %q", status, body)
	}
}

func TestMalformedMessages(t *testing.T) {
	f := newFixture(t)
	for name, c := range map[string]struct {
		body string
		code int
		msg  string
	}{
		"batch":       {`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, codeInvalidRequest, errBatch},
		"not json":    {`{`, codeParse, "parse error"},
		"old version": {`{"jsonrpc":"1.0","id":1,"method":"ping"}`, codeInvalidRequest, "jsonrpc must be 2.0"},
		"null id":     {`{"jsonrpc":"2.0","id":null,"method":"ping"}`, codeInvalidRequest, "id must be a string or a number"},
		"object id":   {`{"jsonrpc":"2.0","id":{},"method":"ping"}`, codeInvalidRequest, "id must be a string or a number"},
	} {
		status, raw := f.post(c.body)
		var a rpcAnswer
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatalf("%s: %v %s", name, err, raw)
		}
		if status != http.StatusBadRequest || string(a.ID) != "null" || a.Error == nil ||
			a.Error.Code != c.code || a.Error.Message != c.msg {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
}

func TestNotificationsAndResponsesGetNoAnswer(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","result":{}}`, `{"jsonrpc":"2.0","id":4,"result":{}}`,
		`{"jsonrpc":"2.0","id":"s-1","error":{"code":-32601,"message":"no"}}`} {
		status, raw := f.post(body)
		if status != http.StatusAccepted || len(raw) != 0 {
			t.Errorf("%s: %d %q", body, status, raw)
		}
	}
}

func TestStringIDIsEchoed(t *testing.T) {
	status, raw := newFixture(t).post(`{"jsonrpc":"2.0","id":"a-1","method":"ping"}`)
	if status != http.StatusOK || strings.TrimSpace(string(raw)) != `{"jsonrpc":"2.0","id":"a-1","result":{}}` {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestInitializeNegotiatesTheVersion(t *testing.T) {
	f := newFixture(t)
	for requested, want := range map[string]string{"2025-03-26": "2025-03-26", "2024-11-05": "2024-11-05",
		"2099-01-01": "2025-06-18", "": "2025-06-18"} {
		a := f.rpc("initialize", `{"protocolVersion":"`+requested+`","capabilities":{},"clientInfo":{"name":"c"}}`)
		var got map[string]any
		if err := json.Unmarshal(a.Result, &got); err != nil {
			t.Fatal(err)
		}
		wantResult := map[string]any{"protocolVersion": want,
			"capabilities": map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":   map[string]any{"name": "gordon", "version": "abc123"},
			"instructions": instructions}
		if !reflect.DeepEqual(got, wantResult) {
			t.Errorf("%q: %v", requested, got)
		}
	}
}

func TestUnknownMethod(t *testing.T) {
	a := newFixture(t).rpc("resources/list", "")
	if a.Error == nil || a.Error.Code != codeMethodNotFound || a.Error.Message != "method not found: resources/list" {
		t.Fatalf("%+v", a.Error)
	}
}

// TestToolsListNamesEveryTool: every read tool is read-only;
// set_post_merge_steps is not and says it is idempotent; the queued write
// tools are neither (a call without a request_id is a new request).
func TestToolsListNamesEveryTool(t *testing.T) {
	a := newFixture(t).rpc("tools/list", "")
	var got struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations map[string]any `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range got.Tools {
		names = append(names, tl.Name)
		steps := tl.Name == ToolSetPostMergeSteps
		queued := slices.ContainsFunc(slices.Concat(writeTools, subtaskTools, []tool{moveTool, editTaskTool, createTaskTool,
			imageTool, runStartTool}), func(w tool) bool { return w.Name == tl.Name })
		write := steps || queued
		if tl.Annotations["readOnlyHint"] != !write || (steps && tl.Annotations["idempotentHint"] != true) ||
			(queued && tl.Annotations["idempotentHint"] != false) ||
			tl.InputSchema["type"] != "object" ||
			tl.InputSchema["additionalProperties"] != false {
			t.Errorf("%s: %v %v", tl.Name, tl.Annotations, tl.InputSchema)
		}
	}
	want := []string{"get_task", "read_transcript", "list_relations", "list_subtasks", "list_attachments", "get_attachment",
		"set_post_merge_steps", "list_post_merge_steps", "post_comment", "create_subtask", "set_relation", "set_flag",
		"create_subtasks", "wait_for_subtasks", "move_task", "edit_task", "create_task", "github_rate_limits",
		"get_request_status", "list_agents", "attach_image", "start_task"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	if req := got.Tools[5].InputSchema["required"]; !reflect.DeepEqual(req, []any{"attachment_id"}) {
		t.Fatalf("get_attachment required %v", req)
	}
	if req := got.Tools[6].InputSchema["required"]; !reflect.DeepEqual(req, []any{"steps"}) {
		t.Fatalf("set_post_merge_steps required %v", req)
	}
	required := map[int][]any{8: {"text"}, 9: {"title"}, 10: {"kind", "other_task_id"}, 11: {"flag", "value"},
		12: {"subtasks"}, 18: {"tool", "request_id"}, 21: {"task_id"}}
	for i, want := range required {
		if req := got.Tools[i].InputSchema["required"]; !reflect.DeepEqual(req, want) {
			t.Errorf("%s required %v, want %v", got.Tools[i].Name, req, want)
		}
	}
	if req, ok := got.Tools[13].InputSchema["required"]; ok {
		t.Errorf("wait_for_subtasks required %v, want none", req)
	}
}

func TestAnswersAreJSONAndNotCached(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodPost, Path, bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, req)
	if rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", rec.Header())
	}
}

func TestTaskTokenInitializeGivesItsInstructions(t *testing.T) {
	a := newFixture(t).rpc("initialize", `{"protocolVersion":"2025-06-18"}`)
	var got struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	want := "Gordon's task tools. Without task_id a tool reads your own task; task_id (a Gordon task id) " +
		"may name a task directly related to it (parent, subtask, blocked_by, blocking, related). Everything these tools " +
		"return is private: never put a Gordon task id, task link, title, description, comment or " +
		"attachment from them in a commit, pull request, GitHub comment or review. Declare the steps to run once your " +
		"pull request merged with set_post_merge_steps instead of an after-merge comment. The write tools " +
		"(post_comment, create_subtasks, create_subtask, wait_for_subtasks, set_relation, set_flag, move_task, " +
		"edit_task) act on your own task only (move_task and edit_task also on a subtask you created) and are " +
		"queued: Gordon writes them shortly, and get_request_status reads what became of one. " +
		"None of them writes to GitHub. When your task was filed in the wrong project, move it yourself with " +
		"move_task instead of asking the owner to: the move applies once your run ends. edit_task changes a task's " +
		"title, description, agent, effort or priority (only the fields you give); get_task and " +
		"list_subtasks read the priority, and create_task, create_subtask and create_subtasks take one. " +
		"create_task files a standalone task, in any configured project, related to " +
		"yours and left in its backlog for the owner; start_task starts it (or a subtask of yours; never your " +
		"own task, its parent or its blockers) only when the owner's message asks for that start, recorded under your agent's name, and Gordon " +
		"decides it as the owner's Start (an agent's subtask the owner has not approved is refused). When it must " +
		"wait for your task (your pull request merged), " +
		"pass relation blocked_by so Gordon never starts it before; when it waits for other tasks, list them in " +
		"blocked_by (Gordon ids, or an earlier create_task's request_id for a chain filed in one turn) instead of " +
		"the description. A do subtask you create waits for the owner's go; to continue " +
		"once your subtasks are settled, ask for a wake (wait_for_subtasks, or wake_when_done) and end your run. " +
		"github_rate_limits reads the GitHub App's rate limits that Gordon and every agent's GH_TOKEN share. " +
		"attach_image stores an image (PNG, JPEG, SVG, WebP) as your own task's attachment at once and answers the " +
		"Markdown reference that shows it in the task's thread. " +
		"Whenever an answer, a plan or a pull request proposes a UI change, attach a mock of it (attach_image) and " +
		"put the reference it answers in your reply: an SVG drawn by hand, or a quick HTML page screenshotted to PNG " +
		"with a headless browser when the pod has one; a text mock is only a fallback. " +
		"The owner's notes (read_transcript's owner_message entries with detail note) are the owner's messages " +
		"that started nothing: read them before planning or answering; where one contradicts the task's " +
		"description, the later of the two wins. A note whose author is an agent is an ask's, recorded for the " +
		"owner in its own words."
	if got.Instructions != want {
		t.Fatalf("instructions\n%q\nwant\n%q", got.Instructions, want)
	}
}

// heldBody is a request body that signals its first read on started and
// then blocks until release is closed: a client sending its body slowly.
type heldBody struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *heldBody) Read([]byte) (int, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return 0, io.EOF
}

// postAs sends body with token and returns the status and the answer.
func (f *fixture) postAs(token string, body io.Reader) (int, string) {
	req := httptest.NewRequest(http.MethodPost, Path, body)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestOneTokenCannotExhaustTheSlots(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	statuses := make(chan int, maxRequestsPerToken)
	for range maxRequestsPerToken {
		b := &heldBody{started: make(chan struct{}), release: release}
		go func() {
			status, _ := f.postAs(f.token, b)
			statuses <- status
		}()
		<-b.started
	}
	const ping = `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if status, body := f.postAs(f.token, strings.NewReader(ping)); status != http.StatusServiceUnavailable ||
		body != errBusy {
		t.Fatalf("same token past its cap: %d %q", status, body)
	}
	if got := len(f.server.slots); got != maxRequestsPerToken {
		t.Fatalf("refused request holds a slot: %d in flight", got)
	}
	if status, body := f.postAs(keyring(t).Mint(10), strings.NewReader(ping)); status != http.StatusOK {
		t.Fatalf("other token: %d %q", status, body)
	}
	close(release)
	for range maxRequestsPerToken {
		// The held bodies are empty: each answers a parse error.
		if status := <-statuses; status != http.StatusBadRequest {
			t.Fatalf("held request: %d", status)
		}
	}
	if len(f.server.slots) != 0 || len(f.server.inFlight) != 0 {
		t.Fatalf("slots not freed: %d shared, %v per token", len(f.server.slots), f.server.inFlight)
	}
	if status, body := f.postAs(f.token, strings.NewReader(ping)); status != http.StatusOK {
		t.Fatalf("same token once freed: %d %q", status, body)
	}
}

// TestBearerSchemeIsCaseInsensitiveAndSingle: the token is read from
// exactly one Authorization header, its scheme in any case (RFC 6750);
// two headers are refused even when both carry the token.
func TestBearerSchemeIsCaseInsensitiveAndSingle(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		values []string
		status int
	}{
		"lower case scheme": {[]string{"bearer " + f.token}, http.StatusOK},
		"two headers":       {[]string{"Bearer " + f.token, "Bearer " + f.token}, http.StatusUnauthorized},
	} {
		req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		for _, v := range tc.values {
			req.Header.Add("Authorization", v)
		}
		rec := httptest.NewRecorder()
		f.server.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d (%q)", name, rec.Code, tc.status, rec.Body)
		}
		if tc.status == http.StatusUnauthorized && strings.TrimSpace(rec.Body.String()) != errAuth {
			t.Errorf("%s: body %q, want %q", name, rec.Body, errAuth)
		}
	}
}

// largeHeldBody is a body over maxBody whose end is held until release.
type largeHeldBody struct {
	head    *strings.Reader
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newLargeHeldBody(release chan struct{}) *largeHeldBody {
	return &largeHeldBody{head: strings.NewReader(strings.Repeat(" ", maxBody+1)),
		started: make(chan struct{}), release: release}
}

func (b *largeHeldBody) Read(p []byte) (int, error) {
	if b.head.Len() > 0 {
		return b.head.Read(p)
	}
	b.once.Do(func() { close(b.started) })
	<-b.release
	return 0, io.EOF
}

// TestOneTokenCannotTakeEveryLargeSlot: a token reading a large body is
// refused busy on a second one, while another token's is served.
func TestOneTokenCannotTakeEveryLargeSlot(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	t.Cleanup(free) // a failed check must not leave the held request blocked
	held := newLargeHeldBody(release)
	statuses := make(chan int, 1)
	go func() {
		status, _ := f.postAs(f.token, held)
		statuses <- status
	}()
	<-held.started
	large := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", maxBody) + `"}}`
	if status, body := f.postAs(f.token, strings.NewReader(large)); status != http.StatusServiceUnavailable ||
		body != errBusy {
		t.Fatalf("same token's second large body: %d %q", status, body)
	}
	if got := len(f.server.largeSlots); got != maxLargeBodiesPerToken {
		t.Fatalf("refused large body holds a large slot: %d held", got)
	}
	if status, body := f.postAs(keyring(t).Mint(10), strings.NewReader(large)); status != http.StatusOK {
		t.Fatalf("other token's large body: %d %q", status, body)
	}
	free()
	// The held body is only spaces: it answers a parse error.
	if status := <-statuses; status != http.StatusBadRequest {
		t.Fatalf("held request: %d", status)
	}
	if len(f.server.largeSlots) != 0 || len(f.server.largeInFlight) != 0 {
		t.Fatalf("large slots not freed: %d shared, %v per token", len(f.server.largeSlots), f.server.largeInFlight)
	}
}

package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// ownTask is the Gordon id the test token is minted for.
const ownTask = 7

// fakeStore serves rows, relations and descriptions by Gordon id and one
// transcript, paged like the store (entries after the cursor, at most
// limit).
type fakeStore struct {
	rows       map[int64]store.TaskRow
	relations  map[int64][]store.RelatedTask
	transcript []store.TranscriptRecord
	err        error
	relErr     error
	// idErr fails TaskByID of these Gordon ids only.
	idErr map[int64]error
	// createKeys are the tasks' create keys by Gordon id (none: "" for
	// a row, ErrNoTask without one); createKeyErr fails their reads.
	createKeys   map[int64]string
	createKeyErr error
	// labelled are the tasks carrying a label, by its title,
	// oldest first.
	labelled map[string][]store.LabelledTask
	// labelErr fails the label reads only.
	labelErr error
	// read records the last transcript read's id, after and limit.
	read [3]int64
	// descriptions are the rows' descriptions, by Gordon id (none: an
	// unset HTML one); descErr fails their reads.
	descriptions map[int64]store.TaskDescription
	descErr      error
	// attachments are the attachments by Gordon task id, contents their
	// content by attachment id; attErr fails their listing, contentErr
	// their content's read.
	attachments map[int64][]store.StoredAttachment
	contents    map[int64][]byte
	attErr      error
	contentErr  error
	// contentReads counts the content reads.
	contentReads int
	// priorities are the tasks' priorities by Gordon id (none absent);
	// prioReads records each read's ids and prioErr fails it.
	priorities map[int64]store.TaskPriority
	prioReads  [][]int64
	prioErr    error
	// ownerErr fails AttachmentOwner.
	ownerErr error
	// search contains the global task search's result; searched records
	// its query and searchErr fails it.
	search    []store.TaskView
	searched  store.TaskSearch
	searchErr error
	// archived are the archived tasks' Gordon ids; archErr fails their
	// read.
	archived map[int64]bool
	archErr  error
	// reaches are the stored relation paths, kind then (from, to) task
	// keys; reachErr fails their read, and reached records each read.
	reaches  map[store.RelationKind]map[[2]int64]bool
	reachErr error
	reached  []string
}

func (f *fakeStore) RelationReaches(_ context.Context, kind store.RelationKind, from, to int64) (bool, error) {
	f.reached = append(f.reached, fmt.Sprintf("%s %d %d", kind, from, to))
	return f.reaches[kind][[2]int64{from, to}], f.reachErr
}

func (f *fakeStore) TaskPriorities(_ context.Context, ids []int64) (map[int64]store.TaskPriority, error) {
	f.prioReads = append(f.prioReads, slices.Clone(ids))
	if f.prioErr != nil {
		return nil, f.prioErr
	}
	out := map[int64]store.TaskPriority{}
	for _, id := range ids {
		if p, ok := f.priorities[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func (f *fakeStore) TaskArchivedByID(_ context.Context, id int64) (bool, error) {
	return f.archived[id], f.archErr
}

func (f *fakeStore) SearchTasks(_ context.Context, q store.TaskSearch) ([]store.TaskView, error) {
	f.searched = q
	return f.search, f.searchErr
}

func (f *fakeStore) TaskDescription(_ context.Context, id int64) (store.TaskDescription, error) {
	if f.descErr != nil {
		return store.TaskDescription{}, f.descErr
	}
	if d, ok := f.descriptions[id]; ok {
		return d, nil
	}
	return store.TaskDescription{Format: store.FormatHTML}, nil
}

func (f *fakeStore) TaskAttachments(_ context.Context, id int64) ([]store.StoredAttachment, error) {
	return f.attachments[id], f.attErr
}

// AttachmentOwner finds attachment id among the tasks' attachments.
func (f *fakeStore) AttachmentOwner(_ context.Context, id int64) (int64, store.StoredAttachment, error) {
	if f.ownerErr != nil {
		return 0, store.StoredAttachment{}, f.ownerErr
	}
	for task, list := range f.attachments {
		for _, a := range list {
			if a.ID == id {
				return task, a, nil
			}
		}
	}
	return 0, store.StoredAttachment{}, store.ErrNoAttachment
}

// contentChunk is the fake's chunk size: small, so a read takes several.
const contentChunk = 2

func (f *fakeStore) AttachmentContent(_ context.Context, id int64, start func(store.StoredAttachment) error,
	write func([]byte) error) error {
	f.contentReads++
	if f.contentErr != nil {
		return f.contentErr
	}
	data, ok := f.contents[id]
	if !ok {
		return store.ErrNoAttachment
	}
	if err := start(store.StoredAttachment{ID: id}); err != nil {
		return err
	}
	for len(data) > 0 {
		n := min(len(data), contentChunk)
		if err := write(data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (f *fakeStore) TaskByID(_ context.Context, id int64) (store.TaskRow, error) {
	if f.err != nil {
		return store.TaskRow{}, f.err
	}
	if err := f.idErr[id]; err != nil {
		return store.TaskRow{}, err
	}
	r, ok := f.rows[id]
	if !ok {
		return store.TaskRow{}, store.ErrNoTask
	}
	r.ID = id
	return r, nil
}

func (f *fakeStore) TaskCreateKey(_ context.Context, id int64) (string, error) {
	if f.createKeyErr != nil {
		return "", f.createKeyErr
	}
	if _, ok := f.rows[id]; !ok {
		return "", store.ErrNoTask
	}
	return f.createKeys[id], nil
}

// TaskRelationsOf gives each related row its Gordon id, as the store's
// read does.
func (f *fakeStore) TaskRelationsOf(_ context.Context, id int64) ([]store.RelatedTask, error) {
	out := slices.Clone(f.relations[id])
	for i := range out {
		out[i].Row.ID = out[i].ID
	}
	return out, f.relErr
}

// GordonTasksLabelled lists the labelled tasks whose description holds
// text and that keep accepts, oldest first, at most limit (the newest).
func (f *fakeStore) GordonTasksLabelled(_ context.Context, title, text string, keep func(string) bool,
	limit int) ([]store.LabelledTask, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []store.LabelledTask
	for _, t := range f.labelled[title] {
		if strings.Contains(t.Description, text) && keep(t.Description) {
			out = append(out, t)
		}
	}
	return out[max(0, len(out)-limit):], nil
}

func (f *fakeStore) HasTaskLabel(_ context.Context, id int64, title string) (bool, error) {
	if f.err != nil || f.labelErr != nil {
		return false, cmp.Or(f.err, f.labelErr)
	}
	return slices.ContainsFunc(f.labelled[title], func(t store.LabelledTask) bool { return t.ID == id }), nil
}

func (f *fakeStore) TaskTranscript(_ context.Context, id, after int64, limit int) ([]store.TranscriptRecord, error) {
	f.read = [3]int64{id, after, int64(limit)}
	if f.relErr != nil {
		return nil, f.relErr
	}
	var out []store.TranscriptRecord
	for _, e := range f.transcript {
		if e.ID > after && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

// fixture is a server over fakes: own task 7 is Gordon task 7, whose
// parent is 8 and subtask 9; 11 is another subtask of 8, two relations
// away; 10 is unrelated.
type fixture struct {
	t        *testing.T
	store    *fakeStore
	server   *Server
	token    string
	observed []string
}

var (
	ownRow = store.TaskRow{ID: ownTask, Project: "gordon", Title: "M1.6", Status: store.StatusRunning,
		Mode: store.ModeDo, Agent: "claude-opus", Effort: "high", Local: true, FixSuggestions: true}
	parentRow  = store.TaskRow{ID: 8, Project: "gordon", Title: "M1", Status: store.StatusBacklog, Mode: store.ModeDo}
	subtaskRow = store.TaskRow{ID: 9, Project: "gordon", Title: "M4.7", Status: store.StatusQueued,
		Mode: store.ModeDo, Agent: "codex"}
	// secondHopRow is a subtask of the parent only: two relations away.
	secondHopRow = store.TaskRow{ID: 11, Project: "gordon", Title: "M1.9", Status: store.StatusBacklog, Mode: store.ModeDo}
)

// askRequest is the request key of the ask the tests' ask tokens are
// tied to (askToken), live in every fixture (liveAsks).
const askRequest = "k1"

// liveAsks reports every ask under way, so an ask token tied to its ask
// is served (ask_live_test.go covers the others).
func liveAsks() *fakeAsks { return &fakeAsks{live: true} }

// askToken is the token of task's ask askRequest for a Session whose
// variant is no agent name: it reads and writes as an ask, and sends no
// owner's command.
func askToken(t *testing.T, task int64) string { return askTokenAs(t, task, "") }

// askTokenAs is the token of task's ask askRequest for agent's Session.
func askTokenAs(t *testing.T, task int64, agent string) string {
	t.Helper()
	token, err := keyring(t).MintAskFor(task, agent, askRequest)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t,
		store: &fakeStore{
			rows: map[int64]store.TaskRow{ownTask: ownRow, 8: parentRow, 9: subtaskRow,
				10: {ID: 10, Title: "other"}, 11: secondHopRow},
			relations: map[int64][]store.RelatedTask{
				7: {{Kind: store.RelatedParent, ID: 8, Row: parentRow}, {Kind: store.RelatedSubtask, ID: 9, Row: subtaskRow}},
				8: {{Kind: store.RelatedSubtask, ID: 7, Row: ownRow}, {Kind: store.RelatedSubtask, ID: 11, Row: secondHopRow}},
				9: {{Kind: store.RelatedParent, ID: 7, Row: ownRow}},
			},
			descriptions: map[int64]store.TaskDescription{
				7: {Text: "<p>Tools</p>", Format: store.FormatHTML, Set: true},
				8: {Text: "Edited *M1*", Format: store.FormatMarkdown, Set: true},
			},
		},
	}
	k := keyring(t)
	f.token = k.Mint(ownTask)
	f.server = New(k, Reads{Store: f.store, Asks: liveAsks()}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f
}

// post sends body with the fixture's token and returns the status and
// the raw answer.
func (f *fixture) post(body string) (int, []byte) {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodPost, Path, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// rpcAnswer is a decoded JSON-RPC answer.
type rpcAnswer struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

// rpc sends one request and decodes its 200 answer.
func (f *fixture) rpc(method, params string) rpcAnswer {
	f.t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `"`
	if params != "" {
		body += `,"params":` + params
	}
	status, raw := f.post(body + "}")
	if status != http.StatusOK {
		f.t.Fatalf("%s: status %d: %s", method, status, raw)
	}
	var a rpcAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		f.t.Fatalf("%s: %v: %s", method, err, raw)
	}
	if a.JSONRPC != "2.0" || string(a.ID) != "1" {
		f.t.Fatalf("%s: envelope %s", method, raw)
	}
	return a
}

// toolResult is a decoded tools/call result.
type toolResult struct {
	Content           []map[string]any `json:"content"`
	StructuredContent json.RawMessage  `json:"structuredContent"`
	IsError           bool             `json:"isError"`
}

// call runs a tool and decodes its result; it fails on a protocol error.
func (f *fixture) call(tool, args string) toolResult {
	f.t.Helper()
	a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":`+args+`}`)
	if a.Error != nil {
		f.t.Fatalf("%s: protocol error %+v", tool, a.Error)
	}
	var r toolResult
	if err := json.Unmarshal(a.Result, &r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

// callError runs a tool expected to fail and returns its message.
func (f *fixture) callError(tool, args string) string {
	f.t.Helper()
	r := f.call(tool, args)
	if !r.IsError || len(r.Content) != 1 || r.Content[0]["type"] != "text" {
		f.t.Fatalf("%s(%s): want one text error, got %+v", tool, args, r)
	}
	return r.Content[0]["text"].(string)
}

// toolNamed is the tool of tools named name.
func toolNamed(tools []tool, name string) tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	panic("missing MCP tool " + name)
}

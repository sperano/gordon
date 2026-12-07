package graph_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

func costStore() *graphtest.Store {
	s := streamsStore()
	s.Streams[1001][1].Run = json.RawMessage(`{"runner":"codex","phase":"running"}`)
	s.Usage = map[string][]store.AttemptUsage{
		"aa": {{TaskUID: "aa", Attempt: "x1", Session: json.RawMessage(
			`{"scope":"session","inputTokens":18,"outputTokens":202,"cacheReadTokens":48384,"cacheWriteTokens":2048,"costUSD":"0.4182"}`)}},
		"bb": {{TaskUID: "bb", Attempt: "a1", Steps: 2, StepsPriced: 2, StepCost: "0.0309",
			StepTokens: store.UsageTokens{Input: 3000000000, Reasoning: 4}}},
	}
	return s
}

func TestTaskCostAnswersEveryField(t *testing.T) {
	a := run(t, costStore(), `{ task(id: 1) { cost { status costUSD omittedRuns
		tokens { input output cacheRead cacheWrite reasoning }
		runs { taskUid runName runner final status costUSD notes createdAt
			tokens { input reasoning }
			attempts { id status costUSD source tokens { input output } } } } } }`)
	wantData(t, a, `{"task":{"cost":{"status":"PARTIAL","costUSD":"0.4491","omittedRuns":0,
		"tokens":{"input":3000000018,"output":202,"cacheRead":48384,"cacheWrite":2048,"reasoning":4},
		"runs":[
		{"taskUid":"aa","runName":"vik-1001-impl","runner":null,"final":true,"status":"COMPLETE","costUSD":"0.4182",
		"notes":[],"createdAt":"2026-12-01T10:00:00Z","tokens":{"input":18,"reasoning":0},
		"attempts":[{"id":"x1","status":"COMPLETE","costUSD":"0.4182","source":"session","tokens":{"input":18,"output":202}}]},
		{"taskUid":"bb","runName":"vik-1001-impl","runner":"codex","final":false,"status":"PARTIAL","costUSD":"0.0309",
		"notes":["in-progress","no-usage-reported"],"createdAt":"2026-12-02T11:30:00Z",
		"tokens":{"input":3000000000,"reasoning":4},
		"attempts":[{"id":"a1","status":"COMPLETE","costUSD":"0.0309","source":"step","tokens":{"input":3000000000,"output":0}},
		{"id":"a2","status":"UNKNOWN","costUSD":null,"source":"","tokens":{"input":0,"output":0}}]}]}}}`)
}

func TestTaskCostWithoutRunsIsUnknown(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantData(t, run(t, s, `{ task(id: 1) { cost { status costUSD omittedRuns runs { taskUid } } } }`),
		`{"task":{"cost":{"status":"UNKNOWN","costUSD":null,"omittedRuns":0,"runs":[]}}}`)
}

func TestTaskCostCountsOmittedRuns(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Streams: map[int64][]store.RunStreamView{}}
	for range 102 {
		s.Streams[1001] = append(s.Streams[1001], store.RunStreamView{TaskUID: "aa", Ended: store.StreamRunFinished})
	}
	var got struct {
		Task struct {
			Cost struct {
				OmittedRuns int
				Runs        []struct{ TaskUID string }
			}
		}
	}
	a := run(t, s, `{ task(id: 1) { cost { omittedRuns runs { taskUid } } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	if got.Task.Cost.OmittedRuns != 2 || len(got.Task.Cost.Runs) != 100 {
		t.Fatalf("omitted %d with %d runs, want 2 and 100", got.Task.Cost.OmittedRuns, len(got.Task.Cost.Runs))
	}
}

func TestTaskCostFailsWithTheStore(t *testing.T) {
	s := costStore()
	s.Fail = map[string]error{"TaskUsage": errors.New("connection refused")}
	wantError(t, run(t, s, `{ task(id: 1) { cost { status } } }`), "connection refused", `{"task":null}`)
}

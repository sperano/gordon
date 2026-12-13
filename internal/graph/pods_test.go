package graph_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/pods"
)

// fakePods answers snap and err to every read, and runPods and err to
// every run pods read, whose names it records in asked.
type fakePods struct {
	snap    pods.Snapshot
	runPods map[string]string
	err     error
	asked   *[][]string
}

func (f fakePods) Read(context.Context) (pods.Snapshot, error) { return f.snap, f.err }

func (f fakePods) RunPods(_ context.Context, names []string) (map[string]string, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, names)
	}
	return f.runPods, f.err
}

const podsFields = `status namespace metrics truncated pods { name kind description detail taskId project agent phase node
	createdAt startedAt ready containers restarts requests { cpuMillis memoryBytes } limits { cpuMillis memoryBytes }
	usage { cpuMillis memoryBytes } }`

func podsResolver(p graph.PodReader) *graph.Resolver {
	return &graph.Resolver{Routing: testRouting(), Owner: "eric", Pods: p}
}

func TestPodsOffWithoutAReader(t *testing.T) {
	a := runResolver(t, podsResolver(nil), `{ pods { `+podsFields+` } }`)
	wantData(t, a, `{"pods":{"status":"OFF","namespace":"","metrics":false,"truncated":false,"pods":[]}}`)
}

func TestPodsDownWhenTheReadFails(t *testing.T) {
	a := runResolver(t, podsResolver(fakePods{err: errors.New("forbidden")}), `{ pods { `+podsFields+` } }`)
	wantData(t, a, `{"pods":{"status":"DOWN","namespace":"","metrics":false,"truncated":false,"pods":[]}}`)
}

// TestPodsAnswersTheSnapshot: every pod field, a run's detail, task,
// project and agent, and an other pod's nulls (no task, no start, no usage).
func TestPodsAnswersTheSnapshot(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	started := created.Add(time.Minute)
	snap := pods.Snapshot{Namespace: "agents", Metrics: true, Pods: []pods.Pod{
		{Name: "grdn-7-x", Phase: "Running", Node: "n1", Created: created, Started: &started, Ready: 1, Containers: 2,
			Restarts: 3, Requests: pods.Resources{CPUMillis: 2000, MemoryBytes: 2 << 30},
			Limits: pods.Resources{MemoryBytes: 8 << 30}, Usage: &pods.Resources{CPUMillis: 1500, MemoryBytes: 200 << 20},
			Description: pods.Description{Kind: pods.KindRun, Text: "implementation of x task 7 with claude-opus",
				Detail: `implementation of x task "Fix X" with claude-opus`, TaskID: 7, Project: "x", Agent: "claude-opus"}},
		{Name: "session-x-0", Phase: "Pending", Created: created,
			Description: pods.Description{Kind: pods.KindSession, Text: "x ask chat bot", Project: "x"}},
		{Name: "w", Phase: "Unknown", Created: created, Description: pods.Description{Kind: pods.KindOther}},
	}}
	a := runResolver(t, podsResolver(fakePods{snap: snap}), `{ pods { `+podsFields+` } }`)
	wantData(t, a, `{"pods":{"status":"UP","namespace":"agents","metrics":true,"truncated":false,"pods":[
		{"name":"grdn-7-x","kind":"RUN","description":"implementation of x task 7 with claude-opus",
		 "detail":"implementation of x task \"Fix X\" with claude-opus","taskId":"7",
		 "project":"x","agent":"claude-opus","phase":"Running","node":"n1","createdAt":"2026-12-01T10:00:00Z",
		 "startedAt":"2026-12-01T10:01:00Z","ready":1,"containers":2,"restarts":3,
		 "requests":{"cpuMillis":2000,"memoryBytes":2147483648},"limits":{"cpuMillis":0,"memoryBytes":8589934592},
		 "usage":{"cpuMillis":1500,"memoryBytes":209715200}},
		{"name":"session-x-0","kind":"SESSION","description":"x ask chat bot","detail":null,"taskId":null,"project":"x","agent":null,
		 "phase":"Pending","node":"","createdAt":"2026-12-01T10:00:00Z","startedAt":null,"ready":0,"containers":0,
		 "restarts":0,"requests":{"cpuMillis":0,"memoryBytes":0},"limits":{"cpuMillis":0,"memoryBytes":0},"usage":null},
		{"name":"w","kind":"OTHER","description":"","detail":null,"taskId":null,"project":null,"agent":null,
		 "phase":"Unknown","node":"","createdAt":"2026-12-01T10:00:00Z","startedAt":null,"ready":0,"containers":0,
		 "restarts":0,"requests":{"cpuMillis":0,"memoryBytes":0},"limits":{"cpuMillis":0,"memoryBytes":0},"usage":null}]}}`)
}

// TestPodsAnswersTruncatedWithoutMetrics: each flag is read from its own
// field (the snapshot test above has them the other way round).
func TestPodsAnswersTruncatedWithoutMetrics(t *testing.T) {
	snap := pods.Snapshot{Namespace: "agents", Truncated: true}
	a := runResolver(t, podsResolver(fakePods{snap: snap}), `{ pods { `+podsFields+` } }`)
	wantData(t, a, `{"pods":{"status":"UP","namespace":"agents","metrics":false,"truncated":true,"pods":[]}}`)
}

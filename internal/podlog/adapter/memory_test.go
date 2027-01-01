package adapter

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/podlog/contract"
)

const mib = 1 << 20

func bytesOf(n int64) *int64 { return &n }

func memoryJSON(t *testing.T, m *contract.Memory) string {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestMemorySampleReadsEveryField(t *testing.T) {
	t.Parallel()
	events := run(t, "kelos-memory current=1082MiB max=8192MiB anon=389MiB file=690MiB shmem=0MiB top=79/claude/264MiB,80/python3/12MiB")
	if len(events) != 1 || events[0].Kind != contract.KindLifecycle {
		t.Fatalf("events = %+v, want one lifecycle event", events)
	}
	l := events[0].Lifecycle
	if l.Phase != contract.LifecycleMemorySample || events[0].Truncated != nil {
		t.Fatalf("lifecycle = %+v, truncated %v; want an uncut memory_sample", l, events[0].Truncated)
	}
	want := &contract.Memory{
		CurrentBytes: 1082 * mib,
		MaxBytes:     bytesOf(8192 * mib),
		AnonBytes:    bytesOf(389 * mib),
		FileBytes:    bytesOf(690 * mib),
		ShmemBytes:   bytesOf(0),
		Top: []contract.MemoryProcess{
			{PID: 79, Name: "claude", RSSBytes: 264 * mib},
			{PID: 80, Name: "python3", RSSBytes: 12 * mib},
		},
	}
	if got, w := memoryJSON(t, l.Memory), memoryJSON(t, want); got != w {
		t.Errorf("memory = %s, want %s", got, w)
	}
}

func TestMemorySampleOptionalFields(t *testing.T) {
	t.Parallel()
	events := run(t, "kelos-memory current=11MiB max=unlimited top=none")
	m := events[0].Lifecycle.Memory
	want := `{"currentBytes":11534336,"top":[]}`
	if got := memoryJSON(t, m); got != want {
		t.Errorf("memory = %s, want %s", got, want)
	}
}

func TestMemorySampleInsideOutputsBlock(t *testing.T) {
	t.Parallel()
	events := run(t, "---KELOS_OUTPUTS_START---", "branch: main", "kelos-memory current=1MiB max=2MiB top=none", "---KELOS_OUTPUTS_END---")
	if len(events) != 2 {
		t.Fatalf("got %d events, want the sample then the block: %+v", len(events), events)
	}
	if events[0].Source.Line != 3 || events[0].Lifecycle.Phase != contract.LifecycleMemorySample {
		t.Errorf("first event = %+v, want the sample at line 3", events[0])
	}
	if events[1].Lifecycle.Phase != contract.LifecycleKelosOutputs || len(events[1].Lifecycle.Outputs) != 1 {
		t.Errorf("second event = %+v, want the block with one output", events[1])
	}
}

func TestMalformedMemoryLineStaysRaw(t *testing.T) {
	t.Parallel()
	const full = "kelos-memory current=1MiB max=2MiB top=1/a/1MiB"
	lines := map[string]string{
		"the sampler's off notice": "kelos-memory off, no cgroup v2 memory.current in /sys/fs/cgroup",
		"no current":               "kelos-memory max=2MiB top=none",
		"no max":                   "kelos-memory current=1MiB top=none",
		"no top":                   "kelos-memory current=1MiB max=2MiB",
		"another unit":             "kelos-memory current=1MB max=2MiB top=none",
		"a signed count":           "kelos-memory current=-1MiB max=2MiB top=none",
		"an empty count":           "kelos-memory current=MiB max=2MiB top=none",
		"an unknown key":           full + " swap=0MiB",
		"a repeated key":           full + " current=1MiB",
		"a field without value":    full + " anon",
		"two spaces":               "kelos-memory current=1MiB  max=2MiB top=none",
		"a bad counter":            full + " anon=x",
		"a process without name":   "kelos-memory current=1MiB max=2MiB top=1//1MiB",
		"a process with 4 parts":   "kelos-memory current=1MiB max=2MiB top=1/a/b/1MiB",
		"a process without pid":    "kelos-memory current=1MiB max=2MiB top=/a/1MiB",
		"a process's bad size":     "kelos-memory current=1MiB max=2MiB top=1/a/1",
		"an empty process list":    "kelos-memory current=1MiB max=2MiB top=",
		"a count past the contract": "kelos-memory current=" + strconv.FormatInt(maxMemoryBytes/mib+1, 10) +
			"MiB max=2MiB top=none",
		"no space after the prefix": "kelos-memorycurrent=1MiB max=2MiB top=none",
		"a max in another unit":     "kelos-memory current=1MiB max=2GiB top=none",
		"a max without digits":      "kelos-memory current=1MiB max=xMiB top=none",
		"a pid past the contract": "kelos-memory current=1MiB max=2MiB top=" +
			strconv.FormatInt(maxMemoryBytes+1, 10) + "/a/1MiB",
	}
	for name, line := range lines {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			events := run(t, line)
			if len(events) != 1 || events[0].Raw == nil || events[0].Raw.Reason != contract.RawText || events[0].Raw.Text != line {
				t.Errorf("events = %+v, want the line raw text", events)
			}
		})
	}
}

func TestMemorySampleAtTheContractsLargestCount(t *testing.T) {
	t.Parallel()
	n := int64(maxMemoryBytes / mib)
	events := run(t, "kelos-memory current="+strconv.FormatInt(n, 10)+"MiB max=unlimited top=none")
	if got := events[0].Lifecycle.Memory.CurrentBytes; got != n*mib {
		t.Errorf("current = %d, want %d", got, n*mib)
	}
}

// memoryTopOf lists n processes, pids 1 to n.
func memoryTopOf(n int) string {
	entries := make([]string, n)
	for i := range entries {
		entries[i] = strconv.Itoa(i+1) + "/p/1MiB"
	}
	return strings.Join(entries, ",")
}

func TestMemorySampleAtTheProcessBoundIsWhole(t *testing.T) {
	t.Parallel()
	ev := run(t, "kelos-memory current=1MiB max=2MiB top="+memoryTopOf(contract.MaxMemoryProcesses))[0]
	if top := ev.Lifecycle.Memory.Top; len(top) != contract.MaxMemoryProcesses {
		t.Errorf("%d processes, want %d", len(top), contract.MaxMemoryProcesses)
	}
	if ev.Truncated != nil {
		t.Errorf("truncated = %v, want nil", ev.Truncated)
	}
}

func TestMemorySampleIsBounded(t *testing.T) {
	t.Parallel()
	events := run(t, "kelos-memory current=1MiB max=2MiB top="+memoryTopOf(contract.MaxMemoryProcesses+1))
	ev := events[0]
	top := ev.Lifecycle.Memory.Top
	if len(top) != contract.MaxMemoryProcesses || top[len(top)-1].PID != int64(contract.MaxMemoryProcesses) {
		t.Errorf("%d processes, last %+v; want the first %d", len(top), top[len(top)-1], contract.MaxMemoryProcesses)
	}
	if len(ev.Truncated) != 1 || ev.Truncated[0] != memoryTruncated {
		t.Errorf("truncated = %v, want [memory]", ev.Truncated)
	}

	long := strings.Repeat("n", contract.MaxLabelBytes+1)
	named := run(t, "kelos-memory current=1MiB max=2MiB top=1/"+long+"/1MiB")[0]
	if name := named.Lifecycle.Memory.Top[0].Name; name != long[:contract.MaxLabelBytes] || named.Truncated[0] != memoryTruncated {
		t.Errorf("a long name is %d bytes, truncated %v", len(name), named.Truncated)
	}
}

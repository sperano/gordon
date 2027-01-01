package adapter

import (
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/podlog/contract"
)

// The kelos-memory line of the agent image's memory sampler (hollingsworth
// docker/kelos-agent/memory_sampler.py):
//
//	kelos-memory current=1082MiB max=8192MiB anon=389MiB file=690MiB shmem=0MiB top=79/claude/264MiB,80/python3/12MiB
//
// current, max and top are always written; anon, file and shmem only when
// the cgroup's memory.stat had them. max is "unlimited" without a limit and
// top "none" when no process was read.
const (
	memoryPrefix     = "kelos-memory "
	memoryUnit       = "MiB"
	memoryUnlimited  = "unlimited"
	memoryNoProcess  = "none"
	memoryFieldSep   = " "
	memoryValueSep   = "="
	memoryProcessSep = ","
	memoryPartSep    = "/"
	// memoryProcessParts is pid, name and RSS.
	memoryProcessParts = 3
	// memoryTruncated names the payload field cut to its limit.
	memoryTruncated = "memory"
	bytesPerMiB     = 1 << 20
	// maxMemoryBytes is the largest byte count the contract's Count holds
	// (JSON's safe integer).
	maxMemoryBytes = 1<<53 - 1
)

// Keys of a memory sample's fields.
const (
	memoryCurrent = "current"
	memoryMax     = "max"
	memoryAnon    = "anon"
	memoryFile    = "file"
	memoryShmem   = "shmem"
	memoryTop     = "top"
)

// memorySample adds the memory_sample event of a kelos-memory line and
// reports whether text was one. A line that does not read as a sample in
// every field (the sampler's "off" notice among them) is left to the raw
// fallback.
func memorySample(text string, out *Emitter) bool {
	rest, ok := strings.CutPrefix(text, memoryPrefix)
	if !ok {
		return false
	}
	fields, ok := memoryFields(rest)
	if !ok {
		return false
	}
	var cut Truncation
	memory, ok := readMemory(fields, &cut)
	if !ok {
		return false
	}
	ev := lifecycle(contract.LifecycleMemorySample)
	ev.Lifecycle.Memory = memory
	ev.Truncated = cut.Fields()
	out.Emit(ev)
	return true
}

// memoryFields splits "key=value" fields, each key known and given once.
func memoryFields(text string) (map[string]string, bool) {
	fields := map[string]string{}
	for field := range strings.SplitSeq(text, memoryFieldSep) {
		key, value, ok := strings.Cut(field, memoryValueSep)
		if !ok || !knownMemoryKey(key) {
			return nil, false
		}
		if _, seen := fields[key]; seen {
			return nil, false
		}
		fields[key] = value
	}
	return fields, true
}

func knownMemoryKey(key string) bool {
	switch key {
	case memoryCurrent, memoryMax, memoryAnon, memoryFile, memoryShmem, memoryTop:
		return true
	}
	return false
}

// readMemory reads the fields of a sample; current, max and top are
// required.
func readMemory(fields map[string]string, cut *Truncation) (*contract.Memory, bool) {
	current, ok := mebibytes(fields[memoryCurrent])
	if !ok {
		return nil, false
	}
	memory := &contract.Memory{CurrentBytes: current}
	limit, ok := fields[memoryMax]
	if !ok {
		return nil, false
	}
	if limit != memoryUnlimited {
		if memory.MaxBytes, ok = optionalMebibytes(limit); !ok {
			return nil, false
		}
	}
	counters := []struct {
		key string
		dst **int64
	}{
		{memoryAnon, &memory.AnonBytes}, {memoryFile, &memory.FileBytes}, {memoryShmem, &memory.ShmemBytes},
	}
	for _, c := range counters {
		if value, given := fields[c.key]; given {
			if *c.dst, ok = optionalMebibytes(value); !ok {
				return nil, false
			}
		}
	}
	top, given := fields[memoryTop]
	if !given {
		return nil, false
	}
	memory.Top, ok = memoryProcesses(top, cut)
	return memory, ok
}

// memoryProcesses reads "pid/name/size" entries, or "none" for no process.
func memoryProcesses(text string, cut *Truncation) ([]contract.MemoryProcess, bool) {
	processes := []contract.MemoryProcess{}
	if text == memoryNoProcess {
		return processes, true
	}
	for entry := range strings.SplitSeq(text, memoryProcessSep) {
		p, ok := memoryProcess(entry, cut)
		if !ok {
			return nil, false
		}
		if len(processes) == contract.MaxMemoryProcesses {
			cut.Mark(memoryTruncated)
			continue
		}
		processes = append(processes, p)
	}
	return processes, true
}

func memoryProcess(entry string, cut *Truncation) (contract.MemoryProcess, bool) {
	parts := strings.Split(entry, memoryPartSep)
	if len(parts) != memoryProcessParts || parts[1] == "" {
		return contract.MemoryProcess{}, false
	}
	pid, ok := decimal(parts[0])
	if !ok || pid > maxMemoryBytes {
		return contract.MemoryProcess{}, false
	}
	rss, ok := mebibytes(parts[2])
	if !ok {
		return contract.MemoryProcess{}, false
	}
	name := cut.Text(memoryTruncated, parts[1], contract.MaxLabelBytes)
	return contract.MemoryProcess{PID: pid, Name: name, RSSBytes: rss}, true
}

// mebibytes reads "<n>MiB" as bytes, refusing a count the contract cannot
// hold.
func mebibytes(text string) (int64, bool) {
	digits, ok := strings.CutSuffix(text, memoryUnit)
	if !ok {
		return 0, false
	}
	n, ok := decimal(digits)
	if !ok || n > maxMemoryBytes/bytesPerMiB {
		return 0, false
	}
	return n * bytesPerMiB, true
}

func optionalMebibytes(text string) (*int64, bool) {
	n, ok := mebibytes(text)
	if !ok {
		return nil, false
	}
	return &n, true
}

// decimal reads a non-negative decimal integer written with digits only.
func decimal(text string) (int64, bool) {
	if text == "" || strings.TrimLeft(text, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

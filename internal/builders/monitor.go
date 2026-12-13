package builders

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// ProbeTimeout bounds one probe: past it, the builder is unreachable.
const ProbeTimeout = 10 * time.Second

// Clock tells the time: the wall clock in the worker, a fake in tests.
type Clock interface {
	Now() time.Time
}

// Recorder keeps the latest probe of each builder: *store.Store.
type Recorder interface {
	RecordBuilderProbes(ctx context.Context, probes []store.BuilderProbe) ([]store.BuilderProbeChange, error)
}

// Monitor probes every builder at every round and records the results
// in the store, logging each change of state.
type Monitor struct {
	servers  map[string]string
	prober   Prober
	recorder Recorder
	clock    Clock
	log      *slog.Logger
	// timeout bounds each probe; ProbeTimeout but in tests.
	timeout time.Duration
}

// NewMonitor returns a monitor of servers (platform to address), probing
// with prober, stamping the results with clock and recording them with
// recorder.
func NewMonitor(servers map[string]string, prober Prober, recorder Recorder, clock Clock, log *slog.Logger) *Monitor {
	return &Monitor{servers: servers, prober: prober, recorder: recorder, clock: clock, log: log, timeout: ProbeTimeout}
}

// ProbeAll probes every builder in parallel, each under the probe timeout,
// and records the results once all are in. A round cut short by ctx
// records nothing: its errors say nothing about the builders. A failed
// record is logged: the next round records again.
func (m *Monitor) ProbeAll(ctx context.Context) {
	now := m.clock.Now()
	results := make([]store.BuilderProbe, 0, len(m.servers))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for platform, address := range m.servers {
		wg.Go(func() {
			p := m.probe(ctx, platform, address, now)
			mu.Lock()
			defer mu.Unlock()
			results = append(results, p)
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	changes, err := m.recorder.RecordBuilderProbes(ctx, results)
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn("recording the builder probes failed", "err", err)
		}
		return
	}
	for _, c := range changes {
		m.logChange(c)
	}
}

func (m *Monitor) probe(ctx context.Context, platform, address string, now time.Time) store.BuilderProbe {
	probeCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	workers, err := m.prober.Probe(probeCtx, address)
	p := store.BuilderProbe{Platform: platform, Address: address, State: string(Classify(err)), CheckedAt: now}
	if err != nil {
		p.Error = err.Error()
	} else {
		p.Workers = workers
	}
	return p
}

// logChange logs a builder's new state: never the certificate.
func (m *Monitor) logChange(c store.BuilderProbeChange) {
	p := c.Probe
	msg := "builder " + p.Platform + ": "
	if c.Previous != "" {
		msg += c.Previous + " -> "
	}
	msg += p.State
	attrs := []any{"platform", p.Platform, "address", p.Address, "state", p.State, "workers", p.Workers}
	if p.Error != "" {
		msg += ": " + p.Error
		attrs = append(attrs, "err", p.Error)
	}
	level := slog.LevelInfo
	if p.State != string(Healthy) {
		level = slog.LevelWarn
	}
	m.log.Log(context.Background(), level, msg, attrs...)
}

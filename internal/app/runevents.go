package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/podlog/kube"
	podstream "github.com/sperano/gordon/internal/podlog/stream"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/runstream"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// runEvents is the run event follower and the hub it reads the pods
// through, both nil when the run events are off. The hub reads the
// Kelos namespace's Tasks, Jobs, pods and logs from Kelos's API server,
// with the worker's credentials, and follows at most one run per
// follower. Through tasks it also lists fonderie's build Tasks, whose
// output is followed as a run's is.
func runEvents(cfg config.Worker, s *store.Store, tasks runstream.TaskLister, m *metrics.Metrics,
	log *slog.Logger) (*runstream.Manager, *podstream.Hub, error) {
	c := cfg.RunEvents
	if !c.On {
		return nil, nil, nil
	}
	if cfg.Kelos == nil {
		return nil, nil, errors.New("run events: no Kelos API configuration")
	}
	k := cfg.Kelos
	clients, err := kube.NewClients(kube.RESTConfig(k.APIURL, k.TokenFile, k.CAFile))
	if err != nil {
		return nil, nil, fmt.Errorf("run events: %w", err)
	}
	src, err := kube.New(kube.Config{Cluster: cfg.RunEvents.Cluster, Namespaces: []string{route.KelosNamespace}},
		clients)
	if err != nil {
		return nil, nil, fmt.Errorf("run events: %w", err)
	}
	log = log.With("pass", "run-events")
	hub, err := podstream.New(podstream.Config{Source: src, Logger: log, MaxRuns: c.Followers})
	if err != nil {
		return nil, nil, fmt.Errorf("run events: %w", err)
	}
	pods := &runstream.Pods{Hub: hub, Cluster: cfg.RunEvents.Cluster, Namespace: route.KelosNamespace}
	return &runstream.Manager{Store: s,
		Follower: &runstream.Follower{Source: pods, Store: s, TTL: cfg.LeaseTTL, Caps: runstream.DefaultCaps},
		Owner:    cfg.ID, Max: c.Followers, RetryWait: runstream.DefaultRetryWait, Retention: c.Retention,
		Builds:  &runstream.Builds{Tasks: tasks, Store: s, Log: log},
		Metrics: m, Log: log}, hub, nil
}

// startRunEvents follows the runs' output in g, when it is on; once g
// ends it waits for the follows to give their leases up, then stops the
// hub.
func startRunEvents(g *group, cfg config.Worker, s *store.Store, tasks runstream.TaskLister, m *metrics.Metrics,
	log *slog.Logger) error {
	re, hub, err := runEvents(cfg, s, tasks, m, log)
	if err != nil || re == nil {
		return err
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, runstream.ClaimInterval, re.Tick)
		re.Wait()
		hub.Close()
		return nil
	})
	return nil
}

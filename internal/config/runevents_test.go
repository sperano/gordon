package config

import (
	"strings"
	"testing"
	"time"
)

func TestRunEventsOffByDefault(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := RunEvents{Followers: DefaultRunEventFollowers, Retention: DefaultRunEventRetention}
	if c.RunEvents != want {
		t.Fatalf("run events %+v, want %+v", c.RunEvents, want)
	}
}

func TestRunEventsLoad(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_RUN_EVENTS"] = "on"
	env["GORDON_RUN_EVENTS_CLUSTER"] = "hollingsworth"
	env["GORDON_RUN_EVENTS_FOLLOWERS"] = "3"
	env["GORDON_RUN_EVENTS_RETENTION"] = "240h"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	want := RunEvents{On: true, Cluster: "hollingsworth", Followers: 3, Retention: 240 * time.Hour}
	if c.RunEvents != want {
		t.Fatalf("run events %+v, want %+v", c.RunEvents, want)
	}
	if s := c.String(); !strings.Contains(s, `run_events=true run_event_followers=3 run_event_retention=240h0m0s`) {
		t.Fatalf("String() = %q", s)
	}
}

// TestRunEventsClusterLegacyName: the cluster's Lucarne-era name is read
// while the new one is unset, and the new one wins when both are.
func TestRunEventsClusterLegacyName(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"legacy only": {map[string]string{"GORDON_LUCARNE_CLUSTER": "old"}, "old"},
		"both":        {map[string]string{"GORDON_LUCARNE_CLUSTER": "old", "GORDON_RUN_EVENTS_CLUSTER": "new"}, "new"},
	} {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			env["GORDON_RUN_EVENTS"] = "on"
			for k, v := range c.env {
				env[k] = v
			}
			cfg, err := LoadWorker(envOf(env))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RunEvents.Cluster != c.want || len(cfg.Deprecated) != 0 {
				t.Fatalf("cluster %q, deprecated %v: want %q, none", cfg.RunEvents.Cluster, cfg.Deprecated, c.want)
			}
		})
	}
}

func TestRunEventsOff(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_RUN_EVENTS"] = "off"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.RunEvents.On {
		t.Fatal("GORDON_RUN_EVENTS=off turned the run events on")
	}
	if s := c.String(); !strings.Contains(s, `run_events=false `) {
		t.Fatalf("String() = %q", s)
	}
}

func TestRunEventsRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no cluster": {map[string]string{"GORDON_RUN_EVENTS": "on"},
			"GORDON_RUN_EVENTS=on needs GORDON_RUN_EVENTS_CLUSTER (the run keys' cluster)"},
		"bad switch":        {map[string]string{"GORDON_RUN_EVENTS": "yes"}, `GORDON_RUN_EVENTS="yes": want "off" or "on"`},
		"no followers":      {map[string]string{"GORDON_RUN_EVENTS_FOLLOWERS": "0"}, `GORDON_RUN_EVENTS_FOLLOWERS="0": want an integer >= 1`},
		"no retention":      {map[string]string{"GORDON_RUN_EVENTS_RETENTION": "0s"}, `GORDON_RUN_EVENTS_RETENTION="0s": want a positive duration such as 30s`},
		"garbled retention": {map[string]string{"GORDON_RUN_EVENTS_RETENTION": "month"}, `GORDON_RUN_EVENTS_RETENTION="month": want a positive duration such as 30s`},
	} {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			for k, v := range c.env {
				env[k] = v
			}
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, c.want)
			}
		})
	}
}

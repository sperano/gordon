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
	env["GORDON_LUCARNE_API_URL"] = "http://lucarne.lucarne.svc:8080/"
	env["GORDON_LUCARNE_CLUSTER"] = "hollingsworth"
	env["GORDON_RUN_EVENTS_FOLLOWERS"] = "3"
	env["GORDON_RUN_EVENTS_RETENTION"] = "240h"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	want := RunEvents{LucarneAPIURL: "http://lucarne.lucarne.svc:8080", Followers: 3, Retention: 240 * time.Hour}
	if c.RunEvents != want {
		t.Fatalf("run events %+v, want %+v", c.RunEvents, want)
	}
	if s := c.String(); !strings.Contains(s,
		`run_events="http://lucarne.lucarne.svc:8080" run_event_followers=3 run_event_retention=240h0m0s`) {
		t.Fatalf("String() = %q", s)
	}
}

func TestRunEventsRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no cluster": {map[string]string{"GORDON_LUCARNE_API_URL": "http://lucarne:8080"},
			"GORDON_LUCARNE_API_URL needs GORDON_LUCARNE_CLUSTER (the run keys' cluster)"},
		"bad url":           {map[string]string{"GORDON_LUCARNE_API_URL": "lucarne"}, `GORDON_LUCARNE_API_URL="lucarne": want an http or https URL with a host`},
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

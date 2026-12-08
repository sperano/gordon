package graph_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
)

// TestSendMessageFanOut pins the fan-out mutation: on a task of a
// project with two ask Sessions it stores one fan-out command (the
// worker makes one ask per Session); on any other project, or no task,
// it is refused and stores nothing.
func TestSendMessageFanOut(t *testing.T) {
	s := commandStore()
	r := &graph.Resolver{Store: s, FanOutProjects: []string{"gordon"}}
	got, err := r.Mutation().SendMessage(context.Background(), 1, "k", graph.MessageModeFanOut, "which way?")
	if err != nil || got.Command != string(event.CommandFanOut) {
		t.Fatalf("SendMessage(FAN_OUT) = %+v, %v", got, err)
	}
	want := []event.Command{{Key: "web-k", Task: 1001, Name: event.CommandFanOut, Text: "which way?"}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
	for name, c := range map[string]struct {
		fanOut []string
		id     graph.ID
		want   error
	}{
		"one session": {nil, 1, graph.ErrFanOutOff},
		"no task":     {[]string{"gordon"}, 99, graph.ErrNoTask},
	} {
		s := commandStore()
		r := &graph.Resolver{Store: s, FanOutProjects: c.fanOut}
		_, err := r.Mutation().SendMessage(context.Background(), c.id, "k", graph.MessageModeFanOut, "x")
		if !errors.Is(err, c.want) || len(s.Commands) != 0 {
			t.Errorf("%s: %v, stored %+v; want %v and nothing", name, err, s.Commands, c.want)
		}
	}
}

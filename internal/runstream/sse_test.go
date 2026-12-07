package runstream

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestFrames(t *testing.T) {
	in := ": keepalive\n\n" +
		"event: transcript\r\nid: e:1\r\ndata: {\"a\":\r\ndata:1}\r\n\r\n" +
		"\n\n" +
		"event: live\nretry: 10\nunknown\n\n" +
		"data: only\n\n" +
		"event: cut\ndata: x"
	lines := 0
	f := newFrames(strings.NewReader(in), func() { lines++ })
	var got []frame
	for {
		fr, err := f.next()
		if errors.Is(err, errStreamEnded) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, fr)
	}
	want := []frame{{Event: "transcript", ID: "e:1", Data: "{\"a\":\n1}"}, {Event: "live"}, {Data: "only"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("frames = %+v, want %+v", got, want)
	}
	if lines != 17 {
		t.Fatalf("seen %d lines, want 17", lines)
	}
}

func TestFramesRefuseAnOversizedLine(t *testing.T) {
	f := newFrames(strings.NewReader("data: "+strings.Repeat("x", maxFrameBytes)+"\n\n"), func() {})
	if _, err := f.next(); err == nil || errors.Is(err, errStreamEnded) {
		t.Fatalf("next of an oversized line = %v, want the scanner's error", err)
	}
}

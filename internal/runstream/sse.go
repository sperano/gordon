package runstream

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// maxFrameBytes bounds one server-sent event line: Lucarne's events are
// bounded by its payload limits (64 KiB texts, 32 KiB tool outputs, 64
// KiB diffs, before and after), far below it.
const maxFrameBytes = 4 << 20

// frame is one server-sent event: its event name, id and data (its data
// lines joined by newlines).
type frame struct {
	Event, ID, Data string
}

// errStreamEnded is a stream that closed without Lucarne's end event.
var errStreamEnded = errors.New("lucarne: stream ended without its end event")

// frames reads server-sent events (the HTML standard's format) from r.
type frames struct {
	s *bufio.Scanner
	// seen is called on every line read, comments (keepalives) included.
	seen func()
}

func newFrames(r io.Reader, seen func()) *frames {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxFrameBytes)
	return &frames{s: s, seen: seen}
}

// next returns the next frame with data or a name; errStreamEnded once
// the stream closed, or the read's error.
func (f *frames) next() (frame, error) {
	var fr frame
	var data []string
	for f.s.Scan() {
		f.seen()
		line := strings.TrimSuffix(f.s.Text(), "\r")
		if line == "" {
			if len(data) > 0 || fr.Event != "" {
				fr.Data = strings.Join(data, "\n")
				return fr, nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch name {
		case "event":
			fr.Event = value
		case "id":
			fr.ID = value
		case "data":
			data = append(data, value)
		}
	}
	if err := f.s.Err(); err != nil {
		return frame{}, err
	}
	return frame{}, errStreamEnded
}

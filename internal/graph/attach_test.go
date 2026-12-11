package graph_test

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// attachStore has task 1 (Vikunja 101), and uploads 41, 42 and 43.
func attachStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}, Uploads: []int64{41, 42, 43}}
}

const attachFields = `{ id vikunjaId fileName contentType size createdAt author url missing }`

func TestAttachUploadsCopiesThemInOrder(t *testing.T) {
	s := attachStore()
	wantData(t, run(t, s, `mutation { attachUploads(id: "1", uploads: ["42", "41"]) `+attachFields+` }`),
		`{"attachUploads":[
		{"id":"942","vikunjaId":null,"fileName":"upload-42.png","contentType":"image/png","size":3,
		"createdAt":"2026-12-10T09:00:00Z","author":"owner","url":"/api/attachments/942","missing":null},
		{"id":"941","vikunjaId":null,"fileName":"upload-41.png","contentType":"image/png","size":3,
		"createdAt":"2026-12-10T09:00:00Z","author":"owner","url":"/api/attachments/941","missing":null}]}`)
	if want := map[int64]int64{41: 1, 42: 1}; !reflect.DeepEqual(s.Copied, want) {
		t.Fatalf("copied %v, want %v", s.Copied, want)
	}
	// Attached again, they are answered as they are, and the task lists
	// them once.
	wantData(t, run(t, s, `mutation { attachUploads(id: "1", uploads: ["41"]) { id } }`),
		`{"attachUploads":[{"id":"941"}]}`)
	wantData(t, run(t, s, `{ task(id: "1") { attachments { id vikunjaId } } }`),
		`{"task":{"attachments":[{"id":"942","vikunjaId":null},{"id":"941","vikunjaId":null}]}}`)
}

// TestAttachUploadsTakesTheMost: event.MaxNewTaskAttachments uploads
// are attached, all of them, in order.
func TestAttachUploadsTakesTheMost(t *testing.T) {
	s := attachStore()
	ids := make([]string, event.MaxNewTaskAttachments)
	answers := make([]string, event.MaxNewTaskAttachments)
	for i := range ids {
		id := int64(i + 1)
		s.Uploads = append(s.Uploads, id)
		ids[i] = strconv.Quote(strconv.FormatInt(id, 10))
		answers[i] = `{"id":"` + strconv.FormatInt(graphtest.UploadAttachmentID(id), 10) + `"}`
	}
	wantData(t, run(t, s, `mutation { attachUploads(id: "1", uploads: [`+strings.Join(ids, ",")+`]) { id } }`),
		`{"attachUploads":[`+strings.Join(answers, ",")+`]}`)
	if len(s.Attachments[1]) != event.MaxNewTaskAttachments {
		t.Fatalf("attachments %+v, want %d", s.Attachments[1], event.MaxNewTaskAttachments)
	}
}

func TestAttachUploadsRefusals(t *testing.T) {
	cases := map[string]struct {
		mutation string
		edit     func(*graphtest.Store)
		want     string
		// copies is whether CopyUploadsUnarchived is called at all.
		copies bool
	}{
		"no upload": {`attachUploads(id: "1", uploads: [])`, nil, graph.ErrBadUploads.Error(), false},
		"too many": {`attachUploads(id: "1", uploads: ["1","2","3","4","5","6","7","8","9","10","11"])`, nil,
			graph.ErrBadUploads.Error(), false},
		"twice":               {`attachUploads(id: "1", uploads: ["41", "41"])`, nil, graph.ErrBadUploads.Error(), false},
		"no task":             {`attachUploads(id: "9", uploads: ["41"])`, nil, graph.ErrNoTask.Error(), true},
		"archived":            {`attachUploads(id: "1", uploads: ["41"])`, func(s *graphtest.Store) { s.Views[0].Archived = true }, graph.ErrTaskArchived.Error(), true},
		"unknown":             {`attachUploads(id: "1", uploads: ["41", "44"])`, nil, graph.ErrNoUpload.Error(), true},
		"another task":        {`attachUploads(id: "1", uploads: ["41"])`, func(s *graphtest.Store) { s.Copied = map[int64]int64{41: 2} }, graph.ErrUploadElsewhere.Error(), true},
		"task gone meanwhile": {`attachUploads(id: "1", uploads: ["41"])`, func(s *graphtest.Store) { s.Fail = map[string]error{"CopyUploadsUnarchived": store.ErrUploadTask} }, graph.ErrNoTask.Error(), true},
		"store down": {`attachUploads(id: "1", uploads: ["41"])`, func(s *graphtest.Store) {
			s.Fail = map[string]error{"CopyUploadsUnarchived": errors.New("connection refused")}
		}, "connection refused", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := attachStore()
			if c.edit != nil {
				c.edit(s)
			}
			wantError(t, run(t, s, `mutation { `+c.mutation+` { id } }`), c.want, `null`)
			if got := s.Reads["CopyUploadsUnarchived"] > 0; got != c.copies {
				t.Fatalf("CopyUploadsUnarchived called %d times, want called %v", s.Reads["CopyUploadsUnarchived"], c.copies)
			}
			if len(s.Attachments[1]) != 0 {
				t.Fatalf("attachments %+v, want none", s.Attachments[1])
			}
		})
	}
}

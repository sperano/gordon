package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestImportedTask: the thread page reads the archive mark, the
// description and the attachments the import wrote, a stored one with
// its url and a missing one with why, and one copied from an upload
// with the upload's id.
func TestImportedTask(t *testing.T) {
	v := view(1, store.StatusDone, 0)
	v.Archived = true
	desc := "<p>imported</p>"
	v.Description = &desc
	s := &graphtest.Store{Views: []store.TaskView{v, view(2, store.StatusBacklog, 0)},
		Attachments: map[int64][]store.StoredAttachment{1: {
			{ID: 7, VikunjaID: 70, FileName: "a.png", ContentType: "image/png", Size: 3, Bytes: 3, CreatedAt: created, Author: "eric"},
			{ID: 8, VikunjaID: 80, FileName: "big.iso", Size: 1 << 30, CreatedAt: created, Missing: store.MissingTooLarge},
			{ID: 9, UploadID: 90, FileName: "pasted.png", ContentType: "image/png", Size: 4, Bytes: 4, CreatedAt: created,
				Author: "eric"},
		}}}
	wantData(t, run(t, s, `{ task(id: "1") { archived description attachments {
		id vikunjaId uploadId fileName contentType size author url missing } } }`), `{"task":{"archived":true,
		"description":"\u003cp\u003eimported\u003c/p\u003e","attachments":[
		{"id":"7","vikunjaId":70,"uploadId":null,"fileName":"a.png","contentType":"image/png","size":3,"author":"eric",
			"url":"/api/attachments/7","missing":null},
		{"id":"8","vikunjaId":80,"uploadId":null,"fileName":"big.iso","contentType":"","size":1073741824,"author":"",
			"url":null,"missing":"too_large"},
		{"id":"9","vikunjaId":null,"uploadId":"90","fileName":"pasted.png","contentType":"image/png","size":4,
			"author":"eric","url":"/api/attachments/9","missing":null}]}}`)
	wantData(t, run(t, s, `{ task(id: "2") { archived description attachments { id } } }`),
		`{"task":{"archived":false,"description":null,"attachments":[]}}`)
}

// TestTaskByVikunjaID resolves an old Vikunja id to its Gordon task, and
// a Gordon-only task's Gordon id (its task key) to it.
func TestTaskByVikunjaID(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), view(2, store.StatusDone, 0)}}
	wantData(t, run(t, s, `{ taskByVikunjaId(vikunjaId: 1002) { id vikunjaId archived } }`),
		`{"taskByVikunjaId":{"id":"2","vikunjaId":1002,"archived":false}}`)
	wantData(t, run(t, s, `{ taskByVikunjaId(vikunjaId: 5) { id } }`), `{"taskByVikunjaId":null}`)
	s.Views = append(s.Views, gordonOnlyView())
	wantData(t, run(t, s, `{ taskByVikunjaId(vikunjaId: 3) { id vikunjaId } }`),
		`{"taskByVikunjaId":{"id":"3","vikunjaId":null}}`)
}

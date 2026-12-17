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
			{ID: 7, FileName: "a.png", ContentType: "image/png", Size: 3, Bytes: 3, CreatedAt: created, Author: "eric"},
			{ID: 8, FileName: "big.iso", Size: 1 << 30, CreatedAt: created, Missing: store.MissingTooLarge},
			{ID: 9, UploadID: 90, FileName: "pasted.png", ContentType: "image/png", Size: 4, Bytes: 4, CreatedAt: created,
				Author: "eric"},
		}}}
	wantData(t, run(t, s, `{ task(id: "1") { archived description attachments {
		id uploadId fileName contentType size author url missing } } }`), `{"task":{"archived":true,
		"description":"\u003cp\u003eimported\u003c/p\u003e","attachments":[
		{"id":"7","uploadId":null,"fileName":"a.png","contentType":"image/png","size":3,"author":"eric",
			"url":"/api/attachments/7","missing":null},
		{"id":"8","uploadId":null,"fileName":"big.iso","contentType":"","size":1073741824,"author":"",
			"url":null,"missing":"too_large"},
		{"id":"9","uploadId":"90","fileName":"pasted.png","contentType":"image/png","size":4,
			"author":"eric","url":"/api/attachments/9","missing":null}]}}`)
	wantData(t, run(t, s, `{ task(id: "2") { archived description attachments { id } } }`),
		`{"task":{"archived":false,"description":null,"attachments":[]}}`)
}

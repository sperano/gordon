package lifecycle

import (
	"io"
	"net/http"
)

// fakeFile is a file attached in the fake Vikunja: its part's content
// type and content.
type fakeFile struct {
	contentType, content string
}

// attach is Vikunja's attachment upload: each file of the multipart
// field files becomes an attachment by Gordon, created at fakeNow;
// attachError attaches none and answers it as the file's error;
// attachNothing attaches none and answers no error.
func (f *fakeVikunja) attach(w http.ResponseWriter, r *http.Request, ids []int64) {
	t := f.task(w, ids[0])
	if t == nil {
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	answer := attachmentAnswer{}
	for _, fh := range r.MultipartForm.File[attachmentField] {
		if f.attachNothing {
			continue
		}
		if f.attachError != "" {
			answer.Errors = append(answer.Errors, struct {
				Message string `json:"message"`
			}{f.attachError})
			continue
		}
		file, err := fh.Open()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		content, _ := io.ReadAll(file)
		f.nextID++
		a := TaskAttachment{ID: f.nextID, File: AttachmentFile{Name: fh.Filename, Size: int64(len(content))},
			Created: fakeNow, CreatedBy: User{ID: 1, Username: gordon}}
		f.files[a.ID] = fakeFile{contentType: fh.Header.Get("Content-Type"), content: string(content)}
		t.Attachments = append(t.Attachments, a)
		answer.Success = append(answer.Success, a)
	}
	reply(w, answer)
}

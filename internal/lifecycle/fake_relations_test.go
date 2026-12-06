package lifecycle

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// addRelation is Vikunja's relation create: the relation on the task (the
// fake does not add the inverse on the other task), 409 when it exists.
func (f *fakeVikunja) addRelation(w http.ResponseWriter, r *http.Request, ids []int64) {
	var body struct {
		Other int64  `json:"other_task_id"`
		Kind  string `json:"relation_kind"`
	}
	json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // test server
	t := f.task(w, ids[0])
	if t == nil {
		return
	}
	if slices.ContainsFunc(t.RelatedTasks[body.Kind], func(o Related) bool { return o.ID == body.Other }) {
		http.Error(w, `{"code":4007}`, http.StatusConflict)
		return
	}
	if t.RelatedTasks == nil {
		t.RelatedTasks = map[string][]Related{}
	}
	t.RelatedTasks[body.Kind] = append(t.RelatedTasks[body.Kind], Related{ID: body.Other})
	reply(w, body)
}

// removeRelation is Vikunja's relation delete, 404 when it is gone.
func (f *fakeVikunja) removeRelation(w http.ResponseWriter, r *http.Request, ids []int64) {
	t := f.task(w, ids[0])
	if t == nil {
		return
	}
	kind := strings.Split(r.URL.Path, "/")[4]
	i := slices.IndexFunc(t.RelatedTasks[kind], func(o Related) bool { return o.ID == ids[1] })
	if i < 0 {
		http.Error(w, `{"code":4004}`, http.StatusNotFound)
		return
	}
	t.RelatedTasks[kind] = slices.Delete(t.RelatedTasks[kind], i, i+1)
	reply(w, map[string]string{})
}

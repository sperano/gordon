package event

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// TaskUpdateName is the event_name of a task update's body.
const TaskUpdateName = "task.updated"

// dataDigestBytes is how much of the data digest a task update's
// delivery key keeps: 16 bytes, 128 bits, ample against accidental
// collisions.
const dataDigestBytes = 16

// ErrMalformed marks a delivery whose body is not a payload Gordon can
// route (the legacy enricher's 400).
var ErrMalformed = errors.New("malformed delivery")

// ErrUnsupported marks a well-formed delivery of an event type Gordon does
// not subscribe to.
var ErrUnsupported = errors.New("unsupported event")

type taskUpdateBody struct {
	EventName string          `json:"event_name"`
	Data      json.RawMessage `json:"data"`
}

type taskUpdateData struct {
	Task *struct {
		ID          *int64 `json:"id"`
		ProjectID   int64  `json:"project_id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Done        bool   `json:"done"`
		Labels      []struct {
			Title string `json:"title"`
		} `json:"labels"`
		Assignees []struct {
			Username string `json:"username"`
		} `json:"assignees"`
		CreatedBy *struct {
			Username string `json:"username"`
		} `json:"created_by"`
	} `json:"task"`
	Doer *struct {
		Username string `json:"username"`
	} `json:"doer"`
	Gordon *Synthetic `json:"gordon"`
}

// ParseTaskUpdate parses the body of a task update: {"event_name":
// "task.updated", "data": {"task": {...}, "doer": {...}, "gordon":
// Synthetic}}, the body Vikunja's task.updated webhook had. Gordon's own
// (store.TaskUpdate) carries only the task's id and project and its
// Synthetic: no doer, so it starts no label-mode run (route's
// ownerBlocker). Any other event_name is ErrUnsupported before its data
// is checked.
//
// Its delivery key is the digest of its compacted data, so the same
// requeue is queued once; its request key names the task, which changes
// many times.
func ParseTaskUpdate(body []byte) (Event, error) {
	var raw taskUpdateBody
	if err := json.Unmarshal(body, &raw); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if raw.EventName != TaskUpdateName {
		return Event{}, fmt.Errorf("%w: task %q", ErrUnsupported, raw.EventName)
	}
	var data taskUpdateData
	if len(raw.Data) == 0 || json.Unmarshal(raw.Data, &data) != nil {
		return Event{}, fmt.Errorf("%w: data is not an object", ErrMalformed)
	}
	if data.Task == nil || data.Task.ID == nil || *data.Task.ID <= 0 {
		return Event{}, fmt.Errorf("%w: data.task.id missing or not positive", ErrMalformed)
	}
	if data.Gordon != nil && data.Gordon.Depth < 0 {
		// A negative depth would stay under route.MaxRequeueDepth for as
		// many hops, defeating the fan-out bound.
		return Event{}, fmt.Errorf("%w: data.gordon.depth is negative", ErrMalformed)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw.Data); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	sum := sha256.Sum256(compact.Bytes())
	task := updatedTask(data)
	ev := Event{
		Source: SourceTask, Kind: TaskUpdated,
		DeliveryKey: fmt.Sprintf("%s/updated/%d/%s", SourceTask, task.ID, hex.EncodeToString(sum[:dataDigestBytes])),
		RequestKey:  fmt.Sprintf("%s/%d", SourceTask, task.ID),
		OnTask:      &OnTask{Task: task, Synthetic: data.Gordon},
	}
	if data.Doer != nil {
		ev.Actor = data.Doer.Username
	}
	return ev, nil
}

// updatedTask is the task snapshot of a task update's data.
func updatedTask(data taskUpdateData) Task {
	t := data.Task
	task := Task{ID: *t.ID, ProjectID: t.ProjectID, Title: t.Title, Description: t.Description, Done: t.Done}
	if t.CreatedBy != nil {
		task.CreatedBy = t.CreatedBy.Username
	}
	for _, l := range t.Labels {
		task.Labels = append(task.Labels, l.Title)
	}
	for _, a := range t.Assignees {
		task.Assignees = append(task.Assignees, a.Username)
	}
	return task
}

package lifecycle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// fakeThread is an in-memory task thread (the store's transcript, read
// as transcript.Thread reads it): Vikunja comments seeded as the worker
// records their deliveries, and the entries the executor records, which
// a key records once.
type fakeThread struct {
	mu      sync.Mutex
	policy  profile.Policy
	entries []threadEntry
	nextID  int64
	// readErr fails every read; commentsErr the messages' reads only;
	// writeErr every record.
	readErr, commentsErr, writeErr error
	// reads counts the thread reads.
	reads int
}

type threadEntry struct {
	task int64
	rec  store.TranscriptRecord
}

func newThread(p profile.Policy) *fakeThread { return &fakeThread{policy: p, nextID: 5000} }

// comment seeds Vikunja comment id on task, by author, as the transcript
// recorded the comments Vikunja delivered: its kind by its author, an
// agent reply Gordon's user posted for an agent read as that agent's.
func (f *fakeThread) comment(task, id int64, author, body string) {
	kind := store.KindComment
	switch {
	case author != "" && author == f.policy.VikunjaOwner:
		kind = store.KindOwnerMessage
	case author != "" && author == f.policy.VikunjaServiceUser:
		kind = store.KindNotice
	}
	if agent, ok := notice.AgentReplyBy(author, f.policy.VikunjaServiceUser, body); ok {
		kind, author = store.KindAgentReply, agent
	}
	f.add(task, store.TranscriptEntry{TaskID: task, Source: store.SourceVikunja, Kind: kind, Author: author,
		Body: body, Key: fmt.Sprintf("vikunja/comment/%d", id)}, fakeNow)
}

// message seeds a message Gordon recorded itself (an agent's reply, the
// owner's message sent through it, a notice).
func (f *fakeThread) message(task int64, kind store.TranscriptKind, author, body string) int64 {
	return f.add(task, store.TranscriptEntry{Source: store.SourceGordon, Kind: kind, Author: author, Body: body}, fakeNow)
}

// notice seeds the notice a's post recorded on task, its text body, as
// Gordon records it (postNotice).
func (f *fakeThread) notice(task int64, a action.Action, body string) int64 {
	return f.add(task, store.TranscriptEntry{TaskID: task, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: f.policy.VikunjaServiceUser, Detail: a.Value, Key: a.Key, Body: body}, fakeNow)
}

func (f *fakeThread) add(task int64, e store.TranscriptEntry, at time.Time) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.entries = append(f.entries, threadEntry{task, store.TranscriptRecord{ID: f.nextID, At: at, Source: e.Source,
		Kind: e.Kind, Author: e.Author, Detail: e.Detail, Ref: e.Ref, Body: e.Body, Key: e.Key}})
	return f.nextID
}

func (f *fakeThread) TaskComments(_ context.Context, task int64) ([]event.TaskComment, error) {
	f.mu.Lock()
	f.reads++
	err := cmp.Or(f.readErr, f.commentsErr)
	var rs []store.TranscriptRecord
	for _, e := range f.entries {
		if e.task == task && slices.Contains(store.ThreadKinds, e.rec.Kind) {
			rs = append(rs, e.rec)
		}
	}
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return transcript.Comments(rs, f.policy.VikunjaServiceUser), nil
}

func (f *fakeThread) RecordKeyedEntry(_ context.Context, e store.TranscriptEntry) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	if ok, _ := f.TranscriptKeyRecorded(context.Background(), e.Key); ok {
		return nil
	}
	f.add(e.TaskID, e, fakeNow)
	return nil
}

func (f *fakeThread) TranscriptKeyRecorded(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return false, f.readErr
	}
	return slices.ContainsFunc(f.entries, func(e threadEntry) bool { return key != "" && e.rec.Key == key }), nil
}

// recorded are the entries the executor recorded on task (keyed: the
// seeded ones aside), oldest first.
func (f *fakeThread) recorded(task int64) []store.TranscriptRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []store.TranscriptRecord
	for _, e := range f.entries {
		if e.task == task && e.rec.Source == store.SourceGordon && e.rec.Key != "" {
			out = append(out, e.rec)
		}
	}
	return out
}

// bodies are the bodies of the entries recorded on task.
func (f *fakeThread) bodies(task int64) []string {
	var out []string
	for _, r := range f.recorded(task) {
		out = append(out, r.Body)
	}
	return out
}

// fakeSends is an in-memory ntfy_sends table.
type fakeSends struct {
	mu    sync.Mutex
	sends map[string][]store.NtfySend // by task and head
	// readErr fails the reads; reserveErr the reservations; outcomeErrs
	// fails that many outcome records.
	readErr, reserveErr error
	outcomeErrs         int
}

func newSends() *fakeSends { return &fakeSends{sends: map[string][]store.NtfySend{}} }

func sendKey(task int64, sha string) string { return fmt.Sprintf("%d@%s", task, sha) }

// errOutcome is an outcome record refused.
var errOutcome = errors.New("outcome refused")

func (f *fakeSends) NtfySends(_ context.Context, task int64, sha string) ([]store.NtfySend, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sends[sendKey(task, sha)]), f.readErr
}

func (f *fakeSends) ReserveNtfySend(_ context.Context, task int64, sha string, attempt int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reserveErr != nil {
		return f.reserveErr
	}
	k := sendKey(task, sha)
	f.sends[k] = append(f.sends[k], store.NtfySend{Attempt: attempt, Outcome: store.NtfyPending})
	return nil
}

func (f *fakeSends) SetNtfyOutcome(_ context.Context, task int64, sha string, attempt int, o store.NtfyOutcome) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.outcomeErrs > 0 {
		f.outcomeErrs--
		return errOutcome
	}
	k := sendKey(task, sha)
	for i, s := range f.sends[k] {
		if s.Attempt == attempt {
			f.sends[k][i].Outcome = o
			return nil
		}
	}
	return store.ErrNoNtfySend
}

// of are the sends of head sha on task.
func (f *fakeSends) of(task int64, sha string) []store.NtfySend {
	s, _ := f.NtfySends(context.Background(), task, sha)
	return s
}

// Comment is a message as these tests seed and read a thread: a Vikunja
// comment's id, or a recorded entry's.
type Comment struct {
	ID      int64
	Comment string
	Author  User
}

// seed adds Vikunja comments to task's thread.
func (f *fake) seed(task int64, cs ...Comment) {
	for _, c := range cs {
		f.thread.comment(task, c.ID, c.Author.Username, c.Comment)
	}
}

// posts are the messages on task's thread, seeded and recorded, oldest
// first.
func (f *fake) posts(task int64) []Comment {
	f.thread.mu.Lock()
	defer f.thread.mu.Unlock()
	var out []Comment
	for _, e := range f.thread.entries {
		if e.task == task {
			out = append(out, Comment{ID: e.rec.ID, Comment: e.rec.Body, Author: User{Username: e.rec.Author}})
		}
	}
	return out
}

package asklane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// fakeRuntime is a Session runtime's client stream: it replays journal
// on subscribe, answers a message and an interrupt with the events their
// functions return, then ends (io.EOF), or blocks until the stream's
// context ends when block is set.
type fakeRuntime struct {
	journal     []event
	onMessage   func(request) []event
	onInterrupt func(request) []event
	block       bool
	// subscribeHoldsHistoryEnd sends the journal without its
	// history.end, as a replay the wait runs out on.
	subscribeHoldsHistoryEnd bool

	ctx      context.Context
	out      bytes.Buffer
	requests []request
	closed   bool
}

func (f *fakeRuntime) emit(events ...event) {
	enc := json.NewEncoder(&f.out)
	for _, e := range events {
		if err := enc.Encode(e); err != nil {
			panic(err)
		}
	}
}

func (f *fakeRuntime) Write(p []byte) (int, error) {
	var r request
	if err := json.Unmarshal(p, &r); err != nil {
		return 0, err
	}
	f.requests = append(f.requests, r)
	switch {
	case r.Type == reqSubscribe:
		f.emit(f.journal...)
		if !f.subscribeHoldsHistoryEnd {
			f.emit(event{Type: evHistoryEnd})
		}
	case r.Type == reqMessage && f.onMessage != nil:
		f.emit(f.onMessage(r)...)
	case r.Type == reqInterrupt && f.onInterrupt != nil:
		f.emit(f.onInterrupt(r)...)
	}
	return len(p), nil
}

func (f *fakeRuntime) Read(p []byte) (int, error) {
	if f.out.Len() > 0 {
		return f.out.Read(p)
	}
	if f.block {
		<-f.ctx.Done()
		return 0, f.ctx.Err()
	}
	return 0, io.EOF
}

func (f *fakeRuntime) Close() error {
	f.closed = true
	return nil
}

// fakeKelos serves one Session and records the resume writes.
type fakeKelos struct {
	session  kelos.Session
	getErr   error
	patchErr error
	resumes  []string
	acks     int
}

func (f *fakeKelos) GetSession(context.Context, string) (kelos.Session, error) {
	return f.session, f.getErr
}

func (f *fakeKelos) RequestResume(_ context.Context, _ kelos.Session, value string) error {
	f.resumes = append(f.resumes, value)
	return f.patchErr
}

func (f *fakeKelos) AcknowledgeResume(context.Context, kelos.Session) error {
	f.acks++
	return f.patchErr
}

// fakeStore records replies by key and the locks taken, and whether
// each lock's wait was bounded; lockErr fails the lock before fn runs,
// and lockWaits holds it until the wait runs out, like a lock held
// elsewhere.
type fakeStore struct {
	recorded      map[string]bool
	chatRecorded  map[string]bool
	entries       []store.TranscriptEntry
	chatEntries   []store.GlobalChatEntry
	locks         []string
	lockDeadlines []bool
	recordErr     error
	keyErr        error
	lockErr       error
	lockWaits     bool
	// gordonIDs are the tasks' Gordon ids by Vikunja id (a task left out
	// has no row); rowErr fails their read.
	gordonIDs map[int64]int64
	rowErr    error
	// notices are the keyed entries recorded besides replies, in order;
	// noticeErr fails their writes and lastErr their reads.
	notices   []store.TranscriptEntry
	noticeErr error
	lastErr   error
}

func (f *fakeStore) RecordKeyedEntry(_ context.Context, e store.TranscriptEntry) error {
	if f.noticeErr != nil {
		return f.noticeErr
	}
	for _, n := range f.notices {
		if n.Key == e.Key {
			return nil
		}
	}
	f.notices = append(f.notices, e)
	return nil
}

func (f *fakeStore) LastKeyedEntry(_ context.Context, task int64, prefix string) (store.TranscriptEntry, error) {
	if f.lastErr != nil {
		return store.TranscriptEntry{}, f.lastErr
	}
	for i := len(f.notices) - 1; i >= 0; i-- {
		if n := f.notices[i]; n.TaskID == task && strings.HasPrefix(n.Key, prefix) {
			return store.TranscriptEntry{TaskID: task, Key: n.Key, Body: n.Body}, nil
		}
	}
	return store.TranscriptEntry{}, nil
}

func (f *fakeStore) TaskByKey(_ context.Context, vikunjaID int64) (int64, store.TaskRow, error) {
	if f.rowErr != nil {
		return 0, store.TaskRow{}, f.rowErr
	}
	id, ok := f.gordonIDs[vikunjaID]
	if !ok {
		return 0, store.TaskRow{}, pgx.ErrNoRows
	}
	return id, store.TaskRow{VikunjaID: vikunjaID}, nil
}

func (f *fakeStore) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	f.locks = append(f.locks, target)
	_, bounded := ctx.Deadline()
	f.lockDeadlines = append(f.lockDeadlines, bounded)
	if f.lockErr != nil {
		return f.lockErr
	}
	if f.lockWaits {
		<-ctx.Done()
		return ctx.Err()
	}
	return fn(ctx)
}

func (f *fakeStore) RecordAskReply(_ context.Context, e store.TranscriptEntry) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	if f.recorded == nil {
		f.recorded = map[string]bool{}
	}
	if !f.recorded[e.Key] {
		f.recorded[e.Key] = true
		f.entries = append(f.entries, e)
	}
	return nil
}

func (f *fakeStore) TranscriptKeyRecorded(_ context.Context, key string) (bool, error) {
	return f.recorded[key], f.keyErr
}

func (f *fakeStore) RecordGlobalChatEntry(_ context.Context, e store.GlobalChatEntry) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	if f.chatRecorded == nil {
		f.chatRecorded = map[string]bool{}
	}
	if !f.chatRecorded[e.Key] {
		f.chatRecorded[e.Key] = true
		f.chatEntries = append(f.chatEntries, e)
	}
	return nil
}

func (f *fakeStore) GlobalChatKeyRecorded(_ context.Context, key string) (bool, error) {
	return f.chatRecorded[key], f.keyErr
}

var errDown = errors.New("down")

// at is a fixed runtime time.
var at = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

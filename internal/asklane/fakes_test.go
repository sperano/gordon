package asklane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	gevent "github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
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
	entries       []store.TranscriptEntry
	locks         []string
	lockDeadlines []bool
	recordErr     error
	keyErr        error
	lockErr       error
	lockWaits     bool
	// onLock runs when the lock is taken, before fn: what changed while
	// the ask waited for it.
	onLock func()
	// rows are the Gordon ids of the tasks with a row; rowErr fails
	// their read.
	rows   map[int64]bool
	rowErr error
	// modes are the tasks' modes by Gordon id (do when left out).
	modes map[int64]store.TaskMode
	// statuses are the status changes written, in order: ChangeTaskStatus's
	// and those a reply recorded with it; statusErr fails ChangeTaskStatus.
	statuses  []route.StatusChange
	statusErr error
	// answers are what each recorded reply did to its task, in order.
	answers []store.AskAnswer
	// global is the global chat task's Gordon id (none when
	// its id is 0); globalErr fails its read.
	global    int64
	globalErr error
	// notices are the keyed entries recorded besides replies, in order;
	// noticeErr fails their writes and lastErr their reads.
	notices   []store.TranscriptEntry
	noticeErr error
	lastErr   error
	// drafts are the draft writes, in order; the first write of each body
	// of draftFail fails with errDown, and takes it off draftFail.
	// draftDown fails every draft write with errDown; draftTries are
	// the bodies of the draft writes tried, failed or not, in order.
	// draftCtxs are the contexts of the draft writes, in order.
	drafts     []store.AskDraft
	draftFail  []string
	draftDown  bool
	draftTries []string
	draftCtxs  []context.Context
	// plan is the planning requests' state (PlanStore).
	plan fakePlanning
	// delivered are the deliveries marked, in order; deliverErr fails
	// every mark.
	delivered  []store.AskDelivery
	deliverErr error
}

func (f *fakeStore) MarkAskDelivered(_ context.Context, d store.AskDelivery) error {
	if f.deliverErr != nil {
		return f.deliverErr
	}
	f.delivered = append(f.delivered, d)
	return nil
}

func (f *fakeStore) SaveAskDraft(ctx context.Context, d store.AskDraft) error {
	f.draftCtxs = append(f.draftCtxs, ctx)
	f.draftTries = append(f.draftTries, d.Body)
	if i := slices.Index(f.draftFail, d.Body); f.draftDown || i >= 0 {
		if i >= 0 {
			f.draftFail = slices.Delete(f.draftFail, i, i+1)
		}
		return errDown
	}
	f.drafts = append(f.drafts, d)
	return nil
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

func (f *fakeStore) TaskByID(_ context.Context, id int64) (store.TaskRow, error) {
	if f.rowErr != nil {
		return store.TaskRow{}, f.rowErr
	}
	if !f.rows[id] {
		return store.TaskRow{}, store.ErrNoTask
	}
	return store.TaskRow{ID: id, Mode: f.modes[id]}, nil
}

func (f *fakeStore) ChangeTaskStatus(_ context.Context, c route.StatusChange) error {
	if f.statusErr != nil {
		return f.statusErr
	}
	f.statuses = append(f.statuses, c)
	return nil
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
	if f.onLock != nil {
		f.onLock()
	}
	return fn(ctx)
}

func (f *fakeStore) RecordAskReply(_ context.Context, e store.TranscriptEntry, then *store.AskAnswer) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	if f.recorded == nil {
		f.recorded = map[string]bool{}
	}
	if !f.recorded[e.Key] {
		f.recorded[e.Key] = true
		f.entries = append(f.entries, e)
		if then != nil {
			f.answers = append(f.answers, *then)
		}
		if then != nil && then.Change != nil {
			f.statuses = append(f.statuses, *then.Change)
		}
	}
	return nil
}

func (f *fakeStore) TranscriptKeyRecorded(_ context.Context, key string) (bool, error) {
	return f.recorded[key], f.keyErr
}

func (f *fakeStore) GlobalChatTask(context.Context) (int64, error) {
	switch {
	case f.globalErr != nil:
		return 0, f.globalErr
	case f.global == 0:
		return 0, store.ErrNoGlobalChat
	}
	return f.global, nil
}

var errDown = errors.New("down")

// at is a fixed runtime time.
var at = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// fakePlanning is the fake store's planning of one task: its request,
// whether it is pending (postable), the requests marked planning, and
// the plan replies recorded.
type fakePlanning struct {
	pending     map[string]bool
	postableErr error
	marked      []string
	replies     []fakePlanReply
	// handOffs are the plan-run commands HandPlanToRun was called with,
	// in order, and handed the requests it handed off; handErr fails it.
	// A request is handed while pending and never marked planning (or
	// handed already), as the store hands it.
	handOffs []gevent.Command
	handed   map[string]bool
	handErr  error
	// runActive are the tasks whose plan run is pending (PlanRunActive);
	// activeErr fails its read.
	runActive map[int64]bool
	activeErr error
}

func (f *fakeStore) HandPlanToRun(_ context.Context, c gevent.Command) (bool, error) {
	if f.plan.handErr != nil {
		return false, f.plan.handErr
	}
	f.plan.handOffs = append(f.plan.handOffs, c)
	r := c.PlanRequest
	if !f.plan.pending[r] || slices.Contains(f.plan.marked, r) && !f.plan.handed[r] {
		return false, nil
	}
	if f.plan.handed == nil {
		f.plan.handed = map[string]bool{}
	}
	f.plan.handed[r] = true
	return true, nil
}

func (f *fakeStore) PlanRunActive(_ context.Context, task int64) (bool, error) {
	return f.plan.runActive[task], f.plan.activeErr
}

// fakePlanReply is one RecordPlanReply call.
type fakePlanReply struct {
	entry     store.TranscriptEntry
	request   string
	completed bool
}

func (f *fakeStore) PlanningPostable(_ context.Context, _ int64, request string) (bool, error) {
	if f.plan.postableErr != nil {
		return false, f.plan.postableErr
	}
	return f.plan.pending[request] && !f.plan.handed[request], nil
}

func (f *fakeStore) MarkPlanning(_ context.Context, _ int64, request string) error {
	f.plan.marked = append(f.plan.marked, request)
	return nil
}

func (f *fakeStore) RecordPlanReply(_ context.Context, e store.TranscriptEntry, request string, completed bool) error {
	if f.recorded == nil {
		f.recorded = map[string]bool{}
	}
	f.recorded[e.Key] = true
	f.plan.replies = append(f.plan.replies, fakePlanReply{entry: e, request: request, completed: completed})
	return nil
}

// Package graphtest is an in-memory graph.Store for tests of the
// resolvers and the web API. It answers the way internal/store does:
// ErrNoTask for an unknown task, the same orders and limits.
package graphtest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Store holds tasks, relations, runs, pull requests, transcript
// entries, run streams with their events and the web commands stored.
// Err, when set, fails every call; Fail, one method's. Its methods are safe for
// concurrent use; set the fields before sharing it, or under Lock.
type Store struct {
	sync.Mutex
	Views     []store.TaskView
	Relations []store.TaskRelation // by Gordon ids
	Runs      map[int64][]store.RunView
	PRs       []store.PRLink
	Entries   map[int64][]store.TranscriptRecord // by Gordon id
	Streams   map[int64][]store.RunStreamView    // by task id, oldest first
	// Drafts are the ask drafts by task id, in any order: AskDrafts sorts
	// them by key, bytewise, as the store does.
	Drafts map[int64][]store.AskDraft
	// Builds are the image builds, in any order; Builders the builders'
	// probes, by platform.
	Builds   []store.ImageBuild
	Builders []store.BuilderProbe
	// BuildNodes are the nodes the build Tasks ran on, by Task name.
	BuildNodes map[string]string
	// BuildStreams are the build Tasks' streams, by Task name.
	BuildStreams map[string]store.RunStreamView
	Events       map[string][]store.StoredRunEvent // by Task UID, in stream order
	Usage        map[string][]store.AttemptUsage   // by Task UID, by attempt
	Slots        map[string]store.SlotUse          // by project
	PRFiles      map[int64][]string                // open PRs' files, by task id
	// Settings are the projects' settings, by project.
	Settings map[string]store.ProjectSettings
	// GlobalSettingsRow is the global settings' row; nil is the row the
	// migration seeds (auto merge on, never edited).
	GlobalSettingsRow *store.GlobalSettings
	// TagColors are the owner's tags' colors, by name (SetTaskTags).
	TagColors map[string]string
	// Global is the global chat Session's row.
	Global store.GlobalSession
	// SettingsNow is the UpdatedAt an edit of a project's settings gets.
	SettingsNow time.Time
	// Asks are the ask lanes' activity, by "<project>/<session>".
	Asks map[string]store.AskActivity
	// Subtasks are the agent subtasks of each parent, by Gordon id.
	Subtasks map[int64]route.AgentSubtasks
	// Plans are the tasks' plans, by Gordon id.
	Plans map[int64]store.TaskPlan
	// Attachments are the imported attachments, by Gordon task id;
	// Content their content, by attachment id.
	Attachments map[int64][]store.StoredAttachment
	Content     map[int64][]byte
	// Uploads are the ids of the stored uploads; Copied the Gordon task
	// each upload CopyUploadsUnarchived copied was copied into.
	Uploads []int64
	Copied  map[int64]int64
	// Commands are the web commands stored, in order (duplicates once).
	Commands []event.Command
	// CommandTokens are the API token ids Commands were sent with, in
	// the same order (0: none).
	CommandTokens []int64
	// Tokens are the API tokens, in minting order (ids from 1).
	Tokens []Token
	// Now is the time the token methods write and check expiry against.
	Now time.Time
	// Statuses are the stored commands' rows, by delivery key.
	Statuses map[string]store.CommandStatus
	// Created are the Gordon ids of the tasks made, by create key.
	Created map[string]int64
	Err     error
	// Fail, by method name, fails that method's reads only.
	Fail map[string]error
	// Activity is the accounts' activity AccountActivitySince answers,
	// whatever its since; ActivitySince records the last since asked.
	Activity      []store.AccountActivity
	ActivitySince time.Time
	// RateLimits are the readings GitHubRateLimits answers.
	RateLimits []store.GitHubRateLimit
	// Marks are the projects' marks, by project (none without an entry);
	// Markers records who set each mark, in order.
	Marks   map[string]store.ProjectMark
	Markers []string
	// Notes are the owner's notifications, in any order; Now is
	// the read time MarkNotificationsRead writes.
	Notes []store.Notification
	// PushSubs are the push subscriptions, in the order stored.
	PushSubs []store.PushSubscription
	// PageViews are the page views counted, in order.
	PageViews []PageView
	// UnreadChatList is what UnreadChats answers, in order; ChatReads
	// are the read marks MarkChatRead set, by chat task.
	UnreadChatList []store.UnreadChat
	ChatReads      map[int64]int64
	// Editors are who made each description change, in order.
	Editors []string
	// Reads counts the calls of each method.
	Reads map[string]int
}

func (s *Store) read(name string) error {
	if s.Reads == nil {
		s.Reads = map[string]int{}
	}
	s.Reads[name]++
	if err := s.Fail[name]; err != nil {
		return err
	}
	return s.Err
}

func (s *Store) view(id int64) (store.TaskView, bool) {
	for _, v := range s.Views {
		if v.ID == id {
			return v, true
		}
	}
	return store.TaskView{}, false
}

// TaskView implements graph.Store.
func (s *Store) TaskView(_ context.Context, id int64) (store.TaskView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskView"); err != nil {
		return store.TaskView{}, err
	}
	v, ok := s.view(id)
	if !ok {
		return store.TaskView{}, store.ErrNoTask
	}
	return v, nil
}

// Tasks implements graph.Store: a view's AwaitingApproval,
// PlanAwaitingApproval and PlanningPending are the test's to set.
func (s *Store) Tasks(_ context.Context, q store.TaskQuery) ([]store.TaskView, map[store.TaskLane]int, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("Tasks"); err != nil {
		return nil, nil, err
	}
	var all []store.TaskView
	for _, v := range s.Views {
		selected := slices.Contains(q.Statuses, v.Row.Status) || (q.ApprovalAnyStatus && q.AwaitsApproval(v))
		if selected && (q.Project == "" || v.Row.Project == q.Project) &&
			!v.Deleted && !(q.HideArchived && s.Marks[v.Row.Project].Archived) && !(q.Actionable && s.notActionable(v)) {
			all = append(all, v)
		}
	}
	// Each lane keeps its most recently changed, as the store ranks them;
	// the answer is then ordered by status.
	slices.SortFunc(all, func(a, b store.TaskView) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	totals := map[store.TaskLane]int{}
	var out []store.TaskView
	for _, v := range all {
		lane := q.LaneOf(v)
		if totals[lane]++; totals[lane] <= q.Limit {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b store.TaskView) int { return cmp.Compare(a.Row.Status, b.Row.Status) })
	return out, totals, nil
}

// RelatedViews implements graph.Store.
func (s *Store) RelatedViews(_ context.Context, id int64) ([]store.RelatedView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("RelatedViews"); err != nil {
		return nil, err
	}
	var out []store.RelatedView
	for _, r := range s.Relations {
		kind, other, ok := relatedOf(r, id)
		if !ok {
			continue
		}
		if v, found := s.view(other); found {
			out = append(out, store.RelatedView{Kind: kind, Task: v})
		}
	}
	slices.SortFunc(out, func(a, b store.RelatedView) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Task.ID, b.Task.ID))
	})
	return out, nil
}

// relatedOf is how relation r's other task stands to task id, if r
// touches it.
func relatedOf(r store.TaskRelation, id int64) (store.RelatedKind, int64, bool) {
	forward := map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedParent,
		store.RelationBlockedBy: store.RelatedBlockedBy, store.RelationRelated: store.RelatedRelated}
	backward := map[store.RelationKind]store.RelatedKind{store.RelationParent: store.RelatedSubtask,
		store.RelationBlockedBy: store.RelatedBlocking, store.RelationRelated: store.RelatedRelated}
	switch id {
	case r.Task:
		return forward[r.Kind], r.Other, true
	case r.Other:
		return backward[r.Kind], r.Task, true
	}
	return "", 0, false
}

// BlockedByAmong implements graph.Store.
func (s *Store) BlockedByAmong(_ context.Context, ids []int64) ([]store.BlockedByEdge, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("BlockedByAmong"); err != nil {
		return nil, err
	}
	var out []store.BlockedByEdge
	for _, r := range s.Relations {
		if r.Kind == store.RelationBlockedBy && slices.Contains(ids, r.Task) && slices.Contains(ids, r.Other) {
			out = append(out, store.BlockedByEdge{Task: r.Task, BlockedBy: r.Other})
		}
	}
	slices.SortFunc(out, func(a, b store.BlockedByEdge) int {
		return cmp.Or(cmp.Compare(a.Task, b.Task), cmp.Compare(a.BlockedBy, b.BlockedBy))
	})
	return out, nil
}

// FirstParents implements graph.Store: the lowest-id parent of each of
// ids that has one, ordered by task id.
func (s *Store) FirstParents(_ context.Context, ids []int64) ([]store.ParentView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("FirstParents"); err != nil {
		return nil, err
	}
	first := map[int64]int64{}
	for _, r := range s.Relations {
		if r.Kind == store.RelationParent && slices.Contains(ids, r.Task) {
			if p, ok := first[r.Task]; !ok || r.Other < p {
				first[r.Task] = r.Other
			}
		}
	}
	var out []store.ParentView
	for task, parent := range first {
		if v, ok := s.view(parent); ok {
			out = append(out, store.ParentView{Task: task, Parent: v})
		}
	}
	slices.SortFunc(out, func(a, b store.ParentView) int { return cmp.Compare(a.Task, b.Task) })
	return out, nil
}

// FirstOpenBlockers implements graph.Store: the lowest-id open blocker
// (neither done nor won't do) of each of ids that has one, ordered by
// task id.
func (s *Store) FirstOpenBlockers(_ context.Context, ids []int64) ([]store.BlockerView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("FirstOpenBlockers"); err != nil {
		return nil, err
	}
	first := map[int64]int64{}
	for _, r := range s.Relations {
		if r.Kind != store.RelationBlockedBy || !slices.Contains(ids, r.Task) {
			continue
		}
		v, ok := s.view(r.Other)
		if !ok || v.Row.Status == store.StatusDone || v.Row.Status == store.StatusWontDo {
			continue
		}
		if p, ok := first[r.Task]; !ok || r.Other < p {
			first[r.Task] = r.Other
		}
	}
	var out []store.BlockerView
	for task, blocker := range first {
		if v, ok := s.view(blocker); ok {
			out = append(out, store.BlockerView{Task: task, Blocker: v})
		}
	}
	slices.SortFunc(out, func(a, b store.BlockerView) int { return cmp.Compare(a.Task, b.Task) })
	return out, nil
}

// LastMessages implements graph.Store: the last entry of a
// store.MessageKinds kind in Entries of each of ids that has one, ordered
// by task id.
func (s *Store) LastMessages(_ context.Context, ids []int64) ([]store.TaskMessage, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("LastMessages"); err != nil {
		return nil, err
	}
	var out []store.TaskMessage
	for _, id := range ids {
		var last *store.TranscriptRecord
		for _, e := range s.Entries[id] {
			if slices.Contains(store.MessageKinds, e.Kind) && (last == nil || e.ID > last.ID) {
				last = &e
			}
		}
		if last != nil {
			out = append(out, store.TaskMessage{Task: id, Entry: *last})
		}
	}
	slices.SortFunc(out, func(a, b store.TaskMessage) int { return cmp.Compare(a.Task, b.Task) })
	return out, nil
}

// AcceptWebCommand implements graph.Store: it refuses what
// store.WebCommand refuses and stores a delivery key once.
func (s *Store) AcceptWebCommand(_ context.Context, c event.Command, tokenID int64) (string, bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AcceptWebCommand"); err != nil {
		return "", false, err
	}
	d, err := store.WebCommand(c, tokenID)
	if err != nil {
		return "", false, err
	}
	for _, old := range s.Commands {
		if old.DeliveryKey() == d.DeliveryKey {
			return d.DeliveryKey, true, nil
		}
	}
	s.Commands = append(s.Commands, c)
	s.CommandTokens = append(s.CommandTokens, tokenID)
	return d.DeliveryKey, false, nil
}

// TaskRuns implements graph.Store.
func (s *Store) TaskRuns(_ context.Context, taskID int64) ([]store.RunView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskRuns"); err != nil {
		return nil, err
	}
	out := slices.Clone(s.Runs[taskID])
	slices.SortFunc(out, func(a, b store.RunView) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

// TaskPullRequests implements graph.Store.
func (s *Store) TaskPullRequests(_ context.Context, taskID int64) ([]store.PRLink, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskPullRequests"); err != nil {
		return nil, err
	}
	var out []store.PRLink
	for _, l := range s.PRs {
		if l.TaskID == taskID {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b store.PRLink) int {
		return cmp.Or(cmp.Compare(b.Number, a.Number), cmp.Compare(a.Repository, b.Repository))
	})
	return out, nil
}

// PullRequestsOf implements graph.Store.
func (s *Store) PullRequestsOf(_ context.Context, ids []int64) ([]store.PRLink, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("PullRequestsOf"); err != nil {
		return nil, err
	}
	var out []store.PRLink
	for _, id := range ids {
		v, ok := s.view(id)
		if !ok {
			continue
		}
		for _, l := range s.PRs {
			if l.TaskID == v.ID {
				l.TaskID = id
				out = append(out, l)
			}
		}
	}
	slices.SortFunc(out, func(a, b store.PRLink) int {
		return cmp.Or(cmp.Compare(a.TaskID, b.TaskID), cmp.Compare(b.Number, a.Number),
			cmp.Compare(a.Repository, b.Repository))
	})
	return out, nil
}

// TaskTranscript implements graph.Store.
func (s *Store) TaskTranscript(_ context.Context, id, after int64, limit int) ([]store.TranscriptRecord, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskTranscript"); err != nil {
		return nil, err
	}
	if _, ok := s.view(id); !ok {
		return nil, store.ErrNoTask
	}
	var out []store.TranscriptRecord
	for _, e := range s.Entries[id] {
		if e.ID > after && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

// AskDrafts implements graph.Store.
func (s *Store) AskDrafts(_ context.Context, task int64) ([]store.AskDraft, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AskDrafts"); err != nil {
		return nil, err
	}
	out := append([]store.AskDraft(nil), s.Drafts[task]...)
	slices.SortFunc(out, func(a, b store.AskDraft) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// TaskProjects implements graph.Store.
func (s *Store) TaskProjects(context.Context) ([]string, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskProjects"); err != nil {
		return nil, err
	}
	var out []string
	for _, v := range s.Views {
		if !slices.Contains(out, v.Row.Project) {
			out = append(out, v.Row.Project)
		}
	}
	slices.Sort(out)
	return out, nil
}

// TaskRunStreams implements graph.Store: the limit last of Streams.
func (s *Store) TaskRunStreams(_ context.Context, taskID int64, limit int) ([]store.RunStreamView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskRunStreams"); err != nil {
		return nil, err
	}
	all := s.Streams[taskID]
	return slices.Clone(all[max(0, len(all)-limit):]), nil
}

// BuildRunStream implements graph.Store: BuildStreams[name], or
// store.ErrNoRunStream.
func (s *Store) BuildRunStream(_ context.Context, name string) (store.RunStreamView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("BuildRunStream"); err != nil {
		return store.RunStreamView{}, err
	}
	v, ok := s.BuildStreams[name]
	if !ok {
		return store.RunStreamView{}, store.ErrNoRunStream
	}
	return v, nil
}

// TaskUsage implements graph.Store: the limit last of Streams, the Usage
// of those, and the count of all.
func (s *Store) OpenPullRequestFiles(_ context.Context, ids []int64) (map[int64][]string, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("OpenPullRequestFiles"); err != nil {
		return nil, err
	}
	out := map[int64][]string{}
	for _, id := range ids {
		if f, ok := s.PRFiles[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func (s *Store) RunSlotUse(_ context.Context, project string) (store.SlotUse, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("RunSlotUse"); err != nil {
		return store.SlotUse{}, err
	}
	return s.Slots[project], nil
}

// AccountActivitySince implements graph.Store.
func (s *Store) AccountActivitySince(_ context.Context, since time.Time) ([]store.AccountActivity, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AccountActivitySince"); err != nil {
		return nil, err
	}
	s.ActivitySince = since
	return s.Activity, nil
}

// GitHubRateLimits implements graph.Store.
func (s *Store) GitHubRateLimits(context.Context) ([]store.GitHubRateLimit, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GitHubRateLimits"); err != nil {
		return nil, err
	}
	return s.RateLimits, nil
}

func (s *Store) TaskUsage(_ context.Context, taskID int64, limit int) (store.TaskUsageView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskUsage"); err != nil {
		return store.TaskUsageView{}, err
	}
	all := s.Streams[taskID]
	v := store.TaskUsageView{Streams: slices.Clone(all[max(0, len(all)-limit):]), Total: len(all)}
	for _, st := range v.Streams {
		v.Usage = append(v.Usage, s.Usage[st.TaskUID]...)
	}
	return v, nil
}

// RunEvents implements graph.Store.
func (s *Store) RunEvents(_ context.Context, uid string, after int64, limit int) ([]store.StoredRunEvent, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("RunEvents"); err != nil {
		return nil, err
	}
	var out []store.StoredRunEvent
	for _, e := range s.Events[uid] {
		if e.Pos > after && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

// ProjectSettings implements graph.Store.
func (s *Store) ProjectSettings(_ context.Context, project string) (store.ProjectSettings, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ProjectSettings"); err != nil {
		return store.ProjectSettings{}, err
	}
	p, ok := s.Settings[project]
	if !ok {
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	}
	return withResources(p), nil
}

// withResources is p as the store reads it: its cores and memory
// defaults, and its chat and planning agents, always set.
func withResources(p store.ProjectSettings) store.ProjectSettings {
	if p.Resources == nil {
		p.Resources = &store.ResourceDefaults{}
	}
	if p.SessionAgents == nil {
		p.SessionAgents = &store.SessionAgents{}
	}
	return p
}

// UpdateProjectSettings implements graph.Store: the settings replaced,
// their UpdatedAt set to SettingsNow.
func (s *Store) UpdateProjectSettings(_ context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
	s.Lock()
	defer s.Unlock()
	return s.updateSettings(p, nil)
}

func (s *Store) UpdateProjectSettingsPreservingColor(_ context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
	s.Lock()
	defer s.Unlock()
	return s.updateSettingsPreservingColor(p, nil)
}

// UpdateProjectSettingsIf implements graph.Store.
func (s *Store) UpdateProjectSettingsIf(_ context.Context, p store.ProjectSettings, unchanged time.Time) (store.ProjectSettings, error) {
	s.Lock()
	defer s.Unlock()
	return s.updateSettings(p, &unchanged)
}

func (s *Store) UpdateProjectSettingsPreservingColorIf(_ context.Context, p store.ProjectSettings, unchanged time.Time) (store.ProjectSettings, error) {
	s.Lock()
	defer s.Unlock()
	return s.updateSettingsPreservingColor(p, &unchanged)
}

func (s *Store) updateSettingsPreservingColor(p store.ProjectSettings, unchanged *time.Time) (store.ProjectSettings, error) {
	if have, ok := s.Settings[p.Project]; ok {
		p.Color = have.Color
	}
	return s.updateSettings(p, unchanged)
}

func (s *Store) updateSettings(p store.ProjectSettings, unchanged *time.Time) (store.ProjectSettings, error) {
	if err := s.read("UpdateProjectSettings"); err != nil {
		return store.ProjectSettings{}, err
	}
	have, ok := s.Settings[p.Project]
	switch {
	case p.UpdatedBy == "":
		return store.ProjectSettings{}, store.ErrNoEditor
	case !ok:
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	case unchanged != nil && !have.UpdatedAt.Equal(*unchanged):
		return store.ProjectSettings{}, store.ErrSettingsChanged
	}
	if p.Resources == nil {
		// A write without them keeps the stored cores and memory defaults.
		p.Resources = withResources(have).Resources
	}
	if p.SessionAgents == nil {
		// Nor without them the stored chat and planning agents.
		p.SessionAgents = withResources(have).SessionAgents
	}
	p.UpdatedAt = s.SettingsNow
	s.Settings[p.Project] = p
	return p, nil
}

// AskActivity implements graph.Store.
func (s *Store) AskActivity(_ context.Context, project, session string) (store.AskActivity, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AskActivity"); err != nil {
		return store.AskActivity{}, err
	}
	return s.Asks[project+"/"+session], nil
}

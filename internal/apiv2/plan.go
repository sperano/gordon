package apiv2

import (
	"context"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// PathTaskPlan is the plan read: GET (or HEAD) the task's plan.
const PathTaskPlan = Prefix + "tasks/{id}/plan"

// PlanRevisionBody is one revision of a task's plan: route.PlanRevision's
// own keys, then who proposed it and when (RFC 3339, UTC).
type PlanRevisionBody struct {
	route.PlanRevision
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
}

// PlanApprovalBody is the approval of a task's plan: the revision, when,
// the choices it resolved and whether it is applied. The original title,
// description and format are what the task held before the plan replaced
// them: null until applied.
type PlanApprovalBody struct {
	Revision            int                `json:"revision"`
	ApprovedAt          string             `json:"approved_at"`
	Resolved            route.PlanResolved `json:"resolved"`
	Applied             bool               `json:"applied"`
	OriginalTitle       *string            `json:"original_title"`
	OriginalDescription *string            `json:"original_description"`
	OriginalFormat      *string            `json:"original_format"`
}

// TaskPlanBody is the body of a plan read: the latest revision (null
// without one), every revision oldest first, and the approval (null
// before one).
type TaskPlanBody struct {
	TaskID    int64              `json:"task_id"`
	Latest    *PlanRevisionBody  `json:"latest"`
	Revisions []PlanRevisionBody `json:"revisions"`
	Approval  *PlanApprovalBody  `json:"approval"`
}

// taskPlan serves GET PathTaskPlan: the task's plan, 404 for no such
// task.
func (a *API) taskPlan(w http.ResponseWriter, r *http.Request) {
	id, release, ok := a.taskRequest(w, r, http.MethodGet, http.MethodHead)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), taskTimeout)
	defer cancel()
	if _, err := a.tasks.Store.TaskByID(ctx, id); writeTaskError(w, err) {
		return
	}
	plan, err := a.tasks.Store.PlanOf(ctx, id)
	if writeTaskError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, planBody(id, plan))
}

// planBody is plan as the plan read shows it.
func planBody(id int64, plan store.TaskPlan) TaskPlanBody {
	out := TaskPlanBody{TaskID: id, Revisions: make([]PlanRevisionBody, 0, len(plan.Revisions))}
	for _, rec := range plan.Revisions {
		out.Revisions = append(out.Revisions, revisionBody(rec))
	}
	if n := len(out.Revisions); n > 0 {
		out.Latest = &out.Revisions[n-1]
	}
	if ap := plan.Approval; ap != nil {
		body := PlanApprovalBody{Revision: ap.Revision, ApprovedAt: ap.ApprovedAt.UTC().Format(time.RFC3339),
			Resolved: ap.Resolved, Applied: ap.Applied}
		if ap.Applied {
			title, text, format := ap.Original.Title, ap.Original.Description.Text, string(ap.Original.Description.Format)
			body.OriginalTitle, body.OriginalDescription, body.OriginalFormat = &title, &text, &format
		}
		out.Approval = &body
	}
	return out
}

// revisionBody is rec as the plan read shows it: its lists and children
// are arrays, never null.
func revisionBody(rec store.PlanRevisionRecord) PlanRevisionBody {
	rev := rec.PlanRevision
	rev.Exclusions, rev.Acceptance = orEmpty(rev.Exclusions), orEmpty(rev.Acceptance)
	rev.Assumptions, rev.Questions = orEmpty(rev.Assumptions), orEmpty(rev.Questions)
	if rev.Children == nil {
		rev.Children = []route.PlanChild{}
	}
	return PlanRevisionBody{PlanRevision: rev, Author: rec.Author, CreatedAt: rec.CreatedAt.UTC().Format(time.RFC3339)}
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

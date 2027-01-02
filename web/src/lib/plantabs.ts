// The tabs of a planned task's main pane: one per plan revision, the
// latest first ("Plan vN", then the older ones), then the thread. What the
// pane shows (a PaneView) is the owner's choice while the latest revision
// stays the same; a new latest revision, or a first look, takes the
// default: the latest plan while it waits for the owner's decision, the
// thread otherwise. The default is settled once per latest revision
// (settlePane), so approving the plan shown does not take it away. The
// stepper's reached Draft and Plan steps open the draft (the task as
// written before its plan) or the plan, to read (stepView).
import { planAwaitsDecision, type PlanApproval, type PlanRevision } from './plan';
import type { Stage } from './stage';

/** What the pane shows: the thread, the draft, one revision of the plan, or one revision compared with the one before it. */
export type PaneView =
	| { kind: 'thread' }
	| { kind: 'draft' }
	| { kind: 'plan'; revision: number }
	| { kind: 'compare'; revision: number };

export const THREAD_VIEW: PaneView = { kind: 'thread' };

export const DRAFT_VIEW: PaneView = { kind: 'draft' };

/** The view in force, and the latest revision it was settled for. */
export interface PaneState {
	latest: number;
	view: PaneView;
}

/** One tab of the pane. */
export interface PaneTab {
	id: string;
	label: string;
	view: PaneView;
}

/** The thread tab's id. */
export const THREAD_TAB = 'thread';

/** The draft's id: no tab names it, so no tab is selected while it shows. */
export const DRAFT_TAB = 'draft';

/** The tab id of revision's plan. */
export function planTabId(revision: number): string {
	return `plan-${revision}`;
}

/** The pane's tabs: each revision's plan, newest first, then the thread; none without a plan. */
export function paneTabs(revisions: readonly Pick<PlanRevision, 'revision'>[]): PaneTab[] {
	if (revisions.length === 0) {
		return [];
	}
	const plans = [...revisions]
		.sort((a, b) => b.revision - a.revision)
		.map((r) => ({
			id: planTabId(r.revision),
			label: `Plan v${r.revision}`,
			view: { kind: 'plan', revision: r.revision } as PaneView
		}));
	return [...plans, { id: THREAD_TAB, label: 'Thread', view: THREAD_VIEW }];
}

/** The tab a view belongs to: a comparison belongs to its newer revision's tab; the draft to none. */
export function tabOf(view: PaneView): string {
	switch (view.kind) {
		case 'thread':
			return THREAD_TAB;
		case 'draft':
			return DRAFT_TAB;
		default:
			return planTabId(view.revision);
	}
}

/** The default view: the latest plan while it waits for the owner's decision (an archived task's does not), the thread otherwise. */
export function defaultView(
	plan: Pick<PlanRevision, 'revision'> | null,
	approval: Pick<PlanApproval, 'revision'> | null,
	archived: boolean
): PaneView {
	return plan && !archived && planAwaitsDecision(plan, approval) ? { kind: 'plan', revision: plan.revision } : THREAD_VIEW;
}

/** Whether view can be shown with revisions: the thread and the draft always; a plan when its revision exists; a comparison when it and the one before it do. */
function showable(view: PaneView, revisions: readonly Pick<PlanRevision, 'revision'>[]): boolean {
	const has = (n: number) => revisions.some((r) => r.revision === n);
	switch (view.kind) {
		case 'thread':
		case 'draft':
			return true;
		case 'plan':
			return has(view.revision);
		case 'compare':
			return has(view.revision) && has(view.revision - 1);
	}
}

/**
 * The pane's state once the task is read: stored while it was settled for
 * the latest revision and its view still exists; else the default for
 * the latest revision (fallback, defaultView's). Without a plan, the
 * thread, for no revision (latest 0). A state kept is returned as is, so
 * a caller storing the answer settles.
 */
export function settlePane(
	stored: PaneState | null,
	revisions: readonly Pick<PlanRevision, 'revision'>[],
	fallback: PaneView
): PaneState {
	const latest = revisions.reduce((n, r) => Math.max(n, r.revision), 0);
	if (stored && stored.latest === latest && showable(stored.view, revisions)) {
		return stored;
	}
	return {
		latest,
		view: latest > 0 && showable(fallback, revisions) ? fallback : THREAD_VIEW
	};
}

/** The revision the pane shows, which the stepper's plan actions act on: the plan or comparison's, else (the thread, the draft) the latest; undefined without a plan. */
export function shownRevision(state: PaneState): number | undefined {
	if (state.latest === 0) {
		return undefined;
	}
	return state.view.kind === 'plan' || state.view.kind === 'compare' ? state.view.revision : state.latest;
}

/**
 * The view a stepper step opens: Draft, the draft; Plan, the approved
 * revision (the latest when none is approved, or the approved one is not
 * listed); undefined for any other step, or Plan without a revision.
 */
export function stepView(
	stage: Stage,
	revisions: readonly Pick<PlanRevision, 'revision'>[],
	approval: Pick<PlanApproval, 'revision'> | null
): PaneView | undefined {
	if (stage === 'DRAFT') {
		return DRAFT_VIEW;
	}
	if (stage !== 'PLAN' || revisions.length === 0) {
		return undefined;
	}
	if (approval && revisions.some((r) => r.revision === approval.revision)) {
		return { kind: 'plan', revision: approval.revision };
	}
	return { kind: 'plan', revision: revisions.reduce((n, r) => Math.max(n, r.revision), 0) };
}

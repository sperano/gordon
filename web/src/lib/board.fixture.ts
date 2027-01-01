// A board for the tests: a task per column of interest, overridable.
import type { Board, BoardColumn, BoardPage, ProjectEntry } from './board';
import type { PullRequest, TaskStatus, TaskSummary } from './thread';

export function summary(over: Partial<TaskSummary> = {}): TaskSummary {
	return {
		id: '1',
		project: 'gordon',
		title: 'A task',
		status: 'BACKLOG',
		mode: 'DO',
		agent: null,
		effort: null,
		local: false,
		manualSteps: false,
		archived: false,
		createdAt: '2026-12-01T10:00:00Z',
		updatedAt: '2026-12-06T11:00:00Z',
		...over
	};
}

const STATUSES: TaskStatus[] = [
	'BACKLOG',
	'QUEUED',
	'RUNNING',
	'WAITING_ON_YOU',
	'REVIEW',
	'READY_TO_MERGE',
	'DONE',
	'WONT_DO'
];

/** Whether a Backlog, Queued or Waiting on you task is blocked (an open
 * task blocks it, or it is snoozed until none does), the test the
 * store's TaskQuery.Blocked makes. It leaves out the approval and the
 * planning lanes' exclusions: board() applies them, moving a task to its
 * blocked lane only when neither of those lanes takes it. */
export function blockedOnTask(task: TaskSummary): boolean {
	const open = ['BACKLOG', 'QUEUED', 'WAITING_ON_YOU'].includes(task.status);
	return open && ((task.openBlockers ?? 0) > 0 || task.snoozedUntilUnblocked === true);
}

/** Whether the server's board puts task in its planning lane (the
 * store's TaskQuery.Planning): a Backlog or Waiting on you task whose
 * planning request, in planning, waits for its Session or is planned. */
export function planningOnTask(task: TaskSummary, planning: Board['planning']): boolean {
	const state = planning.find((p) => p.task === task.id)?.planning.state;
	const pending = state === 'WAITING_FOR_SESSION' || state === 'PLANNING';
	return pending && ['BACKLOG', 'WAITING_ON_YOU'].includes(task.status);
}

/** A board with tasks in their status's column, or the lane they belong
 * to as the server sorts them: awaiting approval (a proposal or a plan
 * waiting) first, then planning (planningOnTask), then blocked
 * (blockedOnTask); totals their count. */
export function board(
	tasks: TaskSummary[],
	parents: Board['parents'] = [],
	project: string | null = 'gordon',
	pullRequests: Board['pullRequests'] = [],
	planning: Board['planning'] = [],
	queueBlockers: Board['queueBlockers'] = []
): Board {
	const awaiting = tasks.filter((t) => t.awaitingApproval || t.planAwaitingApproval);
	const planned = tasks.filter((t) => !awaiting.includes(t) && planningOnTask(t, planning));
	const blocked = tasks.filter((t) => !awaiting.includes(t) && !planned.includes(t) && blockedOnTask(t));
	const columns: BoardColumn[] = STATUSES.map((status) => {
		const of = tasks.filter(
			(t) => t.status === status && !awaiting.includes(t) && !planned.includes(t) && !blocked.includes(t)
		);
		return { status, total: of.length, tasks: of };
	});
	return {
		project,
		columns,
		needsApproval: { total: awaiting.length, tasks: awaiting },
		planningLane: { total: planned.length, tasks: planned },
		blocked: { total: blocked.length, tasks: blocked },
		parents,
		pullRequests,
		planning,
		queueBlockers
	};
}

/** A pull request of repository, its URL GitHub's. */
export function pullRequest(repository: string, number: number): PullRequest {
	return { repository, number, url: `https://github.com/${repository}/pull/${number}` };
}

/** b's column of status. */
export function columnOf(b: Board, status: TaskStatus): BoardColumn {
	return b.columns.find((c) => c.status === status)!;
}

/** An unmarked project entry, or with the marks given. */
export function projectEntry(name: string, marks: Partial<Omit<ProjectEntry, 'name'>> = {}): ProjectEntry {
	return { name, favorite: false, archived: false, color: '', ...marks };
}

export function boardPage(b: Board, projects: ProjectEntry[] = [projectEntry('gordon'), projectEntry('vigie')]): BoardPage {
	return { board: b, projects };
}

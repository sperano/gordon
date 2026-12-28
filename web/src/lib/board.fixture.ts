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

/** A board with tasks in their status's column, or the lane awaiting
 * approval for those awaiting it (totals their count). */
export function board(
	tasks: TaskSummary[],
	parents: Board['parents'] = [],
	project: string | null = 'gordon',
	pullRequests: Board['pullRequests'] = [],
	planning: Board['planning'] = [],
	queueBlockers: Board['queueBlockers'] = []
): Board {
	const awaiting = tasks.filter((t) => t.awaitingApproval);
	const columns: BoardColumn[] = STATUSES.map((status) => {
		const of = tasks.filter((t) => t.status === status && !t.awaitingApproval);
		return { status, total: of.length, tasks: of };
	});
	return {
		project,
		columns,
		needsApproval: { total: awaiting.length, tasks: awaiting },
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

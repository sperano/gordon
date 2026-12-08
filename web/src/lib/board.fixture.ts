// A board for the tests: a task per column of interest, overridable.
import type { Board, BoardColumn, BoardPage } from './board';
import type { TaskStatus, TaskSummary } from './thread';

export function summary(over: Partial<TaskSummary> = {}): TaskSummary {
	return {
		id: '1',
		vikunjaId: 101,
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

const STATUSES: TaskStatus[] = ['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'DONE', 'WONT_DO'];

/** A board with tasks in their status's column (totals their count). */
export function board(tasks: TaskSummary[], parents: Board['parents'] = [], project: string | null = 'gordon'): Board {
	const columns: BoardColumn[] = STATUSES.map((status) => {
		const of = tasks.filter((t) => t.status === status);
		return { status, total: of.length, tasks: of };
	});
	return { project, columns, parents };
}

export function boardPage(b: Board, projects = ['gordon', 'vigie']): BoardPage {
	return { board: b, projects };
}

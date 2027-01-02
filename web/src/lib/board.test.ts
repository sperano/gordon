import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	ARCHIVE_MUTATION,
	CANCEL_MUTATION,
	blockerByTask,
	BOARD_QUERY,
	boardHref,
	boardShows,
	commandMessage,
	draggable,
	dropCommand,
	FAVORITE_MUTATION,
	loadBoard,
	markFailure,
	markLabel,
	markProject,
	parentsByTask,
	parentTone,
	planningByTask,
	pullRequestsByTask,
	sendCommand,
	START_MUTATION,
	statusOf,
	taskCount
} from './board';
import { board, projectEntry, pullRequest, summary } from './board.fixture';
import { PLAN_NOW_MUTATION } from './commands';
import { TASK_TAG_FIELDS } from './tags';
import type { TaskStatus, TaskSummary } from './thread';

/** A fetch answering data, recording each request's body. */
function answering(data: unknown, bodies: unknown[]): Fetch {
	return async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
}

describe('BOARD_QUERY', () => {
	// The fields a card or list row reads, each named in the task
	// fragment, so a dropped or misspelt one (origin's chip) fails here
	// rather than rendering blank.
	const TASK_FIELDS = [
		'id',
		'project',
		'title',
		'status',
		'mode',
		'agent',
		'effort',
		'cores',
		'memory',
		'local',
		'manualSteps',
		'origin',
		'archived',
		'createdAt',
		'updatedAt',
		'priority',
		'awaitingApproval',
		'planAwaitingApproval',
		'snoozedUntil',
		'snoozedUntilUnblocked',
		'openBlockers',
		'autoMerge',
		'tags'
	] as const satisfies readonly (keyof TaskSummary)[];

	it('selects every field a card reads, and only those', () => {
		const fragment = /fragment BoardTask on TaskSummary\s*\{((?:[^{}]|\{[^{}]*\})*)\}/.exec(BOARD_QUERY);
		expect(fragment).not.toBeNull();
		// An object field's own selection ({ name color }) is not a card field.
		const fields = fragment![1].replace(/\{[^}]*\}/g, '').trim().split(/\s+/).sort();
		expect(fields).toEqual([...TASK_FIELDS].sort());
		// The strip above drops the tags' own selection: it is the one cards read.
		expect(fragment![1]).toContain(TASK_TAG_FIELDS);
	});

	it('selects the pull request fields the links read', () => {
		expect(BOARD_QUERY).toMatch(/\bpullRequests\s*\{\s*task pullRequests \{ repository number url \}\s*\}/);
	});

	it('selects both lanes with every card field', () => {
		expect(BOARD_QUERY).toContain('needsApproval { total tasks { ...BoardTask } }');
		expect(BOARD_QUERY).toContain('blocked { total tasks { ...BoardTask } }');
	});

	it('selects the planning badge and the Queued wait reason', () => {
		expect(BOARD_QUERY).toMatch(/\bplanning\s*\{\s*task planning \{ state reason requestedAt updatedAt baseRevision \}\s*\}/);
		expect(BOARD_QUERY).toMatch(/\bqueueBlockers\s*\{\s*task blocker \{ id title \}\s*\}/);
	});
});

describe('loadBoard', () => {
	it("sends the board query with the project and returns the board and the projects", async () => {
		const b = board([summary()]);
		const bodies: unknown[] = [];
		const projectList = [projectEntry('gordon', { favorite: true }), projectEntry('vigie', { archived: true })];
		expect(await loadBoard(answering({ board: b, projectList }, bodies), 'gordon')).toEqual({
			board: b,
			projects: projectList
		});
		expect(bodies).toEqual([{ query: BOARD_QUERY, variables: { project: 'gordon' } }]);
		expect(BOARD_QUERY).toContain('projectList { name favorite archived color }');
	});

	it('sends a null project for every project', async () => {
		const bodies: unknown[] = [];
		await loadBoard(answering({ board: board([], [], null), projectList: [] }, bodies), null);
		expect(bodies).toEqual([{ query: BOARD_QUERY, variables: { project: null } }]);
	});
});

describe('markProject', () => {
	it.each([true, false])('sends a favorite mark (%s) as setProjectFavorite', async (on) => {
		const bodies: unknown[] = [];
		const answer = projectEntry('vigie', { favorite: on });
		expect(await markProject(answering({ setProjectFavorite: answer }, bodies), 'favorite', 'vigie', on)).toEqual(answer);
		expect(bodies).toEqual([{ query: FAVORITE_MUTATION, variables: { project: 'vigie', on } }]);
		expect(FAVORITE_MUTATION).toContain('{ name favorite archived color }');
	});

	it.each([true, false])('sends an archive mark (%s) as setProjectArchived', async (on) => {
		const bodies: unknown[] = [];
		const answer = projectEntry('vigie', { archived: on });
		expect(await markProject(answering({ setProjectArchived: answer }, bodies), 'archived', 'vigie', on)).toEqual(answer);
		expect(bodies).toEqual([{ query: ARCHIVE_MUTATION, variables: { project: 'vigie', on } }]);
		expect(ARCHIVE_MUTATION).toContain('{ name favorite archived color }');
	});
});

describe('markLabel', () => {
	it.each([
		['favorite', projectEntry('a'), 'Add to favorites'],
		['favorite', projectEntry('a', { favorite: true }), 'Remove from favorites'],
		['archived', projectEntry('a'), 'Archive project'],
		['archived', projectEntry('a', { archived: true }), 'Unarchive project']
	] as const)('labels %s of %o as %s', (mark, e, want) => {
		expect(markLabel(mark, e)).toBe(want);
	});
});

describe('markFailure', () => {
	it.each([
		['favorite', true, 'Could not add vigie to the favorites: down'],
		['favorite', false, 'Could not remove vigie from the favorites: down'],
		['archived', true, 'Could not archive vigie: down'],
		['archived', false, 'Could not unarchive vigie: down']
	] as const)('says %s %s failed', (mark, on, want) => {
		expect(markFailure(mark, 'vigie', on, 'down')).toBe(want);
	});
});

describe('sendCommand', () => {
	it('sends a start as startTask with its id and key', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '4', command: 'start', duplicate: false };
		expect(await sendCommand(answering({ startTask: receipt }, bodies), 'start', '4', 'k1')).toEqual(receipt);
		expect(bodies).toEqual([{ query: START_MUTATION, variables: { id: '4', key: 'k1' } }]);
	});

	it('sends a planNow with no text as planNow with its id and key', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '5', command: 'plan-now', duplicate: true };
		expect(await sendCommand(answering({ planNow: receipt }, bodies), 'planNow', '5', 'k2')).toEqual(receipt);
		expect(bodies).toEqual([{ query: PLAN_NOW_MUTATION, variables: { id: '5', key: 'k2', text: null } }]);
	});

	it('sends a cancel as cancelTask with its id and key', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '3', command: 'cancel', duplicate: false };
		expect(await sendCommand(answering({ cancelTask: receipt }, bodies), 'cancel', '3', 'k3')).toEqual(receipt);
		expect(bodies).toEqual([{ query: CANCEL_MUTATION, variables: { id: '3', key: 'k3' } }]);
	});
});

describe('dropCommand', () => {
	const OPEN: TaskStatus[] = ['BACKLOG', 'QUEUED', 'WAITING_ON_YOU', 'REVIEW'];

	it.each(OPEN)('opens the drawer (start) for a %s task dropped on running', (status) => {
		expect(dropCommand(status, 'RUNNING')).toBe('start');
	});

	it('sends nothing for a running task dropped on running again', () => {
		expect(dropCommand('RUNNING', 'RUNNING')).toBeNull();
	});

	it.each(['DONE', 'WONT_DO'] as TaskStatus[])('sends nothing for a closed (%s) task', (status) => {
		expect(dropCommand(status, 'RUNNING')).toBeNull();
	});

	it.each(['BACKLOG', 'QUEUED', 'WAITING_ON_YOU', 'REVIEW', 'DONE', 'WONT_DO'] as TaskStatus[])(
		'takes no drop on %s: only Running does, through the task drawer',
		(to) => {
			expect(dropCommand('BACKLOG', to)).toBeNull();
			expect(dropCommand('RUNNING', to)).toBeNull();
		}
	);
});

describe('draggable', () => {
	const open = (status: TaskStatus) => ({ status, archived: false });

	it('drags open tasks only', () => {
		expect(['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW'].every((s) => draggable(open(s as TaskStatus)))).toBe(
			true
		);
		expect(draggable(open('DONE'))).toBe(false);
		expect(draggable(open('WONT_DO'))).toBe(false);
		expect(draggable({ status: 'BACKLOG', archived: true })).toBe(false);
	});

	it('does not drag a task awaiting approval', () => {
		expect(draggable({ status: 'BACKLOG', archived: false, awaitingApproval: true })).toBe(false);
		expect(draggable({ status: 'BACKLOG', archived: false, awaitingApproval: false })).toBe(true);
	});
});

describe('parentTone', () => {
	it('cycles through the tones by id, from 1', () => {
		expect([6, 7, 8, 11, 12].map((id) => parentTone(String(id)))).toEqual([1, 2, 3, 6, 1]);
	});

	it('reads ids past the safe integers exactly', () => {
		// 2^63 - 1 = 9223372036854775807 ≡ 1 (mod 6).
		expect(parentTone('9223372036854775807')).toBe(2);
	});
});

describe('pullRequestsByTask', () => {
	it("maps each task to its pull requests, in the board's order", () => {
		const prs = [pullRequest('sperano/gordon', 66), pullRequest('sperano/gordon', 60)];
		const b = board([], [], 'gordon', [{ task: '2', pullRequests: prs }]);
		expect([...pullRequestsByTask(b).entries()]).toEqual([['2', prs]]);
	});
});

describe('parentsByTask', () => {
	it('maps each task to its parent', () => {
		const parent = { id: '9', title: 'Epic' };
		expect([...parentsByTask(board([], [{ task: '2', parent }])).entries()]).toEqual([['2', parent]]);
	});
});

describe('planningByTask', () => {
	it('maps each task to its planning activity', () => {
		const planning = { state: 'PLANNING' as const, reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
		const b = board([], [], 'gordon', [], [{ task: '2', planning }]);
		expect([...planningByTask(b).entries()]).toEqual([['2', planning]]);
	});
});

describe('blockerByTask', () => {
	it("maps each Queued task to its open blocker", () => {
		const blocker = { id: '9', title: 'Foundation' };
		const b = board([], [], 'gordon', [], [], [{ task: '2', blocker }]);
		expect([...blockerByTask(b).entries()]).toEqual([['2', blocker]]);
	});
});

describe('boardHref', () => {
	it('links every project at /board and one at /board/{project}, encoded', () => {
		expect(boardHref(null)).toBe('/board');
		expect(boardHref('gordon')).toBe('/board/gordon');
		expect(boardHref('a b/c')).toBe('/board/a%20b%2Fc');
	});
});

describe('commandMessage', () => {
	it('says the command was sent, or already sent', () => {
		const t = { title: 'Fix it' };
		expect(commandMessage('start', t, false)).toBe('Dispatch of “Fix it” sent.');
		expect(commandMessage('planNow', t, false)).toBe('Plan of “Fix it” sent.');
		expect(commandMessage('start', t, true)).toBe('Dispatch of “Fix it” was already sent.');
	});
});

const PLANNING_NOW = [
	{
		task: '2',
		planning: { state: 'PLANNING' as const, reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 }
	}
];

describe('taskCount', () => {
	it("sums the columns' totals, not only the tasks they hold", () => {
		const b = board([summary({ id: '1' }), summary({ id: '2', status: 'DONE' })]);
		b.columns[0].total = 250;
		expect(taskCount(b)).toBe(251);
		expect(taskCount(board([]))).toBe(0);
	});

	it('counts the tasks awaiting approval', () => {
		const b = board([summary({ id: '1' }), summary({ id: '2', awaitingApproval: true })]);
		b.needsApproval.total = 7;
		expect(taskCount(b)).toBe(8);
	});

	it('counts the blocked tasks', () => {
		const b = board([summary({ id: '1' }), summary({ id: '2', status: 'QUEUED', openBlockers: 1 })]);
		b.blocked.total = 4;
		expect(taskCount(b)).toBe(5);
	});

	it('counts the tasks being planned', () => {
		const b = board([summary({ id: '1' }), summary({ id: '2' })], [], 'gordon', [], PLANNING_NOW);
		b.planningLane.total = 6;
		expect(taskCount(b)).toBe(7);
	});
});

describe('statusOf', () => {
	it("gives the status of the column holding the task, undefined when none does", () => {
		const b = board([summary({ id: '1', status: 'BACKLOG' }), summary({ id: '2', status: 'RUNNING' })]);
		expect(statusOf(b, '2')).toBe('RUNNING');
		expect(statusOf(b, '1')).toBe('BACKLOG');
		expect(statusOf(b, '3')).toBeUndefined();
	});

	it('gives the status of a task awaiting approval', () => {
		const b = board([summary({ id: '1', status: 'QUEUED', awaitingApproval: true })]);
		expect(statusOf(b, '1')).toBe('QUEUED');
	});

	it('gives the status of a task being planned', () => {
		const b = board([summary({ id: '2', status: 'WAITING_ON_YOU' })], [], 'gordon', [], PLANNING_NOW);
		expect(b.planningLane.tasks.map((t) => t.id)).toEqual(['2']);
		expect(statusOf(b, '2')).toBe('WAITING_ON_YOU');
	});

	it('gives the status of a blocked task', () => {
		const b = board([summary({ id: '1', status: 'QUEUED', openBlockers: 2 })]);
		expect(b.blocked.tasks.map((t) => t.id)).toEqual(['1']);
		expect(statusOf(b, '1')).toBe('QUEUED');
	});
});

describe('boardShows', () => {
	const projects = [projectEntry('gordon'), projectEntry('vigie', { archived: true })];

	it("shows a project's tasks on its own board and on every project's, not on another's", () => {
		expect(boardShows('gordon', 'gordon', projects)).toBe(true);
		expect(boardShows(null, 'gordon', projects)).toBe(true);
		expect(boardShows('vigie', 'gordon', projects)).toBe(false);
	});

	it("leaves an archived project's tasks off every project's board, not off its own", () => {
		expect(boardShows(null, 'vigie', projects)).toBe(false);
		expect(boardShows('vigie', 'vigie', projects)).toBe(true);
	});

	it('shows a project the list does not know yet on every project\'s board', () => {
		expect(boardShows(null, 'wiki', projects)).toBe(true);
	});
});

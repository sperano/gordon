import { describe, expect, it } from 'vitest';
import { board, columnOf, pullRequest, summary } from './board.fixture';
import {
	DEFAULT_PREFS,
	LIST_STORAGE_KEY,
	listHref,
	loadPrefs,
	nextSort,
	parsePrefs,
	rowShows,
	rowsOf,
	savePrefs,
	sortRows,
	toggleColumn,
	unlisted,
	type ListRow,
	type SortColumn
} from './tasklist';

const EPIC = { id: '13', title: 'Epic' };
const OTHER = { id: '14', title: 'apex' };

function row(over: Parameters<typeof summary>[0] = {}, parent?: ListRow['parent']): ListRow {
	return { task: summary(over), parent, pullRequests: [] };
}

/** A fake Storage holding items; with throws, getItem and setItem throw. */
function storage(items: Record<string, string> = {}, throws = false): Storage {
	const fail = () => {
		throw new Error('storage disabled');
	};
	return {
		getItem: (k: string) => (throws ? fail() : (items[k] ?? null)),
		setItem: (k: string, v: string) => (throws ? fail() : void (items[k] = v)),
		removeItem: (k: string) => void delete items[k],
		clear: () => undefined,
		key: () => null,
		length: 0
	} as Storage;
}

describe('rowsOf', () => {
	it('lists the blocked tasks after those awaiting approval, before the columns', () => {
		const b = board([
			summary({ id: '1', status: 'BACKLOG' }),
			summary({ id: '2', status: 'WAITING_ON_YOU', openBlockers: 1 }),
			summary({ id: '3', status: 'BACKLOG', awaitingApproval: true })
		]);
		expect(rowsOf(b).map((r) => r.task.id)).toEqual(['3', '2', '1']);
	});


	it('lists every task of the columns, in column order, each with its parent', () => {
		const b = board(
			[
				summary({ id: '1', status: 'DONE' }),
				summary({ id: '2', status: 'BACKLOG' }),
				summary({ id: '3', status: 'RUNNING' }),
				summary({ id: '4', status: 'BACKLOG', awaitingApproval: true })
			],
			[
				{ task: '3', parent: EPIC },
				{ task: '4', parent: EPIC }
			]
		);
		expect(rowsOf(b).map((r) => [r.task.id, r.parent?.id])).toEqual([
			['4', '13'],
			['2', undefined],
			['3', '13'],
			['1', undefined]
		]);
	});

	it('gives each row its pull requests, none for a task the board links none for', () => {
		const prs = [pullRequest('sperano/gordon', 66), pullRequest('sperano/vigie', 3)];
		const b = board(
			[summary({ id: '1', status: 'DONE' }), summary({ id: '2', status: 'BACKLOG', awaitingApproval: true })],
			[],
			'gordon',
			[{ task: '1', pullRequests: prs }]
		);
		expect(rowsOf(b).map((r) => [r.task.id, r.pullRequests])).toEqual([
			['2', []],
			['1', prs]
		]);
	});
});

describe('rowShows', () => {
	it.each([
		['DONE', false],
		['WONT_DO', false],
		['REVIEW', true]
	] as const)('shows a %s task without closed tasks: %s', (status, shown) => {
		expect(rowShows(row({ status }), '', false)).toBe(shown);
		expect(rowShows(row({ status }), '', true)).toBe(true);
	});

	it.each([
		['', true],
		['  ', true],
		['ADD', true],
		[' retry ', true],
		['#101', true],
		['#10', true],
		['101', true],
		['#102', false],
		['nothing', false]
	])('matches filter %j on the title or #id', (filter, shown) => {
		expect(rowShows(row({ id: '101', title: 'Add retry' }), filter, false)).toBe(shown);
	});

	it.each([
		['', true],
		['web', true],
		['api', false]
	])('shows a task tagged web under tag %j: %s', (tag, shown) => {
		expect(rowShows(row({ tags: [{ name: 'web', color: '#000001' }] }), '', false, tag)).toBe(shown);
	});

	it('leaves out a task without tags under a tag', () => {
		expect(rowShows(row({}), '', false, 'web')).toBe(false);
		expect(rowShows(row({}), '', false, '')).toBe(true);
	});

	it('applies the tag along with the closed choice and the filter', () => {
		const tagged = { tags: [{ name: 'web', color: '#000001' }] };
		expect(rowShows(row({ ...tagged, status: 'DONE' }), '', false, 'web')).toBe(false);
		expect(rowShows(row({ ...tagged, id: '101', title: 'Add retry' }), 'nothing', false, 'web')).toBe(false);
		expect(rowShows(row({ ...tagged, status: 'DONE' }), '', true, 'web')).toBe(true);
		expect(rowShows(row({ ...tagged, id: '101', title: 'Add retry' }), 'retry', false, 'web')).toBe(true);
	});
});

describe('sortRows', () => {
	const a = row(
		{
			id: '1',
			title: 'beta',
			project: 'vigie',
			status: 'REVIEW',
			mode: 'ASK',
			agent: 'codex',
			effort: 'high',
			createdAt: '2026-12-03T00:00:00Z',
			updatedAt: '2026-12-01T00:00:00Z'
		},
		EPIC
	);
	const b = row({
		id: '2',
		title: 'Alpha',
		project: 'Gordon',
		status: 'RUNNING',
		mode: 'DO',
		agent: null,
		effort: null,
		createdAt: '2026-12-01T00:00:00Z',
		updatedAt: '2026-12-02T00:00:00Z'
	});
	const c = row(
		{
			id: '3',
			title: 'gamma',
			project: 'wiki',
			status: 'BACKLOG',
			mode: 'AWS_APPLY',
			agent: 'claude',
			effort: 'low',
			createdAt: '2026-12-02T00:00:00Z',
			updatedAt: '2026-12-03T00:00:00Z'
		},
		OTHER
	);

	it.each([
		['id', [1, 2, 3]],
		['title', [2, 1, 3]],
		['project', [2, 1, 3]],
		['status', [3, 2, 1]],
		['mode', [3, 1, 2]],
		['agent', [2, 3, 1]],
		['effort', [2, 1, 3]],
		['parent', [2, 3, 1]],
		['created', [2, 3, 1]],
		['updated', [1, 2, 3]]
	] as [SortColumn, number[]][])('sorts by %s ascending, and the reverse descending', (column, ids) => {
		expect(sortRows([a, b, c], { column, direction: 'asc' }).map((r) => Number(r.task.id))).toEqual(ids);
		expect(sortRows([a, b, c], { column, direction: 'desc' }).map((r) => Number(r.task.id))).toEqual([...ids].reverse());
	});

	it('sorts ready to merge between review and done', () => {
		const rows = (['DONE', 'READY_TO_MERGE', 'REVIEW'] as const).map((status, i) =>
			row({ id: String(i + 1), status })
		);
		expect(sortRows(rows, { column: 'status', direction: 'asc' }).map((r) => r.task.status)).toEqual([
			'REVIEW',
			'READY_TO_MERGE',
			'DONE'
		]);
	});

	it('sorts by the Gordon id, as the number shows', () => {
		const rows = [row({ id: '7' }), row({ id: '5' }), row({ id: '8' })];
		expect(sortRows(rows, { column: 'id', direction: 'asc' }).map((r) => r.task.id)).toEqual(['5', '7', '8']);
		expect(sortRows(rows, { column: 'id', direction: 'desc' }).map((r) => r.task.id)).toEqual(['8', '7', '5']);
	});

	it('breaks ties by Gordon id, lowest first, in both directions', () => {
		const rows = [row({ id: '9', agent: 'x' }), row({ id: '6', agent: 'x' })];
		expect(sortRows(rows, { column: 'agent', direction: 'asc' }).map((r) => r.task.id)).toEqual(['6', '9']);
		expect(sortRows(rows, { column: 'agent', direction: 'desc' }).map((r) => r.task.id)).toEqual(['6', '9']);
	});

	it('leaves its input in order', () => {
		const rows = [a, b];
		sortRows(rows, { column: 'id', direction: 'asc' });
		expect(rows).toEqual([a, b]);
	});
});

describe('nextSort', () => {
	it('turns the sorted column around', () => {
		expect(nextSort({ column: 'title', direction: 'asc' }, 'title')).toEqual({ column: 'title', direction: 'desc' });
		expect(nextSort({ column: 'title', direction: 'desc' }, 'title')).toEqual({ column: 'title', direction: 'asc' });
	});

	it.each([
		['title', 'asc'],
		['id', 'asc'],
		['status', 'asc'],
		['created', 'desc'],
		['updated', 'desc']
	] as [SortColumn, string][])('starts %s %s', (column, direction) => {
		expect(nextSort({ column: 'agent', direction: 'desc' }, column)).toEqual({ column, direction });
	});
});

describe('unlisted', () => {
	it("counts the tasks the board did not read, closed columns' only with closed tasks", () => {
		const b = board([summary({ status: 'BACKLOG' }), summary({ status: 'DONE' })]);
		b.columns[0].total = 5;
		columnOf(b, 'DONE').total = 8;
		expect(unlisted(b, false)).toBe(4);
		expect(unlisted(b, true)).toBe(11);
	});

	it('counts the tasks awaiting approval the board did not read, open ones', () => {
		const b = board([summary({ awaitingApproval: true })]);
		b.needsApproval.total = 3;
		expect(unlisted(b, false)).toBe(2);
	});

	it('counts the tasks being planned the board did not read', () => {
		const planning = { state: 'WAITING_FOR_SESSION' as const, reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
		const b = board([summary({ id: '1' })], [], 'gordon', [], [{ task: '1', planning }]);
		b.planningLane.total = 5;
		expect(unlisted(b, false)).toBe(4);
	});

	it('counts the blocked tasks the board did not read', () => {
		const b = board([summary({ status: 'QUEUED', openBlockers: 1 })]);
		b.blocked.total = 4;
		expect(unlisted(b, false)).toBe(3);
	});

	it('is 0 when every task was read', () => {
		expect(unlisted(board([summary()]), true)).toBe(0);
	});
});

describe('toggleColumn', () => {
	it('shows a column in its table place and hides one', () => {
		expect(toggleColumn(['title', 'updated'], 'id', true)).toEqual(['id', 'title', 'updated']);
		expect(toggleColumn(['id', 'title', 'updated'], 'updated', false)).toEqual(['id', 'title']);
	});

	it('never hides the title', () => {
		expect(toggleColumn(['id', 'title'], 'title', false)).toEqual(['id', 'title']);
	});
});

describe('parsePrefs', () => {
	it('defaults to the open tasks, most recently changed first, in every column but effort and created', () => {
		expect(parsePrefs(null)).toEqual({
			columns: ['id', 'title', 'project', 'status', 'mode', 'agent', 'parent', 'flags', 'updated'],
			sort: { column: 'updated', direction: 'desc' },
			showClosed: false
		});
	});

	it.each([null, '', 'not json', '42', 'null', '[]'])('takes the defaults from %j', (stored) => {
		expect(parsePrefs(stored)).toEqual(DEFAULT_PREFS);
	});

	it('reads stored prefs, ordering the columns and keeping the title', () => {
		const stored = JSON.stringify({
			columns: ['updated', 'id', 'nope'],
			sort: { column: 'agent', direction: 'asc' },
			showClosed: true
		});
		expect(parsePrefs(stored)).toEqual({
			columns: ['id', 'title', 'updated'],
			sort: { column: 'agent', direction: 'asc' },
			showClosed: true
		});
	});

	it.each([
		{ column: 'flags', direction: 'asc' },
		{ column: 'nope', direction: 'asc' },
		{ column: 'title', direction: 'up' },
		'title'
	])('takes the default sort for %j', (sort) => {
		expect(parsePrefs(JSON.stringify({ sort })).sort).toEqual(DEFAULT_PREFS.sort);
	});

	it('takes each malformed part from the defaults', () => {
		expect(parsePrefs(JSON.stringify({ columns: 'id', showClosed: 'yes' }))).toEqual(DEFAULT_PREFS);
	});
});

describe('loadPrefs and savePrefs', () => {
	const PREFS = { columns: ['title' as const], sort: { column: 'id' as const, direction: 'asc' as const }, showClosed: true };

	it('keeps prefs under the list key and reads them back', () => {
		const items: Record<string, string> = {};
		savePrefs(storage(items), PREFS);
		expect(JSON.parse(items[LIST_STORAGE_KEY])).toEqual(PREFS);
		expect(loadPrefs(storage(items))).toEqual(PREFS);
	});

	it('uses the defaults without a store or where it throws, and saves nothing there', () => {
		expect(loadPrefs(undefined)).toEqual(DEFAULT_PREFS);
		expect(loadPrefs(storage({}, true))).toEqual(DEFAULT_PREFS);
		const items: Record<string, string> = {};
		expect(() => savePrefs(storage(items, true), PREFS)).not.toThrow();
		expect(items).toEqual({});
		expect(() => savePrefs(undefined, PREFS)).not.toThrow();
	});
});

describe('listHref', () => {
	it.each([
		[null, '/list'],
		['gordon', '/list/gordon'],
		['a b/c', '/list/a%20b%2Fc']
	])('is the list page of %s', (project, href) => {
		expect(listHref(project)).toBe(href);
	});
});

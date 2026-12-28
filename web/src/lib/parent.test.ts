import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { summary } from './board.fixture';
import {
	childCounts,
	COLUMN_GAP,
	columnsOf,
	EXCERPT_CHARS,
	excerpt,
	graphHref,
	layout,
	loadParent,
	NODE_HEIGHT,
	NODE_WIDTH,
	nodeTone,
	overlapText,
	PARENT_QUERY,
	propose,
	ROW_GAP,
	scheduleLabel,
	scheduleText,
	type GraphEdge
} from './parent';
import type { TaskStatus } from './thread';

const task = (id: string, status: TaskStatus = 'BACKLOG') => summary({ id, title: `T${id}`, status });
const edge = (t: string, blockedBy: string): GraphEdge => ({ task: t, blockedBy });

describe('loadParent', () => {
	it('reads the graph of the task by id, and null for none', async () => {
		const sent: unknown[] = [];
		const answers = [{ taskGraph: { task: task('1'), subtasks: [], edges: [], lastMessages: [] } }, { taskGraph: null }];
		const fetchFn: Fetch = async (_input, init) => {
			sent.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: answers.shift() }), { status: 200 });
		};
		expect((await loadParent(fetchFn, '7'))?.task.id).toBe('1');
		expect(await loadParent(fetchFn, '8')).toBeNull();
		expect(sent).toEqual([
			{ query: PARENT_QUERY, variables: { id: '7' } },
			{ query: PARENT_QUERY, variables: { id: '8' } }
		]);
	});

	it.each([
		['no plan', null, null, false],
		['a plan no approval names', { revision: 2 }, null, true],
		['a plan an older approval names', { revision: 2 }, { revision: 1 }, true],
		['an approved plan', { revision: 2 }, { revision: 2 }, false]
	])("says whether the task's plan waits for a decision: %s", async (_name, plan, planApproval, pending) => {
		const fetchFn: Fetch = async () =>
			new Response(
				JSON.stringify({
					data: {
						task: { agentSubtasks: { proposals: [], wake: null }, plan, planApproval },
						taskGraph: { task: task('1'), subtasks: [], edges: [], lastMessages: [] }
					}
				}),
				{ status: 200 }
			);
		expect((await loadParent(fetchFn, '7'))?.planPending).toBe(pending);
	});

	it("reads the plan's revision and the approval's", () => {
		expect(PARENT_QUERY).toContain('plan { revision }');
		expect(PARENT_QUERY).toContain('planApproval { revision }');
	});

	it("asks each last message's reviewer, which its card names", () => {
		expect(PARENT_QUERY).toContain('lastMessages { task entry { id at source kind author reviewer detail ref body } }');
	});
});

describe('scheduleText', () => {
	const slots = (s: number, used: number) => ({ slots: s, used });
	it('says how the subtasks run and the slots in use', () => {
		expect(scheduleText({ parallel: false, slots: slots(2, 1), nodes: [] })).toBe('One subtask at a time');
		expect(scheduleText({ parallel: true, slots: slots(2, 1), nodes: [] })).toBe('Side by side · 1 of 2 slots in use');
		expect(scheduleText({ parallel: true, slots: slots(0, 4), nodes: [] })).toBe('Side by side · 4 running, no slot limit');
	});

	it('labels every scheduler state', () => {
		expect((['FINISHED', 'IN_FLIGHT', 'BLOCKED', 'CYCLE', 'READY'] as const).map(scheduleLabel)).toEqual([
			'Finished',
			'In flight',
			'Blocked',
			'On a cycle',
			'Ready'
		]);
	});
});

describe('overlapText', () => {
	it('numbers a subtask by its Gordon id', () => {
		const byId = new Map([
			['208900', summary({ id: '208900' })],
			['2', summary({ id: '2' })]
		]);
		expect(overlapText(['208900', '2'], byId)).toBe('Same files as #208900, #2');
	});
});

describe('graphHref', () => {
	it('is the task path with /graph, its id encoded', () => {
		expect(graphHref('12')).toBe('/tasks/12/graph');
		expect(graphHref('a/b')).toBe('/tasks/a%2Fb/graph');
	});
});

describe('nodeTone', () => {
	const byId = new Map([task('1', 'RUNNING'), task('2', 'DONE'), task('3', 'WONT_DO'), task('4', 'QUEUED')].map((t) => [t.id, t]));

	it.each<[string, TaskStatus, string[], string]>([
		['a running task', 'RUNNING', ['4'], 'running'],
		['an open task with an open blocker', 'BACKLOG', ['2', '4'], 'waiting'],
		['an open task whose blockers are closed', 'BACKLOG', ['2', '3'], 'idle'],
		['an open task with no blocker', 'QUEUED', [], 'idle'],
		['an open task blocked by a task not among the subtasks', 'BACKLOG', ['99'], 'idle'],
		['a closed task with an open blocker', 'DONE', ['1'], 'idle']
	])('draws %s as %s', (_name, status, blockers, want) => {
		expect(nodeTone(task('9', status), blockers, byId)).toBe(want);
	});
});

describe('columnsOf', () => {
	it('puts each task one column right of its furthest blocker', () => {
		// 1 -> 2 -> 4, 1 -> 4, 3 free, 5 -> 4 too.
		const tasks = ['1', '2', '3', '4', '5'].map((id) => task(id));
		const edges = [edge('2', '1'), edge('4', '2'), edge('4', '1'), edge('4', '5')];
		expect(Object.fromEntries(columnsOf(tasks, edges))).toEqual({ '1': 0, '2': 1, '3': 0, '4': 2, '5': 0 });
	});

	it('cuts a cycle where the walk meets it again', () => {
		const tasks = ['1', '2', '3'].map((id) => task(id));
		const edges = [edge('1', '3'), edge('2', '1'), edge('3', '2')];
		expect(Object.fromEntries(columnsOf(tasks, edges))).toEqual({ '1': 2, '2': 0, '3': 1 });
	});

	it('ignores a blocker that is not a subtask', () => {
		expect(Object.fromEntries(columnsOf([task('1')], [edge('1', '9')]))).toEqual({ '1': 0 });
	});
});

describe('layout', () => {
	const STEP_X = NODE_WIDTH + COLUMN_GAP;
	const STEP_Y = NODE_HEIGHT + ROW_GAP;

	it('places columns left to right and their tasks top down, with an edge per drawn relation', () => {
		const tasks = ['1', '2', '3'].map((id) => task(id));
		const l = layout(tasks, [edge('3', '1'), edge('3', '9')]);
		expect(l.nodes.map((n) => [n.task.id, n.x, n.y])).toEqual([
			['1', 0, 0],
			['2', 0, STEP_Y],
			['3', STEP_X, 0]
		]);
		expect(l.edges).toEqual([
			{ task: '3', blockedBy: '1', x1: NODE_WIDTH, y1: NODE_HEIGHT / 2, x2: STEP_X, y2: NODE_HEIGHT / 2 }
		]);
		expect([l.width, l.height]).toEqual([STEP_X + NODE_WIDTH, STEP_Y + NODE_HEIGHT]);
	});

	it('is empty without tasks', () => {
		expect(layout([], [])).toEqual({ nodes: [], edges: [], width: 0, height: 0 });
	});
});

describe('propose', () => {
	const edges = [edge('2', '1'), edge('3', '2')];

	it.each([
		['the same task', '2', '2', 'self'],
		['an edge already there', '2', '1', 'exists'],
		['a direct cycle', '1', '2', 'cycle'],
		['a cycle through another task', '1', '3', 'cycle'],
		['a new edge', '3', '1', 'new'],
		['a new edge from a free task', '4', '3', 'new']
	])('reads %s', (_name, t, blocker, want) => {
		expect(propose(t, blocker, edges)).toBe(want);
	});
});

describe('excerpt', () => {
	it("reduces Vikunja's HTML to its text on one line", () => {
		expect(excerpt({ source: 'vikunja', body: '<p>Done:</p><ul><li>one</li><li><b>two</b>\n</li></ul><script>x</script>' })).toBe(
			'Done: one two'
		);
	});

	it('runs inline elements on with their neighbours, keeping blocks apart', () => {
		expect(excerpt({ source: 'vikunja', body: '<p>re<b>run</b>s <code>x</code>,</p><p>then</p>' })).toBe('reruns x, then');
	});

	it("reduces a Gordon notice's HTML to its text", () => {
		expect(excerpt({ source: 'gordon', kind: 'notice', body: '<p>MERGED <a href="https://x">#1</a>.</p>' })).toBe('MERGED #1.');
	});

	it("reduces a Markdown notice to its plain text, without its marker", () => {
		expect(
			excerpt({ source: 'gordon', kind: 'notice', body: 'MERGED [\\#1 a\\_b](https://x). Run `x`:\n\n<!-- gordon:merge-steps entry=5 -->' })
		).toBe('MERGED #1 a_b. Run x:');
	});

	it("keeps a Vikunja body written as Markdown as written, on one line", () => {
		expect(excerpt({ source: 'vikunja', body: '**Done**:\n\n- one\n- <b>two</b>' })).toBe('**Done**: - one - <b>two</b>');
	});

	it("keeps GitHub's Markdown as written, on one line", () => {
		expect(excerpt({ source: 'github', body: '**ok**\n\n<p>x</p>' })).toBe('**ok** <p>x</p>');
	});

	it('cuts a long message with an ellipsis', () => {
		const long = 'é'.repeat(EXCERPT_CHARS + 1);
		expect(excerpt({ source: 'github', body: long })).toBe(`${'é'.repeat(EXCERPT_CHARS - 1)}…`);
		const exact = 'é'.repeat(EXCERPT_CHARS);
		expect(excerpt({ source: 'github', body: exact })).toBe(exact);
	});

	it('drops the space a cut ends on before the ellipsis', () => {
		const body = `${'a'.repeat(EXCERPT_CHARS - 2)} ${'b'.repeat(5)}`;
		expect(excerpt({ source: 'github', body })).toBe(`${'a'.repeat(EXCERPT_CHARS - 2)}…`);
	});
});

describe('childCounts', () => {
	it('counts each status present, the active ones first', () => {
		const tasks = [task('1', 'DONE'), task('2', 'RUNNING'), task('3', 'DONE'), task('4', 'BACKLOG')];
		expect(childCounts(tasks)).toEqual([
			{ status: 'RUNNING', count: 1 },
			{ status: 'BACKLOG', count: 1 },
			{ status: 'DONE', count: 2 }
		]);
	});

	it('counts ready to merge before review', () => {
		const tasks = [task('1', 'REVIEW'), task('2', 'READY_TO_MERGE'), task('3', 'WAITING_ON_YOU')];
		expect(childCounts(tasks)).toEqual([
			{ status: 'WAITING_ON_YOU', count: 1 },
			{ status: 'READY_TO_MERGE', count: 1 },
			{ status: 'REVIEW', count: 1 }
		]);
	});
});

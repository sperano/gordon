// The thread page's relation editor and branch-into-subtask, end to end:
// what is sent, and what the page shows as the transcript and the task's
// relations answer.
import { SEARCH_DEBOUNCE_MS } from './newtask';
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { commandKey } from './commands';
import { fakeApi } from './newtask.fixture';
import type { RelationsApi } from './relations';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Relations, Thread } from './thread';
import { entry, related, thread } from './thread.fixture';

const POLL_MS = 20;

function setup(t: Thread = thread(), set?: RelationsApi['set']) {
	const sources: FakeSource[] = [];
	const relations: RelationsApi = {
		set: set ?? vi.fn(async () => ({ task: '1', command: 'set-relation', duplicate: false })),
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
	const { api, created } = fakeApi();
	let n = 0;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	const now = { side };
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => now.side,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		defer: (render: () => void) => render(),
		commands: { sendMessage: vi.fn(), retract: vi.fn(), command: vi.fn(), setAgent: vi.fn(), setResources: vi.fn(), setAccount: vi.fn(), moveTask: vi.fn(), setMode: vi.fn(), approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn(), cancelPlanning: vi.fn(), outcome: vi.fn(async () => ({ state: 'waiting' as const })) },
		relations,
		tasks: api,
		newKey: () => `k${++n}`,
		relationPollMs: POLL_MS
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	/** The task sync read the relations back: the next read of the page's surroundings has them. */
	const synced = (r: Partial<Relations>) => {
		now.side = { ...now.side, relations: { ...now.side.relations, ...r } };
	};
	return { relations, api, created, emit, synced };
}

async function settle(ms = 0) {
	await act(() => new Promise((r) => setTimeout(r, ms + SEARCH_DEBOUNCE_MS)));
}

const header = () => within(screen.getByRole('region', { name: 'Relations' }));
const changes = () => screen.queryByRole('list', { name: 'Relation changes' });

/** Picks the first task matching text in the open adder of scope, then a kind. */
async function relate(scope: ReturnType<typeof within>, text: string, kind: string) {
	const search = scope.getByRole('searchbox', { name: 'Task to relate' });
	await fireEvent.input(search, { target: { value: text } });
	await settle();
	await fireEvent.keyDown(search, { key: 'Enter' });
	await settle();
	await fireEvent.click(scope.getByRole('button', { name: kind }));
	await settle();
}

const BLOCKED = thread({
	relations: {
		parents: [related('2', 'Parent task')],
		subtasks: [related('3', 'Child task')],
		blockedBy: [related('4', 'Blocker task')],
		blocking: [related('5', 'Held task')],
		related: [related('6', 'Cousin task')]
	}
});

describe('TaskPage relations', () => {
	it('lists every group with a remove button each', async () => {
		setup(BLOCKED);
		await settle();
		expect([...screen.getByRole('region', { name: 'Relations' }).querySelectorAll('dt')].map((d) => d.textContent)).toEqual([
			'parent', 'subtasks', 'blocked by', 'blocking', 'related'
		]);
		for (const name of ['Remove parent #2 Parent task', 'Remove subtask #3 Child task', 'Remove blocked by #4 Blocker task',
			'Remove blocking #5 Held task', 'Remove related #6 Cousin task']) {
			expect(header().getByRole('button', { name })).toBeTruthy();
		}
	});

	it('adds a relation from the header: sent, decided, accepted, then shown once read back', async () => {
		const { relations, emit, synced } = setup();
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		await relate(header(), 'upload', 'blocked by');
		expect(relations.set).toHaveBeenCalledWith('1', 'k1', 'BLOCKED_BY', '13', false);
		expect(changes()!.textContent).toContain('Add blocked by #13');
		expect(changes()!.textContent).toContain('sent · waiting for Gordon to decide');
		expect(header().queryByRole('link', { name: 'Retry the upload' })).toBeNull();
		await emit('entry', entry(50, { source: 'gordon', kind: 'command', detail: 'set-relation blocked_by 1013', key: commandKey(1001, 'k1') }));
		await settle();
		expect(changes()!.textContent).toContain('accepted · shows once Gordon applies it');
		expect(header().queryByRole('link', { name: 'Retry the upload' })).toBeNull();
		synced({ blockedBy: [related('13', 'Retry the upload')] });
		await settle(POLL_MS * 3);
		expect(header().getByRole('link', { name: 'Retry the upload' })).toBeTruthy();
		expect(changes()).toBeNull();
	});

	it('removes a relation: its button waits, and the relation goes once read back', async () => {
		const { relations, emit, synced } = setup(BLOCKED);
		await settle();
		const button = () => header().getByRole<HTMLButtonElement>('button', { name: 'Remove blocked by #4 Blocker task' });
		await fireEvent.click(button());
		await settle();
		expect(relations.set).toHaveBeenCalledWith('1', 'k1', 'BLOCKED_BY', '4', true);
		expect(button().disabled).toBe(true);
		expect(changes()!.textContent).toContain('Remove blocked by #4');
		await emit('entry', entry(50, { source: 'gordon', kind: 'command', detail: 'set-relation blocked_by 1004 remove', key: commandKey(1001, 'k1') }));
		await settle();
		expect(changes()!.textContent).toContain('accepted · goes once Gordon applies it');
		synced({ blockedBy: [] });
		await settle(POLL_MS * 3);
		expect(header().queryByRole('link', { name: 'Blocker task' })).toBeNull();
		expect(changes()).toBeNull();
	});

	it('says a cycle the worker refused, inline, until dismissed', async () => {
		const { emit } = setup();
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		await relate(header(), 'upload', 'parent');
		await emit('entry', entry(50, { source: 'gordon', kind: 'command', detail: 'set-relation parent 1013', key: commandKey(1001, 'k1') }));
		await emit('entry', entry(51, { source: 'gordon', kind: 'notice', detail: 'refused relation-cycle', key: `${commandKey(1001, 'k1')}/refused` }));
		await settle();
		expect(within(changes()!).getByRole('alert').textContent).toBe(
			'refused: it would close a cycle: the other task already depends on this one'
		);
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Dismiss' }));
		expect(changes()).toBeNull();
	});

	it('refuses in the picker what the page can see is wrong: the opposite relation, nothing sent', async () => {
		const { relations, api } = setup(BLOCKED);
		api.task.mockImplementation(async (id: string) => ({ id, project: 'gordon', title: 'Child task', status: 'BACKLOG' }));
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate another task' }));
		await relate(header(), '#3', 'parent');
		expect(header().getByRole('alert').textContent).toBe(
			"#3 is this task's subtask: it cannot also be this task's parent. Remove that relation first."
		);
		expect(relations.set).not.toHaveBeenCalled();
	});

	it('gives the focus back to its button when the picker closes', async () => {
		setup();
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		await settle();
		await fireEvent.keyDown(header().getByRole('searchbox', { name: 'Task to relate' }), { key: 'Escape' });
		await settle();
		expect(document.activeElement).toBe(header().getByRole('button', { name: 'Relate a task' }));
	});

	it('never offers the task itself', async () => {
		const { api } = setup();
		api.task.mockImplementation(async (id: string) => ({ id, project: 'gordon', title: 'Add retry', status: 'RUNNING' }));
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		const search = header().getByRole('searchbox', { name: 'Task to relate' });
		await fireEvent.input(search, { target: { value: '#1' } });
		await settle();
		expect(header().getByRole('status').textContent).toBe('No task matches.');
	});

	it('keeps a relation Gordon did not store, to send again under the same key', async () => {
		const set = vi.fn<RelationsApi['set']>().mockRejectedValueOnce(new Error('no such other task'));
		set.mockResolvedValue({ task: '1', command: 'set-relation', duplicate: false });
		setup(thread(), set);
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		await relate(header(), 'upload', 'related');
		expect(within(changes()!).getByRole('alert').textContent).toBe('not sent: no such other task');
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Retry' }));
		await settle();
		expect(set.mock.calls.map((c) => c[1])).toEqual(['k1', 'k1']);
		expect(changes()!.textContent).toContain('waiting for Gordon to decide');
	});

	it('undoes an accepted relation with its removal', async () => {
		const { relations, emit } = setup();
		await settle();
		await fireEvent.click(header().getByRole('button', { name: 'Relate a task' }));
		await relate(header(), 'upload', 'related');
		await emit('entry', entry(50, { source: 'gordon', kind: 'command', detail: 'set-relation related 1013', key: commandKey(1001, 'k1') }));
		await settle();
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Undo' }));
		await settle();
		expect(relations.set).toHaveBeenLastCalledWith('1', 'k2', 'RELATED', '13', true);
		expect(changes()!.textContent).toContain('Remove related #13');
		expect(changes()!.textContent).not.toContain('Add related #13');
	});

	it('sets a relation from the reply box’s # picker at once, the message untouched and unsent', async () => {
		const { relations } = setup();
		await settle();
		const box = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		await fireEvent.keyDown(box, { key: '#' });
		await settle();
		await relate(within(screen.getByRole('region', { name: 'Reply' })), 'upload', 'blocking');
		expect(relations.set).toHaveBeenCalledWith('1', 'k1', 'BLOCKING', '13', false);
		expect(box.value).toBe('');
		expect(changes()!.textContent).toContain('Add blocking #13');
		expect(screen.queryByRole('list', { name: 'Commands sent' })).toBeNull();
	});

	it('only reads the relations without the API', async () => {
		render(TaskPage, {
			id: '1',
			load: async () => BLOCKED,
			loadSide: async () => BLOCKED,
			loadEvents: async () => ({ events: [], next: null }),
			openSource: (url: string) => new FakeSource(url),
			defer: (render: () => void) => render()
		});
		await settle();
		expect(header().getByRole('link', { name: 'Blocker task' })).toBeTruthy();
		expect(header().queryByRole('button')).toBeNull();
	});
});

describe('TaskPage branch into subtask', () => {
	const MESSAGE = entry(31, { source: 'gordon', author: 'claude-opus', kind: 'agent_reply', body: 'Cover the backoff cap\n\nIt is never tested.' });
	const KEY = 'command/project/gordon/web-k1';

	async function open() {
		const page = setup(thread({ entries: [MESSAGE, entry(32, { kind: 'run_event', detail: 'started' })] }));
		await settle();
		const button = screen.getByRole('button', { name: 'Branch into subtask' });
		button.focus();
		await fireEvent.click(button);
		await settle();
		return page;
	}

	it('offers the branch on a message, not on an event line', async () => {
		setup(thread({ entries: [MESSAGE, entry(32, { kind: 'run_event', detail: 'started' })] }));
		await settle();
		expect(screen.getAllByRole('button', { name: 'Branch into subtask' }).length).toBe(1);
	});

	it('opens the form with the title folded into the idea field, the quote and the parent from the message, all editable', async () => {
		await open();
		const dialog = within(screen.getByRole('dialog', { name: 'Branch into a subtask' }));
		expect(dialog.getByLabelText<HTMLTextAreaElement>('Idea').value).toBe(
			'Cover the backoff cap\n\n> Cover the backoff cap\n>\n> It is never tested.\n\nBranched from a message by claude-opus in “Add retry”.\n'
		);
		expect(dialog.getByLabelText<HTMLSelectElement>('Project').value).toBe('gordon');
		expect(dialog.getByRole('list', { name: 'Parent: picked' }).textContent).toContain('#1 Add retry');
	});

	it('creates the subtask as edited, with its parent and the message it comes from, then follows it in the thread', async () => {
		const { created, emit } = await open();
		const dialog = within(screen.getByRole('dialog', { name: 'Branch into a subtask' }));
		const idea = dialog.getByLabelText<HTMLTextAreaElement>('Idea');
		await fireEvent.input(idea, { target: { value: idea.value.replace('Cover the backoff cap', 'Test the cap') } });
		await fireEvent.click(dialog.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created).toHaveLength(1);
		expect(created[0]).toMatchObject({
			key: 'k1',
			send: false,
			draft: {
				project: 'gordon',
				title: '',
				relations: [{ kind: 'PARENT', task: '1' }],
				branchedFrom: { entry: '31', parent: '1' }
			}
		});
		expect(screen.queryByRole('dialog')).toBeNull();
		const branches = () => within(screen.getByRole('list', { name: 'Subtasks branched from this message' }));
		expect(branches().getByRole('status').textContent).toBe('branching · waiting for Gordon to decide');
		await emit('entry', entry(60, { source: 'gordon', kind: 'command', detail: 'create-task', ref: 'entry/31', body: 'Test the cap', key: KEY }));
		await settle();
		expect(branches().getByRole('status').textContent).toBe('branching · Gordon is creating the subtask');
		await emit('entry', entry(61, { source: 'gordon', kind: 'subtask_event', detail: 'branched', ref: 'task/77', body: 'Test the cap', key: `${KEY}/created` }));
		await settle();
		expect(branches().getByRole('link', { name: 'Test the cap' }).getAttribute('href')).toBe('/tasks/77');
		expect(branches().queryByRole('status')).toBeNull();
	});

	it('says why a branch was refused, under its message', async () => {
		const { emit } = await open();
		await fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save for later' }));
		await settle();
		await emit('entry', entry(60, { source: 'gordon', kind: 'command', detail: 'create-task', ref: 'entry/31', body: 'Cover the backoff cap', key: KEY }));
		await emit('entry', entry(61, { source: 'gordon', kind: 'notice', detail: 'refused no-default-agent', key: `${KEY}/refused` }));
		await settle();
		const branches = within(screen.getByRole('list', { name: 'Subtasks branched from this message' }));
		expect(branches.getByRole('alert').textContent).toBe('branch refused: no-default-agent');
	});

	it('creates a plain task, with no link, once the parent is taken out of the form', async () => {
		const { created } = await open();
		const dialog = within(screen.getByRole('dialog'));
		await fireEvent.click(dialog.getByRole('button', { name: 'Remove parent #1' }));
		expect(dialog.getByRole('note').textContent).toContain('without a link from the message');
		await fireEvent.click(dialog.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created).toHaveLength(1);
		expect(screen.queryByRole('list', { name: 'Subtasks branched from this message' })).toBeNull();
	});

	it('closes on Escape without creating anything, the focus back on the button', async () => {
		const { created } = await open();
		await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
		await settle();
		expect(screen.queryByRole('dialog')).toBeNull();
		expect(created).toHaveLength(0);
		expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Branch into subtask' }));
	});

	it('shows the branches the thread already records when the page is read', async () => {
		setup(
			thread({
				entries: [
					MESSAGE,
					entry(60, { source: 'gordon', kind: 'command', detail: 'create-task', ref: 'entry/31', body: 'Test the cap', key: KEY }),
					entry(61, { source: 'gordon', kind: 'subtask_event', detail: 'branched', ref: 'task/77', body: 'Test the cap', key: `${KEY}/created` })
				]
			})
		);
		await settle();
		const links = screen.getAllByRole('link', { name: 'Test the cap' });
		expect(links.map((l) => l.getAttribute('href'))).toEqual(['/tasks/77', '/tasks/77']);
	});
});

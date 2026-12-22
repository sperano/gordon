// The graph editor on its own: the relation form it opens, the commands it
// sends, what it shows of each until the graph draws it, and the polls
// that follow them.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { summary } from './board.fixture';
import { UNKNOWN_OUTCOME_TEXT, type Outcome } from './commands';
import GraphEditor from './GraphEditor.svelte';
import type { TaskGraph } from './parent';
import type { RelationsApi } from './relations';

const POLL_MS = 20;
/** The outcome poll's limit in the tests: three visible ticks. */
const LIMIT_MS = POLL_MS * 3;

const PARENT = summary({ id: '10', title: 'Ingest reliability', status: 'RUNNING' });
const RETRY = summary({ id: '11', title: 'Add retry', status: 'RUNNING' });
const METRICS = summary({ id: '12', title: 'Metrics endpoint', status: 'DONE' });
const PANEL = summary({ id: '13', title: 'Grafana panel', status: 'BACKLOG' });

/** Panel waits for Metrics. */
const GRAPH: TaskGraph = {
	task: PARENT,
	subtasks: [RETRY, METRICS, PANEL],
	edges: [{ task: '13', blockedBy: '12' }],
	lastMessages: [],
	schedule: { parallel: false, slots: { slots: 0, used: 0 }, nodes: [] }
};

function setup(over: { graph?: TaskGraph; api?: RelationsApi | null; outcome?: Outcome } = {}) {
	const state = { outcome: over.outcome ?? ({ state: 'waiting' } as Outcome), byKey: {} as Record<string, Outcome> };
	const api = {
		set: vi.fn<RelationsApi['set']>(async () => ({ task: '1', command: 'set-relation', duplicate: false })),
		outcome: vi.fn<RelationsApi['outcome']>(async (_task, key) => state.byKey[key] ?? state.outcome)
	};
	const onrefresh = vi.fn<() => void>();
	let n = 0;
	const props = {
		graph: over.graph ?? GRAPH,
		api: over.api === null ? undefined : (over.api ?? api),
		newKey: () => `k${++n}`,
		onrefresh,
		outcomePollMs: POLL_MS,
		outcomePollLimitMs: LIMIT_MS,
		relationPollMs: POLL_MS
	};
	const view = render(GraphEditor, props);
	return { api, state, onrefresh, ...view };
}

/** Lets ms pass on the fake clock. */
async function settle(ms = 0) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

const form = () => within(screen.getByRole('form', { name: 'Relate two subtasks' }));
const save = () => form().getByRole<HTMLButtonElement>('button', { name: 'Save relation' });
const changes = () => screen.queryByRole('list', { name: 'Relation changes' });
const relateButton = (id: string, title: string) => screen.getByRole('button', { name: `Relate #${id} ${title} to another subtask` });

function node(title: string) {
	return within(screen.getByRole('list', { name: 'Dependency graph' })).getByRole('link', { name: title }).closest('li')!;
}

async function drop(from: string, to: string) {
	await fireEvent.dragStart(node(from));
	await fireEvent.dragOver(node(to));
	await fireEvent.drop(node(to));
	await settle();
}

/** Proposes Panel blocked by Retry (no such edge yet) from the form and saves it. */
async function saveRetryBlocksPanel() {
	await drop('Grafana panel', 'Add retry');
	await fireEvent.click(save());
	await settle();
}

describe('GraphEditor read-only', () => {
	it('draws the graph with the plain hint, and offers no write', () => {
		setup({ api: null });
		expect(document.querySelector('p.hint')!.textContent!.replace(/\s+/g, ' ').trim()).toBe(
			'An arrow goes from a blocker to the task it holds back; a subtask without one starts by itself.'
		);
		expect(screen.queryByRole('button', { name: /^Relate / })).toBeNull();
		expect(screen.queryByRole('list', { name: 'Blocked-by relations' })).toBeNull();
		expect(screen.queryByRole('list', { name: 'Relation changes' })).toBeNull();
		expect(document.querySelector('[data-edge="13<12"]')).not.toBeNull();
	});

	it('does not open the form on a drop', async () => {
		setup({ api: null });
		await drop('Grafana panel', 'Add retry');
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
	});
});

describe('GraphEditor form', () => {
	it('adds the editing sentence to the hint', () => {
		setup();
		const hint = document.querySelector('p.hint')!.textContent!.replace(/\s+/g, ' ');
		expect(hint).toContain("Drag a node onto another, or use a node's Relate button, to relate the two: nothing is saved before you confirm.");
		expect(hint).toContain('A dashed arrow is saved and waits for Gordon to apply it.');
	});

	it('shows no form until one is proposed', () => {
		setup();
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
	});

	it('opens the form from a node’s Relate button with that task and no other chosen', async () => {
		const { api } = setup();
		await fireEvent.click(relateButton('11', 'Add retry'));
		await settle();
		expect(form().getByLabelText<HTMLSelectElement>('Task').value).toBe('11');
		expect(form().getByLabelText<HTMLSelectElement>('Other task').value).toBe('');
		expect(form().getByLabelText<HTMLSelectElement>('Relation').value).toBe('BLOCKED_BY');
		expect(form().getByText('Pick the other task.')).toBeTruthy();
		expect(save().disabled).toBe(true);
		expect(api.set).not.toHaveBeenCalled();
	});

	it('opens the form from a drop with both tasks chosen, and says what would be saved', async () => {
		setup();
		await drop('Grafana panel', 'Add retry');
		expect(form().getByLabelText<HTMLSelectElement>('Task').value).toBe('13');
		expect(form().getByLabelText<HTMLSelectElement>('Other task').value).toBe('11');
		expect(form().getByRole('status').textContent).toBe('Save: “Grafana panel” waits for “Add retry”?');
		expect(save().disabled).toBe(false);
	});

	it('cancels with its button without sending, and Escape does the same', async () => {
		const { api } = setup();
		await drop('Grafana panel', 'Add retry');
		await fireEvent.click(form().getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
		await fireEvent.click(relateButton('11', 'Add retry'));
		await fireEvent.keyDown(form().getByLabelText('Other task'), { key: 'Escape' });
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
		expect(api.set).not.toHaveBeenCalled();
	});

	it('opens a fresh form for each proposal', async () => {
		setup();
		await drop('Grafana panel', 'Add retry');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		await fireEvent.click(form().getByRole('button', { name: 'Cancel' }));
		await fireEvent.click(relateButton('12', 'Metrics endpoint'));
		expect(form().getByLabelText<HTMLSelectElement>('Task').value).toBe('12');
		expect(form().getByLabelText<HTMLSelectElement>('Relation').value).toBe('BLOCKED_BY');
	});

	it('refuses a relation to itself, a repeated edge and a cycle, and sends nothing', async () => {
		const { api } = setup();
		await fireEvent.click(relateButton('11', 'Add retry'));
		// Other task never lists the task itself: the task is changed to the other one picked.
		await fireEvent.change(form().getByLabelText('Other task'), { target: { value: '12' } });
		await fireEvent.change(form().getByLabelText('Task'), { target: { value: '12' } });
		expect(form().getByRole('alert').textContent).toBe('A task cannot relate to itself.');
		expect(save().disabled).toBe(true);
		await fireEvent.change(form().getByLabelText('Task'), { target: { value: '13' } });
		await fireEvent.change(form().getByLabelText('Other task'), { target: { value: '12' } });
		expect(form().getByRole('alert').textContent).toBe('“Grafana panel” already waits for “Metrics endpoint”.');
		expect(save().disabled).toBe(true);
		await fireEvent.change(form().getByLabelText('Task'), { target: { value: '12' } });
		await fireEvent.change(form().getByLabelText('Other task'), { target: { value: '13' } });
		expect(form().getByRole('alert').textContent).toBe(
			'“Metrics endpoint” cannot wait for “Grafana panel”: “Grafana panel” already waits for it. That would close a cycle.'
		);
		await fireEvent.submit(screen.getByRole('form', { name: 'Relate two subtasks' }));
		expect(api.set).not.toHaveBeenCalled();
		expect(screen.getByRole('form', { name: 'Relate two subtasks' })).toBeTruthy();
	});

	it('allows a kind other than blocked by on an edge already drawn', async () => {
		setup();
		await drop('Grafana panel', 'Metrics endpoint');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		expect(form().getByRole('status').textContent).toBe('Save: “Grafana panel” and “Metrics endpoint” are related?');
		expect(save().disabled).toBe(false);
	});
});

describe('GraphEditor commands', () => {
	it('sends the proposal under a fresh key on confirmation, and closes the form', async () => {
		const { api } = setup();
		await saveRetryBlocksPanel();
		expect(api.set).toHaveBeenCalledTimes(1);
		expect(api.set).toHaveBeenCalledWith('13', 'k1', 'BLOCKED_BY', '11', false);
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
		const row = changes()!;
		expect(within(row).getByRole('listitem').querySelector('strong')!.textContent).toBe('“Grafana panel” waits for “Add retry”');
		expect(within(row).getByRole('status').textContent).toBe('sent · waiting for Gordon to decide');
	});

	it('sends the kind chosen: a parent relation', async () => {
		const { api } = setup();
		await drop('Grafana panel', 'Add retry');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'PARENT' } });
		await fireEvent.click(save());
		await settle();
		expect(api.set).toHaveBeenCalledWith('13', 'k1', 'PARENT', '11', false);
		expect(changes()!.textContent).toContain('“Add retry” is the parent of “Grafana panel”');
	});

	it('shows the rejection of a send as not sent, and retries under the same key', async () => {
		const set = vi.fn<RelationsApi['set']>().mockRejectedValueOnce(new Error('no such other task'));
		set.mockResolvedValue({ task: '13', command: 'set-relation', duplicate: false });
		setup({ api: { set, outcome: async () => ({ state: 'waiting' }) } });
		await saveRetryBlocksPanel();
		expect(within(changes()!).getByRole('alert').textContent).toBe('not sent: no such other task');
		expect(document.querySelector('[data-pending]')).toBeNull();
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Retry' }));
		await settle();
		expect(set.mock.calls).toEqual([
			['13', 'k1', 'BLOCKED_BY', '11', false],
			['13', 'k1', 'BLOCKED_BY', '11', false]
		]);
		expect(changes()!.textContent).toContain('sent · waiting for Gordon to decide');
	});

	it('dismisses a failed send', async () => {
		const set = vi.fn<RelationsApi['set']>().mockRejectedValue(new Error('boom'));
		setup({ api: { set, outcome: async () => ({ state: 'waiting' }) } });
		await saveRetryBlocksPanel();
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Dismiss' }));
		expect(changes()).toBeNull();
	});

	it('does not send a relation again while its earlier change is undecided', async () => {
		const { api } = setup();
		await saveRetryBlocksPanel();
		await saveRetryBlocksPanel();
		expect(api.set).toHaveBeenCalledTimes(1);
		expect(within(changes()!).getAllByRole('listitem')).toHaveLength(1);
	});

	it('replaces a decided change of the relation with the new one', async () => {
		const { api, state } = setup();
		state.outcome = { state: 'refused', unchanged: false, reason: 'task-done' };
		await saveRetryBlocksPanel();
		await settle(POLL_MS * 3);
		expect(within(changes()!).getByRole('alert').textContent).toBe('refused: the task is done');
		state.outcome = { state: 'waiting' };
		await saveRetryBlocksPanel();
		expect(api.set).toHaveBeenLastCalledWith('13', 'k2', 'BLOCKED_BY', '11', false);
		const items = within(changes()!).getAllByRole('listitem');
		expect(items).toHaveLength(1);
		expect(items[0].textContent).toContain('sent · waiting for Gordon to decide');
	});

	it('says a failed command with its reason', async () => {
		const { state } = setup();
		state.outcome = { state: 'failed', reason: 'github exploded' };
		await saveRetryBlocksPanel();
		await settle(POLL_MS * 3);
		expect(within(changes()!).getByRole('alert').textContent).toBe('failed: github exploded');
	});

	it('draws an in-flight blocked-by add dashed, but not a related one or a removal', async () => {
		setup();
		await saveRetryBlocksPanel();
		expect(document.querySelector('[data-pending="13<11"]')).not.toBeNull();
		await drop('Grafana panel', 'Metrics endpoint');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		await fireEvent.click(save());
		await settle();
		const removal = within(screen.getByRole('list', { name: 'Blocked-by relations' }));
		await fireEvent.click(removal.getByRole('button', { name: 'Remove: #13 waits for #12' }));
		await settle();
		expect([...document.querySelectorAll('[data-pending]')].map((e) => e.getAttribute('data-pending'))).toEqual(['13<11']);
	});

	it('undoes an accepted related change with its removal', async () => {
		const { api, state } = setup();
		state.outcome = { state: 'recorded' };
		await drop('Grafana panel', 'Add retry');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		await fireEvent.click(save());
		await settle(POLL_MS * 3);
		expect(changes()!.textContent).toContain('accepted · shows once Gordon applies it');
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Undo' }));
		await settle();
		expect(api.set).toHaveBeenLastCalledWith('13', 'k2', 'RELATED', '11', true);
		expect(changes()!.textContent).toContain('Remove: “Grafana panel” and “Add retry” are related');
	});
});

describe('GraphEditor edges list', () => {
	it('names the one relation in the singular and lists it', () => {
		setup();
		expect(document.querySelector('.edges summary')!.textContent).toBe('1 blocked-by relation');
		expect(document.querySelector('.edges li span')!.textContent).toBe('#13 Grafana panel waits for #12 Metrics endpoint');
	});

	it('names several in the plural', () => {
		setup({ graph: { ...GRAPH, edges: [...GRAPH.edges, { task: '12', blockedBy: '11' }] } });
		expect(document.querySelector('.edges summary')!.textContent).toBe('2 blocked-by relations');
	});

	it('leaves an edge to a task that is not a subtask out of the list', () => {
		setup({ graph: { ...GRAPH, edges: [...GRAPH.edges, { task: '13', blockedBy: '99' }] } });
		expect(document.querySelector('.edges summary')!.textContent).toBe('1 blocked-by relation');
	});

	it('has no list without a drawn edge', () => {
		setup({ graph: { ...GRAPH, edges: [] } });
		expect(document.querySelector('.edges')).toBeNull();
	});

	it('removes an edge: sends its removal and shows it', async () => {
		const { api } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Remove: #13 waits for #12' }));
		await settle();
		expect(api.set).toHaveBeenCalledWith('13', 'k1', 'BLOCKED_BY', '12', true);
		expect(changes()!.textContent).toContain('Remove: “Grafana panel” waits for “Metrics endpoint”');
	});
});

describe('GraphEditor polls', () => {
	it('asks what became of a command and reads the graph again when it is decided', async () => {
		const { api, state, onrefresh } = setup();
		await saveRetryBlocksPanel();
		expect(onrefresh).not.toHaveBeenCalled();
		state.outcome = { state: 'recorded' };
		// One outcome tick: the decision reads the graph once, before the
		// accepted edge's own reads start.
		await settle(POLL_MS);
		expect(api.outcome.mock.calls).toEqual([['13', 'k1']]);
		expect(changes()!.textContent).toContain('accepted · shows once Gordon applies it');
		expect(onrefresh).toHaveBeenCalledTimes(1);
	});

	it('keeps reading the graph while an accepted blocked-by edge is not drawn', async () => {
		const { state, onrefresh } = setup();
		state.outcome = { state: 'recorded' };
		await saveRetryBlocksPanel();
		await settle(POLL_MS * 2);
		onrefresh.mockClear();
		await settle(POLL_MS * 3);
		expect(onrefresh).toHaveBeenCalledTimes(3);
	});

	it('does not read the graph again for an accepted related change', async () => {
		const { state, onrefresh } = setup();
		state.outcome = { state: 'recorded' };
		await drop('Grafana panel', 'Add retry');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		await fireEvent.click(save());
		await settle(POLL_MS * 2);
		onrefresh.mockClear();
		await settle(POLL_MS * 4);
		expect(onrefresh).not.toHaveBeenCalled();
	});

	it('stops asking while the page is hidden', async () => {
		const { api } = setup();
		await saveRetryBlocksPanel();
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		await settle(POLL_MS * 4);
		expect(api.outcome).not.toHaveBeenCalled();
		hidden.mockRestore();
	});

	it('does not read the graph while hidden, even for an accepted edge', async () => {
		const { state, onrefresh } = setup();
		state.outcome = { state: 'recorded' };
		await saveRetryBlocksPanel();
		await settle(POLL_MS * 2);
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		onrefresh.mockClear();
		await settle(POLL_MS * 4);
		expect(onrefresh).not.toHaveBeenCalled();
		hidden.mockRestore();
	});

	it('shows a command still waiting at the poll limit as unknown', async () => {
		const { api } = setup();
		await settle();
		await saveRetryBlocksPanel();
		await settle(LIMIT_MS + POLL_MS / 2);
		expect(api.outcome).toHaveBeenCalledTimes(3);
		expect(within(changes()!).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
	});

	it('drops the change once the graph draws its edge', async () => {
		const { state, rerender } = setup();
		state.outcome = { state: 'recorded' };
		await saveRetryBlocksPanel();
		await settle(POLL_MS * 2);
		expect(changes()).not.toBeNull();
		await rerender({ graph: { ...GRAPH, edges: [...GRAPH.edges, { task: '13', blockedBy: '11' }] } });
		await settle();
		expect(changes()).toBeNull();
		expect(document.querySelector('[data-edge="13<11"]')).not.toBeNull();
		expect(document.querySelector('[data-pending]')).toBeNull();
	});

	it('drops a removal once the graph no longer draws the edge', async () => {
		const { state, rerender } = setup();
		state.outcome = { state: 'recorded' };
		await fireEvent.click(screen.getByRole('button', { name: 'Remove: #13 waits for #12' }));
		await settle(POLL_MS * 2);
		expect(changes()!.textContent).toContain('accepted · goes once Gordon applies it');
		await rerender({ graph: { ...GRAPH, edges: [] } });
		await settle();
		expect(changes()).toBeNull();
	});
});

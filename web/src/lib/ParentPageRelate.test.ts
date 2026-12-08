// The graph page's writes: a drop or the Relate button proposes a
// relation, confirmed before it is sent, then followed until its edge is
// read back.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { summary } from './board.fixture';
import { UNKNOWN_OUTCOME_TEXT, type Outcome } from './commands';
import ParentPage from './ParentPage.svelte';
import type { TaskGraph } from './parent';
import type { RelationsApi } from './relations';

const POLL_MS = 20;
/** The outcome poll's limit in the tests: three visible ticks. */
const LIMIT_MS = POLL_MS * 3;

const PARENT = summary({ id: '10', vikunjaId: 110, title: 'Ingest reliability', status: 'RUNNING' });
const RETRY = summary({ id: '11', vikunjaId: 111, title: 'Add retry', status: 'RUNNING' });
const METRICS = summary({ id: '12', vikunjaId: 112, title: 'Metrics endpoint', status: 'DONE' });
const PANEL = summary({ id: '13', vikunjaId: 113, title: 'Grafana panel', status: 'BACKLOG' });
const RUNBOOK = summary({ id: '14', vikunjaId: 114, title: 'Runbook page', status: 'BACKLOG' });

/** Panel waits for Metrics; Runbook waits for Retry and for Panel. */
const GRAPH: TaskGraph = {
	task: PARENT,
	subtasks: [RETRY, METRICS, PANEL, RUNBOOK],
	edges: [
		{ task: '13', blockedBy: '12' },
		{ task: '14', blockedBy: '11' },
		{ task: '14', blockedBy: '13' }
	],
	lastMessages: [],
	schedule: {
		parallel: false,
		slots: { slots: 0, used: 1 },
		nodes: [
			{ task: '11', state: 'IN_FLIGHT', waitingOn: [], overlapsWith: [] },
			{ task: '12', state: 'FINISHED', waitingOn: [], overlapsWith: [] },
			{ task: '13', state: 'READY', waitingOn: [], overlapsWith: [] },
			{ task: '14', state: 'BLOCKED', waitingOn: ['11', '13'], overlapsWith: [] }
		]
	}
};

function setup() {
	const state: { graph: TaskGraph; outcome: Outcome; byKey: Record<string, Outcome> } = {
		graph: GRAPH,
		outcome: { state: 'waiting' },
		byKey: {}
	};
	const relations = {
		set: vi.fn<RelationsApi['set']>(async () => ({ task: '1', command: 'set-relation', duplicate: false })),
		outcome: vi.fn<RelationsApi['outcome']>(async (_task, key) => state.byKey[key] ?? state.outcome)
	};
	let n = 0;
	render(ParentPage, {
		id: '10',
		load: async () => state.graph,
		now: () => 0,
		refreshMs: 60_000,
		relations,
		newKey: () => `k${++n}`,
		outcomePollMs: POLL_MS,
		outcomePollLimitMs: LIMIT_MS,
		relationPollMs: POLL_MS
	});
	return { relations, state };
}

/** Lets ms pass: on the fake clock when a test turned it on. */
async function settle(ms = 0) {
	await act(() => (vi.isFakeTimers() ? vi.advanceTimersByTimeAsync(ms) : new Promise((r) => setTimeout(r, ms))));
}

afterEach(() => {
	vi.useRealTimers();
});

function node(title: string) {
	return within(screen.getByRole('list', { name: 'Dependency graph' })).getByRole('link', { name: title }).closest('li')!;
}

async function drop(from: string, to: string) {
	await fireEvent.dragStart(node(from));
	await fireEvent.dragOver(node(to));
	await fireEvent.drop(node(to));
	await settle();
}

const form = () => within(screen.getByRole('form', { name: 'Relate two subtasks' }));
const save = () => form().getByRole<HTMLButtonElement>('button', { name: 'Save relation' });
const changes = () => screen.queryByRole('list', { name: 'Relation changes' });

describe('ParentPage relations', () => {
	it('asks before it saves a drop: the sentence, blocked by as the kind, nothing sent', async () => {
		const { relations } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		expect(form().getByRole('status').textContent).toBe('Save: “Runbook page” waits for “Metrics endpoint”?');
		expect(form().getByLabelText<HTMLSelectElement>('Relation').value).toBe('BLOCKED_BY');
		expect(document.activeElement).toBe(form().getByLabelText('Relation'));
		expect(relations.set).not.toHaveBeenCalled();
		await fireEvent.click(form().getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
		expect(relations.set).not.toHaveBeenCalled();
	});

	it('saves on confirmation, draws the edge dashed, and solid once it is read back', async () => {
		const { relations, state } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle();
		expect(relations.set).toHaveBeenCalledWith('14', 'k1', 'BLOCKED_BY', '12', false);
		expect(document.querySelector('[data-pending="14<12"]')).not.toBeNull();
		expect(changes()!.textContent).toContain('“Runbook page” waits for “Metrics endpoint”');
		expect(changes()!.textContent).toContain('sent · waiting for Gordon to decide');
		state.outcome = { state: 'recorded' };
		await settle(POLL_MS * 3);
		expect(relations.outcome).toHaveBeenCalledWith('14', 'k1');
		expect(changes()!.textContent).toContain('accepted · shows once Gordon reads the task back from Vikunja');
		expect(document.querySelector('[data-edge="14<12"]')).toBeNull();
		state.graph = { ...GRAPH, edges: [...GRAPH.edges, { task: '14', blockedBy: '12' }] };
		await settle(POLL_MS * 3);
		expect(document.querySelector('[data-edge="14<12"]')).not.toBeNull();
		expect(document.querySelector('[data-pending="14<12"]')).toBeNull();
		expect(changes()).toBeNull();
	});

	it('undoes an accepted relation with its removal', async () => {
		const { relations, state } = setup();
		state.outcome = { state: 'recorded' };
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle(POLL_MS * 3);
		await fireEvent.click(within(changes()!).getByRole('button', { name: 'Undo' }));
		await settle();
		expect(relations.set).toHaveBeenLastCalledWith('14', 'k2', 'BLOCKED_BY', '12', true);
		expect(changes()!.textContent).toContain('Remove: “Runbook page” waits for “Metrics endpoint”');
	});

	it('refuses a cycle and an edge already there before anything is sent', async () => {
		const { relations } = setup();
		await settle();
		await drop('Add retry', 'Runbook page');
		expect(form().getByRole('alert').textContent).toBe(
			'“Add retry” cannot wait for “Runbook page”: “Runbook page” already waits for it. That would close a cycle.'
		);
		expect(save().disabled).toBe(true);
		await drop('Grafana panel', 'Metrics endpoint');
		expect(form().getByRole('alert').textContent).toBe('“Grafana panel” already waits for “Metrics endpoint”.');
		expect(save().disabled).toBe(true);
		await fireEvent.submit(screen.getByRole('form', { name: 'Relate two subtasks' }));
		expect(relations.set).not.toHaveBeenCalled();
	});

	it('says the cycle the worker refused', async () => {
		const { state } = setup();
		state.outcome = { state: 'refused', unchanged: false, reason: 'relation-cycle' };
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'PARENT' } });
		expect(form().getByRole('status').textContent).toBe('Save: “Metrics endpoint” is the parent of “Runbook page”?');
		await fireEvent.click(save());
		await settle(POLL_MS * 3);
		expect(within(changes()!).getByRole('alert').textContent).toBe(
			'refused: it would close a cycle: the other task already depends on this one'
		);
		expect(document.querySelector('[data-pending]')).toBeNull();
	});

	it('relates from the keyboard: a node’s Relate button, the other task and the kind from lists', async () => {
		const { relations } = setup();
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Relate #111 Add retry to another subtask' }));
		await settle();
		expect(document.activeElement).toBe(form().getByLabelText('Other task'));
		expect(save().disabled).toBe(true);
		expect(form().getByLabelText<HTMLSelectElement>('Task').value).toBe('11');
		expect([...form().getByLabelText<HTMLSelectElement>('Other task').options].map((o) => o.value)).toEqual(['', '12', '13', '14']);
		await fireEvent.change(form().getByLabelText('Other task'), { target: { value: '12' } });
		await fireEvent.change(form().getByLabelText('Relation'), { target: { value: 'RELATED' } });
		expect(form().getByRole('status').textContent).toBe('Save: “Add retry” and “Metrics endpoint” are related?');
		await fireEvent.click(save());
		await settle();
		expect(relations.set).toHaveBeenCalledWith('11', 'k1', 'RELATED', '12', false);
		expect(document.querySelector('[data-pending]')).toBeNull();
	});

	it('closes the form on Escape', async () => {
		setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.keyDown(form().getByLabelText('Relation'), { key: 'Escape' });
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
	});

	it('removes a drawn edge from the list under the graph', async () => {
		const { relations } = setup();
		await settle();
		const list = within(screen.getByRole('list', { name: 'Blocked-by relations' }));
		expect(list.getAllByRole('listitem').map((li) => li.querySelector('span')!.textContent)).toEqual([
			'#113 Grafana panel waits for #112 Metrics endpoint',
			'#114 Runbook page waits for #111 Add retry',
			'#114 Runbook page waits for #113 Grafana panel'
		]);
		await fireEvent.click(list.getByRole('button', { name: 'Remove: #113 waits for #112' }));
		await settle();
		expect(relations.set).toHaveBeenCalledWith('13', 'k1', 'BLOCKED_BY', '12', true);
		expect(changes()!.textContent).toContain('Remove: “Grafana panel” waits for “Metrics endpoint”');
	});

	it('skips the outcome poll while the page is hidden', async () => {
		const { relations } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle();
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		await settle(POLL_MS * 4);
		expect(relations.outcome).not.toHaveBeenCalled();
		hidden.mockRestore();
		await settle(POLL_MS * 3);
		expect(relations.outcome).toHaveBeenCalledWith('14', 'k1');
	});

	it('shows a change still waiting at the poll limit as unknown, and stops asking', async () => {
		vi.useFakeTimers();
		const { relations } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle(LIMIT_MS + POLL_MS / 2);
		expect(relations.outcome).toHaveBeenCalledTimes(3);
		const row = within(changes()!);
		expect(row.getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		expect(row.queryByText(/accepted/)).toBeNull();
		await settle(POLL_MS * 3);
		expect(relations.outcome).toHaveBeenCalledTimes(3);
		await fireEvent.click(row.getByRole('button', { name: 'Dismiss' }));
		expect(changes()).toBeNull();
	});

	it('settles the answer the last read gives at the limit, not unknown', async () => {
		vi.useFakeTimers();
		const { relations, state } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle(POLL_MS * 2 + POLL_MS / 2);
		expect(relations.outcome).toHaveBeenCalledTimes(2);
		state.outcome = { state: 'recorded' };
		await settle(POLL_MS);
		expect(changes()!.textContent).toContain('accepted · shows once Gordon reads the task back from Vikunja');
		expect(changes()!.textContent).not.toContain(UNKNOWN_OUTCOME_TEXT);
	});

	it('counts only visible time toward the poll limit', async () => {
		vi.useFakeTimers();
		const { relations } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await settle();
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		await settle(LIMIT_MS * 3);
		hidden.mockRestore();
		await settle(POLL_MS + POLL_MS / 2);
		expect(relations.outcome).toHaveBeenCalledTimes(1);
		expect(changes()!.textContent).toContain('sent · waiting for Gordon to decide');
	});

	it('keeps a waiting change’s poll limit when another change is decided', async () => {
		vi.useFakeTimers();
		const { relations, state } = setup();
		await settle();
		await drop('Runbook page', 'Metrics endpoint');
		await fireEvent.click(save());
		await drop('Grafana panel', 'Add retry');
		await fireEvent.click(save());
		await settle(POLL_MS + POLL_MS / 2);
		state.byKey.k1 = { state: 'recorded' };
		await settle(LIMIT_MS - POLL_MS);
		const asked = (key: string) => relations.outcome.mock.calls.filter((c) => c[1] === key).length;
		expect(asked('k1')).toBe(2);
		expect(asked('k2')).toBe(3);
		expect(changes()!.textContent).toContain(UNKNOWN_OUTCOME_TEXT);
		await settle(POLL_MS * 3);
		expect(asked('k2')).toBe(3);
	});
});

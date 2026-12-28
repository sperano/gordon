import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ParentPage from './ParentPage.svelte';
import { summary } from './board.fixture';
import type { Outcome } from './commands';
import type { TaskGraph } from './parent';
import { entry } from './thread.fixture';

const NOW = Date.parse('2026-12-06T12:00:00Z');
const REFRESH = 1000;

const PARENT = summary({ id: '10', title: 'Ingest reliability', status: 'RUNNING', project: 'courge' });
const RETRY = summary({ id: '11', title: 'Add retry', status: 'RUNNING' });
const METRICS = summary({ id: '12', title: 'Metrics endpoint', status: 'DONE' });
const PANEL = summary({ id: '13', title: 'Grafana panel', status: 'BACKLOG' });
const RUNBOOK = summary({ id: '14', title: 'Runbook page', status: 'BACKLOG' });

const GRAPH: TaskGraph = {
	task: PARENT,
	subtasks: [RETRY, METRICS, PANEL, RUNBOOK],
	edges: [
		{ task: '13', blockedBy: '12' },
		{ task: '14', blockedBy: '11' },
		{ task: '14', blockedBy: '13' }
	],
	lastMessages: [
		{ task: '11', entry: entry(5, { author: 'claude-opus', kind: 'agent_reply', at: '2026-12-06T11:48:00Z', body: '<p>adding <b>retries</b></p>' }) },
		{ task: '12', entry: entry(6, { source: 'github', author: 'octo', kind: 'comment', at: '2026-12-06T09:00:00Z', body: 'merged' }) },
		{
			task: '14',
			entry: entry(7, { source: 'github', author: 'gordon-cole-ai[bot]', reviewer: 'review/pr-challenger', kind: 'agent_reply', at: '2026-12-06T09:00:00Z', body: 'nit' })
		}
	],
	schedule: {
		parallel: true,
		slots: { slots: 3, used: 1 },
		nodes: [
			{ task: '11', state: 'IN_FLIGHT', waitingOn: [], overlapsWith: ['14'] },
			{ task: '12', state: 'FINISHED', waitingOn: [], overlapsWith: [] },
			{ task: '13', state: 'READY', waitingOn: [], overlapsWith: [] },
			{ task: '14', state: 'BLOCKED', waitingOn: ['11', '13'], overlapsWith: ['11'] }
		]
	}
};

function loader(...answers: (TaskGraph | null | Error)[]) {
	return vi.fn(async (_id: string) => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

let visibility: DocumentVisibilityState = 'visible';

beforeEach(() => {
	vi.useFakeTimers();
	visibility = 'visible';
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility });
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle() {
	await act(() => vi.advanceTimersByTimeAsync(0));
}

function renderPage(load = loader(GRAPH), onproject?: (project: string) => void) {
	const r = render(ParentPage, { id: '10', load, now: () => NOW, refreshMs: REFRESH, onproject });
	return { load, ...r };
}

function graphNode(title: string) {
	return within(screen.getByRole('list', { name: 'Dependency graph' })).getByRole('link', { name: title }).closest('li')!;
}

function childCard(title: string) {
	const region = screen.getByRole('region', { name: 'Subtasks' });
	return within(region).getByRole('link', { name: title }).closest('li')!;
}

describe('ParentPage', () => {
	it('heads the page with the parent, its counts and a link to its thread', async () => {
		const onproject = vi.fn();
		renderPage(loader(GRAPH), onproject);
		await settle();
		expect(onproject).toHaveBeenCalledWith('courge');
		const head = screen.getByRole('heading', { level: 2 });
		expect(head.textContent).toBe('#10 Ingest reliability');
		const facts = head.nextElementSibling!;
		expect([...facts.children].map((c) => c.textContent?.trim())).toEqual([
			'running',
			'courge',
			'4 subtasks',
			'1 running',
			'2 backlog',
			'1 done',
			'Side by side · 1 of 3 slots in use',
			'Open the thread'
		]);
		expect(screen.getByRole('link', { name: 'Open the thread' }).getAttribute('href')).toBe('/tasks/10');
		expect(document.title).toBe('Ingest reliability · gordon');
	});

	it('draws each subtask as a node with its tone and blockers, and an arrow per edge', async () => {
		const { container } = renderPage();
		await settle();
		const nodes = [RETRY, METRICS, PANEL, RUNBOOK].map((t) => graphNode(t.title));
		expect(nodes.map((n) => [n.dataset.tone, n.querySelector('.meta')?.textContent])).toEqual([
			['running', 'starts by itself'],
			['idle', 'starts by itself'],
			['idle', 'blocked by #12'],
			['waiting', 'blocked by #11, #13']
		]);
		expect(nodes.map((n) => [n.style.left, n.style.top])).toEqual([
			['0px', '0px'],
			['0px', '136px'],
			['312px', '0px'],
			['624px', '0px']
		]);
		// Blocker's right side to the task's left side, at the nodes' middle
		// height; the bend is half the gap, at least a quarter node wide.
		const edges = [...container.querySelectorAll('path[data-edge]')];
		expect(edges.map((p) => [p.getAttribute('data-edge'), p.getAttribute('d')])).toEqual([
			['13<12', 'M 240 192 C 300 192, 252 56, 312 56'],
			['14<11', 'M 240 56 C 432 56, 432 56, 624 56'],
			['14<13', 'M 552 56 C 612 56, 564 56, 624 56']
		]);
		expect(graphNode('Add retry').querySelector('a')?.getAttribute('href')).toBe('/tasks/11');
	});

	it("shows each subtask's scheduler state on its card", async () => {
		renderPage();
		await settle();
		const states = [RETRY, METRICS, PANEL, RUNBOOK].map((t) => childCard(t.title).querySelector('.state')?.textContent);
		expect(states).toEqual(['In flight', 'Finished', 'Ready', 'Blocked']);
	});

	it('marks the subtasks whose pull requests change the same files', async () => {
		renderPage();
		await settle();
		const marks = [RETRY, METRICS, PANEL, RUNBOOK].map((t) => childCard(t.title).querySelector('.overlap')?.textContent);
		expect(marks).toEqual(['Same files as #14', undefined, undefined, 'Same files as #11']);
	});

	it("shows a card per subtask with its last message's author (a review's check), age and text", async () => {
		renderPage();
		await settle();
		expect(childCard('Add retry').querySelector('.message')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'claude-opus · 12m ago adding retries'
		);
		expect(childCard('Add retry').querySelector('time')?.getAttribute('title')).toBe('Dec 6, 2026, 11:48 UTC');
		expect(childCard('Metrics endpoint').querySelector('.message')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'octo · 3h ago merged'
		);
		expect(childCard('Grafana panel').querySelector('.message')?.textContent).toBe('No message yet.');
		expect(childCard('Runbook page').querySelector('.message')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'review/pr-challenger · 3h ago nit'
		);
	});

	it('only reads the graph without the relations API: no drag, no Relate button, no write', async () => {
		renderPage();
		await settle();
		expect(graphNode('Runbook page').getAttribute('draggable')).toBe('false');
		expect(screen.queryByRole('button', { name: /^Relate/ })).toBeNull();
		await fireEvent.dragStart(graphNode('Runbook page'));
		await fireEvent.drop(graphNode('Metrics endpoint'));
		expect(screen.queryByRole('form', { name: 'Relate two subtasks' })).toBeNull();
		expect(screen.queryByRole('list', { name: 'Blocked-by relations' })).toBeNull();
	});

	it('counts a single subtask in the singular', async () => {
		const schedule = { parallel: false, slots: { slots: 0, used: 0 }, nodes: [] };
		renderPage(loader({ ...GRAPH, subtasks: [PANEL], edges: [], lastMessages: [], schedule }));
		await settle();
		const facts = screen.getByRole('heading', { level: 2 }).nextElementSibling!;
		expect([...facts.children].map((c) => c.textContent?.trim())).toEqual([
			'running',
			'courge',
			'1 subtask',
			'1 backlog',
			'One subtask at a time',
			'Open the thread'
		]);
	});

		it('says a parent without subtasks has nothing to draw', async () => {
		renderPage(loader({ ...GRAPH, subtasks: [], edges: [], lastMessages: [] }));
		await settle();
		expect(screen.getByText('No subtask: nothing to draw.')).toBeTruthy();
		expect(screen.queryByRole('list', { name: 'Dependency graph' })).toBeNull();
		expect(screen.getByRole('heading', { level: 2 }).nextElementSibling?.textContent).toContain('0 subtasks');
	});

	it('says when there is no such task', async () => {
		renderPage(loader(null));
		await settle();
		expect(screen.getByText('No task has this id.')).toBeTruthy();
	});

	it('reads again on the interval while visible, and keeps the last answer under an error', async () => {
		const moved = { ...GRAPH, subtasks: [{ ...PANEL, status: 'RUNNING' as const }], edges: [] };
		const { load } = renderPage(loader(GRAPH, new Error('database unavailable'), moved));
		await settle();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.getByRole('alert').textContent).toBe('Could not read the task: database unavailable');
		expect(graphNode('Add retry')).toBeTruthy();
		visibility = 'hidden';
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(2);
		visibility = 'visible';
		await act(() => document.dispatchEvent(new Event('visibilitychange')));
		await settle();
		expect(load).toHaveBeenCalledTimes(3);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(graphNode('Grafana panel').dataset.tone).toBe('running');
		expect(load.mock.calls.map((c) => c[0])).toEqual(['10', '10', '10']);
	});

	it('resets the tab title when it leaves', async () => {
		const { unmount } = renderPage();
		await settle();
		unmount();
		expect(document.title).toBe('gordon');
	});

	it('lists the agent subtasks with the go or no-go, then reads the graph again', async () => {
		const withProposals: TaskGraph = {
			...GRAPH,
			schedule: {
				...GRAPH.schedule,
				nodes: GRAPH.schedule.nodes.map((n) => (n.task === '13' ? { ...n, state: 'PROPOSED' as const } : n))
			},
			agentSubtasks: {
				proposals: [
					{ id: '1', title: 'Grafana panel', mode: 'DO', state: 'PROPOSED', task: '13', blockedBy: [], outcome: null },
					{ id: '2', title: 'Alert rule', mode: 'DO', state: 'PROPOSED', task: null, blockedBy: ['1'], outcome: null },
					{ id: '3', title: 'Ask ops', mode: 'DO', state: 'APPROVED', task: '11', blockedBy: [], outcome: 'done' }
				],
				wake: { id: '7', members: ['1', '3'] }
			}
		};
		const load = loader(withProposals);
		const decide = vi.fn(async (_d: string, id: string) => ({ task: id, command: 'approve-subtasks', duplicate: false }));
		render(ParentPage, { id: '10', load, now: () => NOW, refreshMs: REFRESH, decide, newKey: () => 'k1' });
		await settle();
		const panel = screen.getByRole('region', { name: 'Agent subtasks' });
		expect(within(panel).getByRole('status').textContent).toBe(
			'The agent waits for “Grafana panel”: its next run starts once they are settled.'
		);
		expect(within(panel).getAllByRole('listitem').map((li) => li.querySelector('.meta')?.textContent)).toEqual([
			'do · Waits for your go',
			'do · Waits for your go',
			'do · done'
		]);
		expect(childCard('Grafana panel').querySelector('.state')?.textContent).toBe('Proposed: waits for your go');
		await fireEvent.click(within(panel).getAllByRole('button', { name: 'Approve subtask' })[1]);
		await settle();
		expect(decide).toHaveBeenCalledWith('approve', '10', 'k1', ['2']);
		expect(screen.getByText('Go for 1 proposal sent: waiting for Gordon to apply it.')).toBeTruthy();
		expect(load).toHaveBeenCalledTimes(2);
		// "All" is the proposals shown: a proposal made since is not decided unseen.
		await fireEvent.click(within(panel).getByRole('button', { name: 'Reject all 2' }));
		await settle();
		expect(decide).toHaveBeenLastCalledWith('reject', '10', 'k1', ['1', '2']);
		expect(screen.getByText('No-go for 2 proposals sent: waiting for Gordon to apply it.')).toBeTruthy();
		await fireEvent.click(within(panel).getByRole('button', { name: 'Approve all 2' }));
		await settle();
		expect(decide).toHaveBeenLastCalledWith('approve', '10', 'k1', ['1', '2']);
	});

	it('decides an archived parent\'s proposals', async () => {
		const archived: TaskGraph = {
			...GRAPH,
			task: { ...PARENT, archived: true },
			agentSubtasks: {
				proposals: [
					{ id: '1', title: 'Grafana panel', mode: 'DO', state: 'PROPOSED', task: '13', blockedBy: [], outcome: null },
					{ id: '2', title: 'Alert rule', mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null }
				],
				wake: null
			}
		};
		const decide = vi.fn(async (_d: string, id: string) => ({ task: id, command: 'approve-subtasks', duplicate: false }));
		render(ParentPage, { id: '10', load: loader(archived), now: () => NOW, refreshMs: REFRESH, decide, newKey: () => 'k1' });
		await settle();
		const panel = screen.getByRole('region', { name: 'Agent subtasks' });
		expect(within(panel).queryByRole('note')).toBeNull();
		await fireEvent.click(within(panel).getAllByRole('button', { name: 'Reject' })[0]);
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('reject', '10', 'k1', ['1']);
		await fireEvent.click(within(panel).getAllByRole('button', { name: 'Approve subtask' })[1]);
		await settle();
		expect(decide).toHaveBeenLastCalledWith('approve', '10', 'k1', ['2']);
	});

	describe('approve all and start', () => {
		const withProposal = (task: TaskGraph['task']): TaskGraph => ({
			...GRAPH,
			task,
			agentSubtasks: {
				proposals: [{ id: '2', title: 'Alert rule', mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null }],
				wake: null
			}
		});
		const startButton = () =>
			within(screen.getByRole('region', { name: 'Agent subtasks' })).queryByRole('button', { name: 'Approve all and start' });

		it('is offered on an open parent and starts its chain', async () => {
			const decide = vi.fn(async (_d: string, id: string) => ({ task: id, command: 'approve-subtasks', duplicate: false }));
			render(ParentPage, { id: '10', load: loader(withProposal(PARENT)), now: () => NOW, refreshMs: REFRESH, decide, newKey: () => 'k1' });
			await settle();
			await fireEvent.click(startButton()!);
			await settle();
			expect(decide).toHaveBeenCalledExactlyOnceWith('start', '10', 'k1', ['2']);
		});

		it("is not offered while the task's plan waits for its decision", async () => {
			const decide = vi.fn();
			render(ParentPage, {
				id: '10',
				load: loader({ ...withProposal(PARENT), planPending: true }),
				now: () => NOW,
				refreshMs: REFRESH,
				decide,
				newKey: () => 'k1'
			});
			await settle();
			expect(startButton()).toBeNull();
			expect(within(screen.getByRole('region', { name: 'Agent subtasks' })).getByRole('button', { name: 'Approve subtask' })).toBeTruthy();
		});

		it.each([
			['archived', { ...PARENT, archived: true }],
			['done', { ...PARENT, status: 'DONE' as const }],
			['won\'t do', { ...PARENT, status: 'WONT_DO' as const }]
		])('is not offered on a %s parent, where Gordon refuses the start', async (_name, task) => {
			const decide = vi.fn();
			render(ParentPage, { id: '10', load: loader(withProposal(task)), now: () => NOW, refreshMs: REFRESH, decide, newKey: () => 'k1' });
			await settle();
			expect(startButton()).toBeNull();
			expect(within(screen.getByRole('region', { name: 'Agent subtasks' })).getByRole('button', { name: 'Approve subtask' })).toBeTruthy();
		});
	});

	describe('after a sent decision', () => {
		// Shorter than REFRESH: the recorded answer, not the page's refresh, reads the graph again.
		const OUTCOME_POLL = REFRESH / 4;
		const proposal = { id: '2', title: 'Alert rule', mode: 'DO' as const, task: null, blockedBy: [], outcome: null };
		const proposed: TaskGraph = {
			...GRAPH,
			agentSubtasks: { proposals: [{ ...proposal, state: 'PROPOSED' }], wake: null }
		};
		const approved: TaskGraph = {
			...GRAPH,
			agentSubtasks: { proposals: [{ ...proposal, state: 'APPROVED' }], wake: null }
		};

		type Receipt = { task: string; command: string; duplicate: boolean };
		const receipt = (id: string): Receipt => ({ task: id, command: 'approve-subtasks', duplicate: false });

		function decideWith(
			load: ReturnType<typeof loader>,
			answer: Outcome,
			decide = vi.fn(async (_d: string, id: string) => receipt(id))
		) {
			const outcome = vi.fn(async () => answer);
			const r = render(ParentPage, {
				id: '10',
				load,
				now: () => NOW,
				refreshMs: REFRESH,
				decide,
				outcome,
				newKey: () => 'k1',
				outcomePollMs: OUTCOME_POLL
			});
			return { outcome, unmount: r.unmount };
		}

		it('asks its command and says why it was refused', async () => {
			const { outcome } = decideWith(loader(proposed), { state: 'refused', unchanged: false, reason: 'task-done' });
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
			await act(() => vi.advanceTimersByTimeAsync(OUTCOME_POLL));
			expect(outcome).toHaveBeenCalledWith('10', 'k1');
			expect(screen.getByRole('alert').textContent).toBe('Go for 1 proposal refused: task-done.');
		});

		it('reads the graph again once its command is recorded, and says approved', async () => {
			const load = loader(proposed, proposed, approved);
			decideWith(load, { state: 'recorded' });
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
			await settle();
			expect(load).toHaveBeenCalledTimes(2);
			await act(() => vi.advanceTimersByTimeAsync(OUTCOME_POLL));
			expect(load).toHaveBeenCalledTimes(3);
			expect(screen.getByText('1 proposal approved.')).toBeTruthy();
		});
	
		it('says approved once the graph shows the proposal decided, before its command answers', async () => {
			decideWith(loader(proposed, approved), { state: 'waiting' });
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
			await settle();
			expect(screen.getByText('1 proposal approved.')).toBeTruthy();
		});

		it('starts no poll when the page goes while the decision is sent', async () => {
			let answer: (r: Receipt) => void = () => undefined;
			const decide = vi.fn((_d: string, _id: string) => new Promise<Receipt>((r) => (answer = r)));
			const { outcome, unmount } = decideWith(loader(proposed), { state: 'recorded' }, decide);
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Approve subtask' }));
			expect(decide).toHaveBeenCalledOnce();
			unmount();
			answer(receipt('10'));
			await act(() => vi.advanceTimersByTimeAsync(OUTCOME_POLL * 4));
			expect(outcome).not.toHaveBeenCalled();
		});
	});
});

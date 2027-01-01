import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardPage as Page } from './board';
import { board, boardPage, summary } from './board.fixture';
import type { CommandsApi } from './commands';

const EPIC = { id: '13', title: 'Epic' };
const PLAN = summary({ id: '1', title: 'Plan it', status: 'BACKLOG' });
const PROPOSED = summary({ id: '2', title: 'Split it', status: 'BACKLOG', awaitingApproval: true });
const QUEUED = summary({ id: '3', title: 'Wire it', status: 'QUEUED', awaitingApproval: true });
const PAGE = boardPage(board([PLAN, PROPOSED, QUEUED], [{ task: '2', parent: EPIC }]));

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle() {
	await act(() => vi.advanceTimersByTimeAsync(0));
}

function renderPage(page: Page) {
	const send = vi.fn();
	render(BoardPage, {
		project: 'gordon',
		load: vi.fn(async () => page),
		send,
		mark: vi.fn(),
		loadOptions: vi.fn(async () => []),
		commands: {} as CommandsApi,
		now: () => 0,
		refreshMs: 60_000
	});
	return { send };
}

function column(name: string) {
	return screen.getByRole('region', { name });
}

function card(title: string) {
	return screen.getByRole('link', { name: title }).closest('li')!;
}

async function toggleApproval() {
	await fireEvent.click(screen.getByRole('button', { name: /Needs approval/ }));
	await settle();
}

/** The board's lanes, in order, by their region names. */
function laneNames(): string[] {
	const lanes = document.querySelector('.lanes')!;
	return [...lanes.children].map((el) => el.getAttribute('aria-label') ?? '');
}

describe('BoardPage needs approval', () => {
	it('shows the needs-approval lane by default, in its place in the row of lanes, its toggle pressed with its count', async () => {
		renderPage(PAGE);
		await settle();
		const toggle = screen.getByRole('button', { name: 'Needs approval · 2' });
		expect(toggle.getAttribute('aria-pressed')).toBe('true');
		expect(laneNames()).toEqual([
			'blocked',
			'backlog',
			'planning',
			'Needs approval',
			'waiting on you',
			'queued',
			'running',
			'review',
			'ready to merge'
		]);
		expect(within(column('backlog')).getAllByRole('link').map((a) => a.textContent)).toEqual(['Plan it']);
		expect(within(column('queued')).queryAllByRole('listitem')).toEqual([]);
	});

	it('hides the needs-approval lane when its toggle is pressed, and shows it again on the next press', async () => {
		renderPage(PAGE);
		await settle();
		await toggleApproval();
		expect(screen.getByRole('button', { name: 'Needs approval · 2' }).getAttribute('aria-pressed')).toBe('false');
		expect(screen.queryByRole('region', { name: 'Needs approval' })).toBeNull();
		expect(laneNames().slice(2, 4)).toEqual(['planning', 'waiting on you']);
		await toggleApproval();
		expect(screen.getByRole('button', { name: 'Needs approval · 2' }).getAttribute('aria-pressed')).toBe('true');
		expect(laneNames().slice(2, 5)).toEqual(['planning', 'Needs approval', 'waiting on you']);
	});

	it('groups the tasks awaiting approval by their parent plan, in its lane', async () => {
		renderPage(PAGE);
		await settle();
		const panel = column('Needs approval');
		expect(panel.querySelector('h2')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Needs approval 2');
		expect(within(panel).getByRole('link', { name: 'Epic' }).getAttribute('href')).toBe('/tasks/13');
		expect(within(panel).getByText(/1 proposed child\b/)).toBeTruthy();
		expect(within(panel).getByRole('link', { name: 'Review parent plan' }).getAttribute('href')).toBe('/tasks/13');
	});

	it('keeps a standalone proposal (no parent) in its own individual card', async () => {
		renderPage(PAGE);
		await settle();
		const panel = column('Needs approval');
		expect(within(panel).getByRole('link', { name: 'Wire it' }).getAttribute('href')).toBe('/tasks/3');
		expect(within(panel).getByRole('link', { name: 'Review proposal' }).getAttribute('href')).toBe('/tasks/3');
	});

	it("keeps a subtask whose own plan waits in its own card, badged with its planning, not in its parent's group", async () => {
		const plan = summary({ id: '5', title: 'Draft it', status: 'WAITING_ON_YOU', planAwaitingApproval: true });
		const ready = { state: 'PLAN_READY' as const, reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T11:00:00Z' };
		renderPage(boardPage(board([PROPOSED, plan], [{ task: '2', parent: EPIC }, { task: '5', parent: EPIC }], 'gordon', [], [
			{ task: '5', planning: ready }
		])));
		await settle();
		const panel = column('Needs approval');
		expect(within(panel).getByText(/1 proposed child\b/)).toBeTruthy();
		const own = card('Draft it');
		expect(own.querySelector('.chip')?.textContent).toBe('Plan ready');
		expect(own.querySelector('.parent')?.textContent).toBe('subtask of Epic');
	});

	it('does not let a card whose plan waits be dragged', async () => {
		const plan = summary({ id: '5', title: 'Draft it', status: 'BACKLOG', planAwaitingApproval: true });
		renderPage(boardPage(board([plan])));
		await settle();
		expect(within(column('Needs approval')).getByRole('link', { name: 'Draft it' })).toBeTruthy();
		expect(card('Draft it').getAttribute('draggable')).toBe('false');
	});

	it('draws an empty panel without a parent group or a standalone card', async () => {
		renderPage(boardPage(board([PLAN])));
		await settle();
		const panel = column('Needs approval');
		expect(panel.querySelector('h2')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Needs approval 0');
		expect(within(panel).queryAllByRole('listitem')).toEqual([]);
	});

	it('says when the panel holds fewer tasks than its total', async () => {
		const b = board([PROPOSED]);
		b.needsApproval.total = 250;
		renderPage(boardPage(b));
		await settle();
		expect(within(column('Needs approval')).getByText('The 1 most recent of 250.')).toBeTruthy();
	});

	it("does not let a standalone proposal be dragged, and only Running takes a drop", async () => {
		const { send } = renderPage(PAGE);
		await settle();
		expect(card('Wire it').getAttribute('draggable')).toBe('false');
		await fireEvent.dragStart(card('Plan it'));
		const taking = screen.getAllByRole('region').filter((r) => r.classList.contains('takes'));
		expect(taking.map((r) => r.getAttribute('aria-label'))).toEqual(['running']);
		await fireEvent.dragEnd(card('Plan it'));
		expect(send).not.toHaveBeenCalled();
	});

	it('has no draggable attribute on a parent group card: it is a summary, not a task', async () => {
		renderPage(PAGE);
		await settle();
		const group = within(column('Needs approval')).getByRole('link', { name: 'Epic' }).closest('li')!;
		expect(group.getAttribute('draggable')).toBeNull();
	});
});

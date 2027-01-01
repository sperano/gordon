import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { Board, BoardPage as Page } from './board';
import { board, boardPage, summary } from './board.fixture';
import type { CommandsApi } from './commands';
import type { PlanningState } from './planning';

const DRAFTED = summary({ id: '1', title: 'Draft it', status: 'BACKLOG', updatedAt: '2026-12-06T11:00:00Z' });
const QUEUED_FOR_SESSION = summary({ id: '2', title: 'Ask it', status: 'WAITING_ON_YOU', updatedAt: '2026-12-06T10:30:00Z' });
const ANSWERED = summary({ id: '3', title: 'Answer it', status: 'WAITING_ON_YOU' });
const BLOCKED_DRAFT = summary({ id: '4', title: 'Park it', status: 'BACKLOG', openBlockers: 1, updatedAt: '2026-12-06T10:00:00Z' });
const FAILED = summary({ id: '5', title: 'Retry it', status: 'BACKLOG' });
const IDLE = summary({ id: '6', title: 'Idea', status: 'BACKLOG' });

/** planning's entry of task in state. */
function planningOf(task: string, state: PlanningState): Board['planning'][number] {
	return { task, planning: { state, reason: null, requestedAt: '2026-12-06T09:00:00Z', updatedAt: '2026-12-06T09:00:00Z', baseRevision: 0 } };
}

const PAGE = boardPage(
	board([DRAFTED, QUEUED_FOR_SESSION, ANSWERED, BLOCKED_DRAFT, FAILED, IDLE], [], 'gordon', [], [
		planningOf('1', 'PLANNING'),
		planningOf('2', 'WAITING_FOR_SESSION'),
		planningOf('3', 'NEEDS_YOUR_ANSWER'),
		planningOf('4', 'PLANNING'),
		planningOf('5', 'FAILED')
	])
);

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

async function renderPage(page: Page) {
	render(BoardPage, {
		project: 'gordon',
		load: vi.fn(async () => page),
		send: vi.fn(),
		mark: vi.fn(),
		loadOptions: vi.fn(async () => []),
		commands: {} as CommandsApi,
		now: () => 0,
		refreshMs: 60_000
	});
	await act(() => vi.advanceTimersByTimeAsync(0));
}

function lane(name: string) {
	return screen.getByRole('region', { name });
}

function titles(name: string): (string | null | undefined)[] {
	return within(lane(name))
		.queryAllByRole('listitem')
		.map((li) => li.querySelector('.title')?.textContent);
}

function card(title: string) {
	return screen.getByRole('link', { name: title }).closest('li')!;
}

describe('BoardPage planning lane', () => {
	it('lists the tasks whose plan is being drafted, a blocked one included, out of their columns, each badged with its planning', async () => {
		await renderPage(PAGE);
		const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent?.replace(/\s+/g, ' ').trim());
		expect(headings).toEqual([
			'blocked 0',
			'backlog 2',
			'planning 3',
			'Needs approval 0',
			'waiting on you 1',
			'queued 0',
			'running 0',
			'review 0',
			'ready to merge 0'
		]);
		const badges = within(lane('planning'))
			.getAllByRole('listitem')
			.map((li) => [li.querySelector('.title')?.textContent, li.querySelector('.chip')?.textContent]);
		expect(badges).toEqual([
			['Draft it', 'Planning · Session'],
			['Ask it', 'Waiting for project Session'],
			['Park it', 'Planning · Session']
		]);
	});

	it('leaves an answered or failed request in its column', async () => {
		await renderPage(PAGE);
		expect(titles('waiting on you')).toEqual(['Answer it']);
		expect(titles('backlog')).toEqual(['Retry it', 'Idea']);
		expect(card('Answer it').querySelector('.chip')?.textContent).toBe('Needs your answer');
		expect(card('Retry it').querySelector('.chip')?.textContent).toBe('Planning failed');
	});

	it('drags a card being planned as its column would, Running taking its drop', async () => {
		await renderPage(PAGE);
		expect(card('Draft it').getAttribute('draggable')).toBe('true');
		await fireEvent.dragStart(card('Draft it'));
		expect(lane('running').classList.contains('takes')).toBe(true);
		expect(lane('planning').classList.contains('takes')).toBe(false);
	});

	it('says when the lane holds fewer tasks than its total', async () => {
		const b = board([DRAFTED], [], 'gordon', [], [planningOf('1', 'PLANNING')]);
		b.planningLane.total = 250;
		await renderPage(boardPage(b));
		expect(within(lane('planning')).getByText('The 1 most recent of 250.')).toBeTruthy();
	});

	it('says nothing more while the lane holds all its tasks', async () => {
		await renderPage(PAGE);
		expect(within(lane('planning')).queryByText(/most recent of/)).toBeNull();
	});
});

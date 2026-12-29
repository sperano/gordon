import { act, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardPage as Page } from './board';
import { board, boardPage, summary } from './board.fixture';
import type { CommandsApi } from './commands';
import type { PlanningActivity } from './planning';

const AT = { requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T11:00:00Z' };
const READY: PlanningActivity = { state: 'PLAN_READY', reason: null, ...AT };
const KEPT: PlanningActivity = { state: 'SUPERSEDED', reason: 'kept', ...AT };

/** The board with task 1, its plan ready (waiting on the owner's go,
 * so in needsApproval) or kept for later (back in the backlog, where the
 * server's board leaves it). */
function planned(kept: boolean): Page {
	const task = summary({ id: '1', title: 'Add Italian', status: kept ? 'BACKLOG' : 'WAITING_ON_YOU', planAwaitingApproval: !kept });
	return boardPage(board([task], [], 'gordon', [], [{ task: '1', planning: kept ? KEPT : READY }]));
}

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

async function renderBoard(page: Page) {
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

function counts(): string[] {
	return screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent?.replace(/\s+/g, ' ').trim() ?? '');
}

function cardIn(lane: string) {
	return within(screen.getByRole('region', { name: lane })).getByRole('listitem');
}

describe('BoardPage, a kept plan', () => {
	it('counts a ready plan under Needs approval, out of Waiting on you, badged Plan ready', async () => {
		await renderBoard(planned(false));
		expect(counts()).toEqual(['blocked 0', 'backlog 0', 'queued 0', 'running 0', 'waiting on you 0', 'review 0', 'ready to merge 0']);
		await act(() => screen.getByRole('button', { name: 'Needs approval · 1' }).click());
		expect(cardIn('Needs approval').querySelector('.chip')?.textContent).toBe('Plan ready');
	});

	it('places a kept plan in Backlog, badged Plan kept with Review plan, out of Waiting on you', async () => {
		await renderBoard(planned(true));
		expect(counts()).toEqual(['blocked 0', 'backlog 1', 'queued 0', 'running 0', 'waiting on you 0', 'review 0', 'ready to merge 0']);
		const card = cardIn('backlog');
		expect(card.querySelector('.chip')?.textContent).toBe('Plan kept');
		expect(within(card).getByRole('link', { name: 'Review plan' }).getAttribute('href')).toBe('/tasks/1');
		expect(within(card).queryByRole('button', { name: 'Start Now' })).toBeNull();
		expect(within(card).queryByRole('button', { name: 'Plan Now' })).toBeNull();
	});
});

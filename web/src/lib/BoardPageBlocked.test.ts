import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardPage as Page } from './board';
import { board, boardPage, summary } from './board.fixture';
import { snoozedUntilText } from './boardaction';
import type { CommandsApi } from './commands';

const SNOOZE_END = '2026-12-31T12:00:00Z';
const BLOCKER = { id: '9', title: 'Migrate first' };
const WAITING = summary({ id: '1', title: 'Answer it', status: 'WAITING_ON_YOU' });
const WAITING_BLOCKED = summary({ id: '2', title: 'Review later', status: 'WAITING_ON_YOU', openBlockers: 1 });
const QUEUED_BLOCKED = summary({ id: '3', title: 'Wire it', status: 'QUEUED', openBlockers: 1 });
const SNOOZED_UNBLOCKED = summary({ id: '4', title: 'Park it', status: 'BACKLOG', openBlockers: 1, snoozedUntilUnblocked: true });
const SNOOZED = summary({ id: '5', title: 'Later', status: 'WAITING_ON_YOU', snoozedUntil: SNOOZE_END });
const PAGE = boardPage(
	board([WAITING, WAITING_BLOCKED, QUEUED_BLOCKED, SNOOZED_UNBLOCKED, SNOOZED], [], 'gordon', [], [], [
		{ task: '3', blocker: BLOCKER }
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

function card(title: string) {
	return screen.getByRole('link', { name: title }).closest('li')!;
}

describe('BoardPage blocked lane', () => {
	it('lists the blocked tasks first, out of their columns, each saying what its blocker settling does', async () => {
		await renderPage(PAGE);
		const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent?.replace(/\s+/g, ' ').trim());
		expect(headings).toEqual(['Needs approval 0', 'planning 0', 'blocked 3', 'backlog 0', 'queued 0', 'running 0', 'waiting on you 2', 'review 0', 'ready to merge 0']);
		const badges = within(lane('blocked'))
			.getAllByRole('listitem')
			.map((li) => [li.querySelector('.title')?.textContent, li.querySelector('.chip')?.textContent]);
		expect(badges).toEqual([
			['Review later', 'Needs your go once unblocked'],
			['Wire it', 'Starts when unblocked: Migrate first'],
			['Park it', 'Needs your go once unblocked']
		]);
	});

	it('never drags a blocked card', async () => {
		await renderPage(PAGE);
		expect(card('Wire it').getAttribute('draggable')).toBe('false');
		expect(card('Answer it').getAttribute('draggable')).toBe('true');
	});

	it('keeps a timed snooze in Waiting on you, badged with its end', async () => {
		await renderPage(PAGE);
		const waiting = within(lane('waiting on you'));
		expect(waiting.getAllByRole('link', { name: /Answer it|Later/ }).map((a) => a.textContent)).toEqual(['Answer it', 'Later']);
		expect(card('Later').querySelector('.chip')?.textContent).toBe(snoozedUntilText(SNOOZE_END));
		expect(card('Answer it').querySelector('.chip')).toBeNull();
	});

	it('says when the lane holds fewer tasks than its total', async () => {
		const b = board([WAITING_BLOCKED]);
		b.blocked.total = 250;
		await renderPage(boardPage(b));
		expect(within(lane('blocked')).getByText('The 1 most recent of 250.')).toBeTruthy();
	});

	it('says nothing more while the lane holds all its tasks', async () => {
		await renderPage(PAGE);
		expect(within(lane('blocked')).queryByText(/most recent of/)).toBeNull();
	});

	it("badges a blocked Backlog card with its failed planning, which wins over the blocked badge", async () => {
		const planning = { state: 'FAILED' as const, reason: null, requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
		await renderPage(boardPage(board([SNOOZED_UNBLOCKED], [], 'gordon', [], [{ task: '4', planning }])));
		expect(within(lane('blocked')).getByRole('link', { name: 'Park it' })).toBeTruthy();
		expect(card('Park it').querySelector('.chip')?.textContent).toBe('Planning failed');
	});

	it("shows a blocked card's badge in its drawer too", async () => {
		await renderPage(PAGE);
		await fireEvent.click(within(card('Review later')).getByRole('button', { name: 'Task controls for Review later' }));
		await act(() => vi.advanceTimersByTimeAsync(0));
		const drawer = screen.getByRole('dialog');
		expect(within(drawer).getByText('Needs your go once unblocked')).toBeTruthy();
	});
});

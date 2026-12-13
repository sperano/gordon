import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardPage as Page } from './board';
import { board, boardPage, summary } from './board.fixture';

const EPIC = { id: '13', vikunjaId: 113, title: 'Epic' };
const PLAN = summary({ id: '1', vikunjaId: 101, title: 'Plan it', status: 'BACKLOG' });
const PROPOSED = summary({ id: '2', vikunjaId: 102, title: 'Split it', status: 'BACKLOG', awaitingApproval: true });
const QUEUED = summary({ id: '3', vikunjaId: 103, title: 'Wire it', status: 'QUEUED', awaitingApproval: true });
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
	render(BoardPage, { project: 'gordon', load: vi.fn(async () => page), send, mark: vi.fn(), now: () => 0, refreshMs: 60_000 });
	return { send };
}

function column(name: string) {
	return screen.getByRole('region', { name });
}

function card(title: string) {
	return screen.getByRole('link', { name: title }).closest('li')!;
}

describe('BoardPage needs approval', () => {
	it('shows the tasks awaiting approval in a first column of their own, out of their status', async () => {
		renderPage(PAGE);
		await settle();
		const lane = column('needs approval');
		expect(screen.getAllByRole('region')[0]).toBe(lane);
		expect(lane.querySelector('h2')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('needs approval 2');
		expect(within(lane).getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')])).toEqual([
			['Split it', '/tasks/2'],
			['Wire it', '/tasks/3']
		]);
		expect(within(lane).getByText('subtask of Epic')).toBeTruthy();
		expect(within(lane).getByText("Agents' subtasks: open one to approve or reject it.")).toBeTruthy();
		expect(lane.classList.contains('awaiting')).toBe(true);
		expect(within(column('backlog')).getAllByRole('link').map((a) => a.textContent)).toEqual(['Plan it']);
		expect(within(column('queued')).queryAllByRole('listitem')).toEqual([]);
	});

	it('draws an empty lane plain, without the hint', async () => {
		renderPage(boardPage(board([PLAN])));
		await settle();
		const lane = column('needs approval');
		expect(lane.querySelector('h2')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('needs approval 0');
		expect(lane.classList.contains('awaiting')).toBe(false);
		expect(within(lane).queryByText(/approve/)).toBeNull();
	});

	it('says when the lane holds fewer tasks than its total', async () => {
		const b = board([PROPOSED]);
		b.needsApproval.total = 250;
		renderPage(boardPage(b));
		await settle();
		expect(within(column('needs approval')).getByText('The 1 most recent of 250.')).toBeTruthy();
	});

	it('does not let a task awaiting approval be dragged, and takes no drop', async () => {
		const { send } = renderPage(PAGE);
		await settle();
		expect(card('Split it').getAttribute('draggable')).toBe('false');
		await fireEvent.dragStart(card('Plan it'));
		const taking = screen.getAllByRole('region').filter((r) => r.classList.contains('takes'));
		expect(taking.map((r) => r.getAttribute('aria-label'))).toEqual(['running', 'done']);
		await fireEvent.dragOver(column('needs approval'));
		await fireEvent.drop(column('needs approval'));
		await settle();
		expect(send).not.toHaveBeenCalled();
	});
});

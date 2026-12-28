import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardPage as Page, ProjectEntry, ProjectMark } from './board';
import { board, boardPage, projectEntry, summary } from './board.fixture';
import type { CommandsApi } from './commands';

const BEFORE = boardPage(board([summary({ title: 'Plan it' })]), [projectEntry('gordon'), projectEntry('vigie')]);
const AFTER = boardPage(board([summary({ title: 'Plan it' })]), [projectEntry('gordon', { favorite: true }), projectEntry('vigie')]);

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

function renderPage(mark: (m: ProjectMark, p: string, on: boolean) => Promise<ProjectEntry>, ...answers: Page[]) {
	const load = vi.fn(async (_project: string | null) => (answers.length > 1 ? answers.shift()! : answers[0]));
	const { unmount } = render(BoardPage, {
		project: 'gordon',
		load,
		send: vi.fn(),
		mark,
		loadOptions: vi.fn(async () => []),
		commands: {} as CommandsApi,
		now: () => 0,
		refreshMs: 60_000
	});
	return { load, unmount };
}

describe('BoardPage marks', () => {
	it('sends a mark, then reads the board again to show it', async () => {
		const mark = vi.fn(async () => projectEntry('gordon', { favorite: true }));
		const { load } = renderPage(mark, BEFORE, AFTER);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Add to favorites' }));
		await settle();
		expect(mark.mock.calls).toEqual([['favorite', 'gordon', true]]);
		expect(load.mock.calls).toEqual([['gordon'], ['gordon']]);
		expect(screen.getByRole('button', { name: 'Remove from favorites' })).toBeTruthy();
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('says why a mark failed and leaves the board as it was', async () => {
		const mark = vi.fn(async () => {
			throw new Error('no such project');
		});
		const { load } = renderPage(mark, BEFORE);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Archive project' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not archive gordon: no such project');
		expect(load).toHaveBeenCalledTimes(1);
		expect((screen.getByRole('button', { name: 'Archive project' }) as HTMLButtonElement).disabled).toBe(false);
	});

	it('reads nothing once the page is gone before a mark is stored', async () => {
		let stored!: (e: ProjectEntry) => void;
		const mark = vi.fn(() => new Promise<ProjectEntry>((resolve) => (stored = resolve)));
		const { load, unmount } = renderPage(mark, BEFORE, AFTER);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Add to favorites' }));
		unmount();
		await act(() => stored(projectEntry('gordon', { favorite: true })));
		await settle();
		expect(load).toHaveBeenCalledTimes(1);
	});
});

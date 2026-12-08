import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { RelationTask } from './newtask';
import { SEARCH_DEBOUNCE_MS } from './newtask';
import TaskSearch from './TaskSearch.svelte';

const TASK: RelationTask = { id: '7', title: 'Metrics endpoint', project: 'gordon', status: 'RUNNING' };

afterEach(() => vi.useRealTimers());

describe('TaskSearch', () => {
	it('sends one search for fast typing, once the typing pauses', async () => {
		vi.useFakeTimers();
		const search = vi.fn(async (_q: string) => [TASK]);
		render(TaskSearch, { label: 'Find', search, onpick: () => {} });
		const box = screen.getByRole('searchbox', { name: 'Find' });
		for (const text of ['m', 'me', 'met']) {
			await fireEvent.input(box, { target: { value: text } });
			await vi.advanceTimersByTimeAsync(SEARCH_DEBOUNCE_MS - 1);
		}
		expect(search).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(1);
		expect(search.mock.calls).toEqual([['met']]);
		expect(screen.getByRole('list', { name: 'Find: matching tasks' }).textContent).toContain('Metrics endpoint');
	});

	it('sends nothing for a blank text, and drops the search a cleared field made pending', async () => {
		vi.useFakeTimers();
		const search = vi.fn(async (_q: string) => [TASK]);
		render(TaskSearch, { label: 'Find', search, onpick: () => {} });
		const box = screen.getByRole('searchbox', { name: 'Find' });
		await fireEvent.input(box, { target: { value: 'me' } });
		await fireEvent.input(box, { target: { value: ' ' } });
		await vi.advanceTimersByTimeAsync(SEARCH_DEBOUNCE_MS * 2);
		expect(search).not.toHaveBeenCalled();
	});

	it('searches the initial text at once', async () => {
		const search = vi.fn(async (_q: string) => [TASK]);
		render(TaskSearch, { label: 'Find', initial: 'met', search, onpick: () => {} });
		await vi.waitFor(() => expect(search.mock.calls).toEqual([['met']]));
	});
});

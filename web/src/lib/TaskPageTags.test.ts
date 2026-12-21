import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread, ThreadSide } from './thread';
import { thread } from './thread.fixture';

function sideOf(t: Thread): ThreadSide {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	return side;
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('TaskPage tags', () => {
	it('shows the tags a write answered in the header', async () => {
		const t = thread({ task: { ...thread().task, tags: [] } });
		const set = vi.fn(async () => ({ id: '1', tags: [{ name: 'web', color: '#000001' }] }));
		render(TaskPage, {
			id: '1',
			load: async () => t,
			loadSide: async () => sideOf(t),
			loadEvents: async () => ({ events: [], next: null }),
			openSource: (url: string) => new FakeSource(url),
			defer: (r: () => void) => r(),
			tags: { set, list: async () => [], update: vi.fn(), remove: vi.fn() }
		});
		await settle();
		expect(screen.queryByTitle('Tag web')).toBeNull();
		await fireEvent.input(screen.getByRole('combobox', { name: 'Add a tag' }), { target: { value: 'Web' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(set).toHaveBeenCalledWith('1', ['web']);
		expect(screen.getByTitle('Tag web').textContent).toBe('web');
		expect(screen.getByRole('button', { name: 'Remove tag web' })).toBeTruthy();
	});
});

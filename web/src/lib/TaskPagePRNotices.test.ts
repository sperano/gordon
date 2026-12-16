import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread, ThreadSide } from './thread';
import { entry, thread } from './thread.fixture';
import { memoryStore } from './storage.fixture';
import { HIDE_PR_NOTICES_STORAGE_KEY } from './threadprefs';

function sideOf(t: Thread): ThreadSide {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	return side;
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const t = thread({
	entries: [
		entry(1, { body: '<p>please fix it</p>' }),
		entry(2, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'pr-open', body: 'PR NOTICE OPENED' }),
		entry(3, { source: 'github', kind: 'pr_event', author: 'bot', detail: 'merged', ref: 'https://github.com/o/r/pull/7', body: '' }),
		entry(4, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'merge-steps', body: 'STEPS NOTICE' }),
		entry(5, { source: 'github', kind: 'review_verdict', author: 'gordon-cole-ai[bot]', detail: 'approve', body: 'BOT REVIEW' }),
		entry(6, { source: 'github', kind: 'agent_reply', author: 'gordon-cole-ai[bot]', body: 'BOT REPLY' }),
		entry(7, { source: 'github', kind: 'owner_message', author: 'sperano', body: 'OWNER ON GITHUB' })
	]
});

function setup(store: Storage) {
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => sideOf(t),
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (r: () => void) => r(),
		store
	});
}

/** The text the thread shows. */
function shown(): string {
	return screen.getByRole('list', { name: 'Thread' }).textContent ?? '';
}

describe('TaskPage pull request notices', () => {
	it('shows them by default and hides them, and keeps the choice, when the box is cleared', async () => {
		const store = memoryStore();
		setup(store);
		await settle();
		const box = screen.getByRole('checkbox', { name: 'Show pull request notices' }) as HTMLInputElement;
		expect(box.checked).toBe(true);
		expect(shown()).toContain('PR NOTICE OPENED');
		expect(shown()).toContain('https://github.com/o/r/pull/7');
		expect(shown()).toContain('BOT REVIEW');
		expect(shown()).toContain('BOT REPLY');
		await fireEvent.click(box);
		expect(box.checked).toBe(false);
		expect(shown()).not.toContain('PR NOTICE OPENED');
		expect(shown()).not.toContain('https://github.com/o/r/pull/7');
		expect(shown()).toContain('please fix it');
		expect(shown()).not.toContain('BOT REVIEW');
		expect(shown()).not.toContain('BOT REPLY');
		expect(shown()).toContain('STEPS NOTICE');
		expect(shown()).toContain('OWNER ON GITHUB');
		expect(store.getItem(HIDE_PR_NOTICES_STORAGE_KEY)).toBe('true');
		await fireEvent.click(box);
		expect(shown()).toContain('PR NOTICE OPENED');
		expect(store.getItem(HIDE_PR_NOTICES_STORAGE_KEY)).toBe('false');
	});

	it('starts with them hidden when the store says so', async () => {
		setup(memoryStore({ [HIDE_PR_NOTICES_STORAGE_KEY]: 'true' }));
		await settle();
		expect((screen.getByRole('checkbox', { name: 'Show pull request notices' }) as HTMLInputElement).checked).toBe(false);
		expect(shown()).not.toContain('PR NOTICE OPENED');
		expect(shown()).toContain('please fix it');
	});
});

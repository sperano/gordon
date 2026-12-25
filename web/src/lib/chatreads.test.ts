import { describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import { ChatReadMarker, latestEntryId, MARK_CHAT_READ, markChatReadApi, unreadChatHref, unreadLabel, type Visibility } from './chatreads';

/** A document whose visibility the test sets, dispatching the change. */
class FakeVisibility implements Visibility {
	visibilityState: DocumentVisibilityState = 'visible';
	listeners = new Set<() => void>();
	addEventListener(_type: 'visibilitychange', listener: () => void) {
		this.listeners.add(listener);
	}
	removeEventListener(_type: 'visibilitychange', listener: () => void) {
		this.listeners.delete(listener);
	}
	set(state: DocumentVisibilityState) {
		this.visibilityState = state;
		this.listeners.forEach((l) => l());
	}
}

const entries = (...ids: string[]) => ids.map((id) => ({ id }));

describe('markChatReadApi', () => {
	it('sends the mutation with the task and the entry, and answers whether the mark moved', async () => {
		let sent: unknown;
		const fetchFn: Fetch = async (_input, init) => {
			sent = JSON.parse(init.body as string);
			return new Response(JSON.stringify({ data: { markChatRead: true } }), { status: 200 });
		};
		expect(await markChatReadApi(fetchFn)('40', '120')).toBe(true);
		expect(sent).toEqual({ query: MARK_CHAT_READ, variables: { task: '40', upTo: '120' } });
	});
});

describe('unreadChatHref', () => {
	it('is the global chat for no project, else the project chat', () => {
		expect(unreadChatHref({ project: null })).toBe('/chat');
		expect(unreadChatHref({ project: 'a b' })).toBe('/chat/a%20b');
	});
});

describe('unreadLabel', () => {
	it('counts one answer and several', () => {
		expect(unreadLabel(1)).toBe('1 new answer');
		expect(unreadLabel(3)).toBe('3 new answers');
	});
});

describe('latestEntryId', () => {
	it('is the highest stored id, ignoring the entries not stored yet, 0 for none', () => {
		expect(latestEntryId(entries('7', '12', '9'))).toBe(12);
		expect(latestEntryId(entries('7', 'pending-1', ''))).toBe(7);
		expect(latestEntryId([])).toBe(0);
	});
});

describe('ChatReadMarker', () => {
	it('marks the last entry once, and a later one when it shows', async () => {
		const mark = vi.fn(async () => true);
		const marker = new ChatReadMarker(mark, new FakeVisibility());
		marker.seen('40', entries('3', '5'));
		marker.seen('40', entries('3', '5'));
		marker.seen('40', entries('3'));
		marker.seen('40', entries('3', '5', '8'));
		expect(mark.mock.calls).toEqual([
			['40', '5'],
			['40', '8']
		]);
	});

	it('marks nothing for a chat without stored entries', () => {
		const mark = vi.fn(async () => true);
		new ChatReadMarker(mark, new FakeVisibility()).seen('40', []);
		expect(mark).not.toHaveBeenCalled();
	});

	it('waits for a hidden tab to be shown, then marks what it shows', () => {
		const mark = vi.fn(async () => true);
		const doc = new FakeVisibility();
		const marker = new ChatReadMarker(mark, doc);
		const detach = marker.attach();
		doc.set('hidden');
		marker.seen('40', entries('5'));
		expect(mark).not.toHaveBeenCalled();
		doc.set('visible');
		expect(mark.mock.calls).toEqual([['40', '5']]);
		detach();
		doc.set('hidden');
		marker.seen('40', entries('9'));
		doc.set('visible');
		expect(mark.mock.calls).toEqual([['40', '5']]);
	});

	it('sends a failed mark again with the next entries', async () => {
		const mark = vi.fn<(task: string, upTo: string) => Promise<boolean>>().mockRejectedValueOnce(new Error('down'));
		mark.mockResolvedValue(true);
		const marker = new ChatReadMarker(mark, new FakeVisibility());
		marker.seen('40', entries('5'));
		await Promise.resolve();
		await Promise.resolve();
		marker.seen('40', entries('5'));
		expect(mark.mock.calls).toEqual([
			['40', '5'],
			['40', '5']
		]);
	});
});

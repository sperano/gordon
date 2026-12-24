import { describe, expect, it } from 'vitest';
import type { ThreadItem } from './placeruns';
import { memoryStore } from './storage.fixture';
import { entry } from './thread.fixture';
import {
	HIDE_PR_NOTICES_STORAGE_KEY,
	loadHidePRNotices,
	prNotice,
	saveHidePRNotices,
	shownItems
} from './threadprefs';

const gordonNotice = (id: number, detail: string) => entry(id, { source: 'gordon', kind: 'notice', author: 'gordon', detail });

describe('prNotice', () => {
	it.each(['pr-open', 'merged', 'ready', 'round-limit', 'checks-missing', 'merge-refused', 'merge-now-refused'])(
		"matches Gordon's %s notice",
		(detail) => {
			expect(prNotice(gordonNotice(1, detail))).toBe(true);
		}
	);

	it.each(['opened', 'merged', 'closed', 'reopened'])('matches a pull request %s event', (detail) => {
		expect(prNotice(entry(1, { source: 'github', kind: 'pr_event', detail }))).toBe(true);
	});

	it.each([
		['review_verdict', 'gordon-cole-ai[bot]'],
		['agent_reply', 'gordon-cole-ai[bot]'],
		['comment', 'cubic-dev-ai[bot]']
	])("matches a bot's GitHub %s by %s", (kind, author) => {
		expect(prNotice(entry(1, { source: 'github', kind, author }))).toBe(true);
	});

	it("leaves out the owner's and other people's GitHub messages, and a bot-named author off GitHub", () => {
		expect(prNotice(entry(1, { source: 'github', kind: 'owner_message', author: 'sperano' }))).toBe(false);
		expect(prNotice(entry(1, { source: 'github', kind: 'comment', author: 'someone' }))).toBe(false);
		expect(prNotice(entry(1, { source: 'github', kind: 'comment', author: 'bot[bot]x' }))).toBe(false);
		expect(prNotice(entry(1, { source: 'vikunja', kind: 'agent_reply', author: 'gordon-cole-ai[bot]' }))).toBe(false);
	});

	it('leaves out the other notices, the after-merge steps included, and the messages', () => {
		expect(prNotice(gordonNotice(1, 'merge-steps'))).toBe(false);
		expect(prNotice(gordonNotice(1, 'failed'))).toBe(false);
		expect(prNotice(gordonNotice(1, 'queued'))).toBe(false);
		expect(prNotice(entry(1, { kind: 'comment', detail: 'merged' }))).toBe(false);
		expect(prNotice(entry(1))).toBe(false);
	});
});

describe('shownItems', () => {
	const items: ThreadItem[] = [
		{ kind: 'entry', entry: entry(1) },
		{ kind: 'entry', entry: gordonNotice(2, 'pr-open') },
		{ kind: 'run', uid: 'aa' },
		{ kind: 'entry', entry: entry(3, { source: 'github', kind: 'pr_event', detail: 'merged' }) },
		{ kind: 'waiting', run: 'r', pod: null },
		{ kind: 'entry', entry: entry(4, { source: 'github', kind: 'review_verdict', author: 'gordon-cole-ai[bot]' }) },
		{ kind: 'entry', entry: entry(5, { source: 'github', kind: 'owner_message', author: 'sperano' }) }
	];

	it('keeps every item when the notices are shown', () => {
		expect(shownItems(items, false)).toEqual(items);
	});

	it('drops only the pull request notices when hidden', () => {
		expect(shownItems(items, true)).toEqual([items[0], items[2], items[4], items[6]]);
	});
});

describe('loadHidePRNotices', () => {
	it.each([
		['true', true],
		['false', false]
	])('reads %s', (value, hide) => {
		expect(loadHidePRNotices(memoryStore({ [HIDE_PR_NOTICES_STORAGE_KEY]: value }))).toBe(hide);
	});

	it('shows the notices when unset, unknown, unreadable or without a store', () => {
		expect(loadHidePRNotices(memoryStore())).toBe(false);
		expect(loadHidePRNotices(memoryStore({ [HIDE_PR_NOTICES_STORAGE_KEY]: 'yes' }))).toBe(false);
		expect(loadHidePRNotices(memoryStore({ [HIDE_PR_NOTICES_STORAGE_KEY]: 'true' }, true))).toBe(false);
		expect(loadHidePRNotices(undefined)).toBe(false);
	});
});

describe('saveHidePRNotices', () => {
	it('keeps the choice under its key', () => {
		const store = memoryStore();
		saveHidePRNotices(store, true);
		expect(store.getItem(HIDE_PR_NOTICES_STORAGE_KEY)).toBe('true');
		saveHidePRNotices(store, false);
		expect(store.getItem(HIDE_PR_NOTICES_STORAGE_KEY)).toBe('false');
	});

	it('ignores a store that refuses or is missing', () => {
		expect(() => saveHidePRNotices(memoryStore({}, true), true)).not.toThrow();
		expect(() => saveHidePRNotices(undefined, true)).not.toThrow();
	});
});

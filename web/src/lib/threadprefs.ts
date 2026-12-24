// The thread's preferences: whether it hides the pull request notices,
// the owner's choice kept in localStorage (this browser's).
import type { Entry } from './thread';
import type { ThreadItem } from './placeruns';

/** The localStorage key of the owner's choice ("true" hides the pull request notices). */
export const HIDE_PR_NOTICES_STORAGE_KEY = 'gordon.thread.hidePRNotices';

/** Whether the thread hides the pull request notices before the owner chooses. */
export const DEFAULT_HIDE_PR_NOTICES = false;

/** The kind of a pull request's opened, merged and closed events. */
export const PR_EVENT_KIND = 'pr_event';

/**
 * The details of Gordon's pull request notices (internal/notice): the
 * pull request opened or merged, and its readiness (ready to merge, the
 * round limit, missing checks, a refused auto-merge or merge). The after-merge
 * steps notice (merge-steps) is not one: it waits for the owner's go.
 */
export const PR_NOTICE_DETAILS: ReadonlySet<string> = new Set([
	'pr-open',
	'merged',
	'ready',
	'round-limit',
	'checks-missing',
	'merge-refused',
	'merge-now-refused'
]);

/** The source of the entries read from a pull request on GitHub. */
export const GITHUB_SOURCE = 'github';

/** The suffix of a GitHub App's login (gordon-cole-ai[bot], a review bot's). */
export const BOT_LOGIN_SUFFIX = '[bot]';

/**
 * Whether an entry is a pull request notice: a pull request event, one of
 * Gordon's PR_NOTICE_DETAILS notices, or a bot's message on the pull
 * request (Gordon's App replies and reviews, a review bot's findings).
 */
export function prNotice(entry: Pick<Entry, 'source' | 'kind' | 'author' | 'detail'>): boolean {
	return (
		entry.kind === PR_EVENT_KIND ||
		(entry.kind === 'notice' && PR_NOTICE_DETAILS.has(entry.detail)) ||
		(entry.source === GITHUB_SOURCE && entry.author.endsWith(BOT_LOGIN_SUFFIX))
	);
}

/** The thread's items, without its pull request notices when hide. */
export function shownItems(items: ThreadItem[], hide: boolean): ThreadItem[] {
	return hide ? items.filter((i) => i.kind !== 'entry' || !prNotice(i.entry)) : items;
}

/** The owner's choice in store; the default when unset, unknown or unreadable. */
export function loadHidePRNotices(store: Storage | undefined): boolean {
	let value: string | null = null;
	try {
		value = store?.getItem(HIDE_PR_NOTICES_STORAGE_KEY) ?? null;
	} catch {
		return DEFAULT_HIDE_PR_NOTICES;
	}
	if (value === 'true' || value === 'false') {
		return value === 'true';
	}
	return DEFAULT_HIDE_PR_NOTICES;
}

/** Keeps hide in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveHidePRNotices(store: Storage | undefined, hide: boolean) {
	try {
		store?.setItem(HIDE_PR_NOTICES_STORAGE_KEY, String(hide));
	} catch {
		// The choice still applies to the page.
	}
}

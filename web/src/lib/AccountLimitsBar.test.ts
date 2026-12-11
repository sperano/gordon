import { act, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import AccountLimitsBar from './AccountLimitsBar.svelte';
import type { AccountLimit } from './limits';
import { account, accountUsage } from './limits.fixture';

const REFRESH = 1000;

const ACCOUNTS: AccountLimit[] = [
	account(),
	account({ credential: 'codex-oauth', runner: 'codex', state: 'INACTIVE' }),
	account({ credential: 'spare', runner: 'spare', state: 'CLEAR', windows: [] }),
	account({ credential: 'none', runner: 'none', state: 'UNKNOWN', windows: [], lastSuccessAt: null })
];

/** A load answering each of answers in turn, then the last one again. */
function loader(...answers: (AccountLimit[] | Error)[]) {
	return vi.fn(async () => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

function chips() {
	return within(screen.getByRole('list', { name: 'Account limits' }))
		.queryAllByRole('listitem')
		.map((li) => [li.textContent, li.className.replace(/\s*svelte-\S+/g, '')]);
}

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

describe('AccountLimitsBar', () => {
	it('shows each account with its state, toned', async () => {
		render(AccountLimitsBar, { load: loader(ACCOUNTS), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['Claude: limited (weekly until Thu 09:00 UTC)', 'chip danger'],
			['ChatGPT: limited, not in use (weekly until Thu 09:00 UTC)', 'chip warning'],
			['spare: no limit hit', 'chip success'],
			['none: no recent run', 'chip']
		]);
	});

	it('shows a usage reading and its account, toned by the graver state, its error as the title', async () => {
		const accounts = [
			account({ state: 'CLEAR', windows: [], usage: accountUsage({ state: 'WARNING', account: 'primary' }) }),
			account({
				credential: 'codex-oauth',
				runner: 'codex',
				state: 'CLEAR',
				windows: [],
				usage: accountUsage({ state: 'ERROR', windows: [], error: 'codex: HTTP Unauthorized' })
			})
		];
		render(AccountLimitsBar, { load: loader(accounts), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['Claude · primary (1): 5 h 12% (resets Wed 14:00 UTC), weekly 40% (resets Thu 09:00 UTC)', 'chip warning'],
			['ChatGPT: usage not read', 'chip warning']
		]);
		const items = within(screen.getByRole('list', { name: 'Account limits' })).getAllByRole('listitem');
		expect(items.map((li) => li.getAttribute('title'))).toEqual([
			'usage read Wed 12:03 UTC',
			'codex: HTTP Unauthorized'
		]);
	});

	it('keeps the last answer under a failed read and clears the mark once read', async () => {
		const load = loader(ACCOUNTS.slice(0, 1), new Error('down'), ACCOUNTS.slice(2, 3));
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(chips()).toEqual([
			['Claude: limited (weekly until Thu 09:00 UTC)', 'chip danger'],
			['limits not read', 'chip warning']
		]);
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(3);
		expect(chips()).toEqual([['spare: no limit hit', 'chip success']]);
	});

	it('skips the reads of a hidden tab', async () => {
		const load = loader(ACCOUNTS);
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
		await act(() => vi.advanceTimersByTimeAsync(3 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('starts no read while one is under way', async () => {
		const load = vi.fn(() => new Promise<AccountLimit[]>(() => {}));
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(3 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
	});
});

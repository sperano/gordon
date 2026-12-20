import { act, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import AccountLimitsBar from './AccountLimitsBar.svelte';
import type { AccountLimit, HeaderLimits } from './limits';
import { account, accountUsage, githubLimit } from './limits.fixture';

const REFRESH = 1000;

const ACCOUNTS: AccountLimit[] = [
	account(),
	account({ credential: 'codex-oauth', runner: 'codex', state: 'INACTIVE' }),
	account({
		credential: 'spare',
		runner: 'spare',
		state: 'CLEAR',
		windows: []
	}),
	account({
		credential: 'none',
		runner: 'none',
		state: 'UNKNOWN',
		windows: [],
		lastSuccessAt: null
	})
];

/** A load answering each of answers' accounts in turn (no GitHub
 * budget), then the last one again. */
function loader(...answers: (AccountLimit[] | HeaderLimits | Error)[]) {
	return vi.fn(async (): Promise<HeaderLimits> => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return Array.isArray(next) ? { accounts: next, github: [] } : next;
	});
}

function chips() {
	return within(screen.getByRole('list', { name: 'Account limits' }))
		.queryAllByRole('listitem')
		.map((li) => [li.textContent, li.className.replace(/\s*svelte-\S+/g, '')]);
}

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', {
		configurable: true,
		get: () => 'visible'
	});
});

afterEach(() => {
	vi.useRealTimers();
});

describe('AccountLimitsBar', () => {
	it('shows each account with its state, toned', async () => {
		render(AccountLimitsBar, { load: loader(ACCOUNTS), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['Claude: limited (weekly)', 'chip danger'],
			['ChatGPT: limited, not in use (weekly)', 'chip warning'],
			['spare: no limit hit', 'chip success'],
			['none: no recent run', 'chip']
		]);
		const items = within(screen.getByRole('list', { name: 'Account limits' })).getAllByRole('listitem');
		expect(items.map((li) => li.getAttribute('title'))).toEqual([
			'weekly until Thu 09:00 UTC',
			'weekly until Thu 09:00 UTC',
			null,
			null
		]);
	});

	it('names each configured account, the default marked, and the usage read of each', async () => {
		const accounts = [
			account({ credential: 'claude-oauth-primary', account: 'primary', default: true, state: 'CLEAR', windows: [],
				usage: accountUsage({ account: 'primary', windows: [{ type: 'weekly', usedPercent: 10, resetsAt: null }] }) }),
			account({ credential: 'claude-oauth-secondary', account: 'secondary', default: false, state: 'CLEAR', windows: [],
				usage: accountUsage({ account: 'secondary', windows: [{ type: 'weekly', usedPercent: 80, resetsAt: null }] }) })
		];
		render(AccountLimitsBar, { load: loader(accounts), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips().map(([text]) => text)).toEqual([
			'Claude · primary (1) · default: weekly 10%',
			'Claude · secondary (2): weekly 80%'
		]);
	});

	it('shows a usage reading and its account, toned by the graver state, its resets or error as the title', async () => {
		const accounts = [
			account({ state: 'CLEAR', windows: [], usage: accountUsage({ state: 'WARNING', account: 'primary' }) }),
			account({
				credential: 'codex-oauth',
				runner: 'codex',
				state: 'CLEAR',
				windows: [],
				usage: accountUsage({
					state: 'ERROR',
					windows: [],
					error: 'codex: HTTP Unauthorized'
				})
			})
		];
		render(AccountLimitsBar, { load: loader(accounts), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['Claude · primary (1): 5 h 12%, weekly 40%', 'chip warning'],
			['ChatGPT: usage not read', 'chip warning']
		]);
		const items = within(screen.getByRole('list', { name: 'Account limits' })).getAllByRole('listitem');
		expect(items.map((li) => li.getAttribute('title'))).toEqual([
			'5 h resets Wed 14:00 UTC\nweekly resets Thu 09:00 UTC\nusage read Wed 12:03 UTC',
			'codex: HTTP Unauthorized'
		]);
	});

	it("shows GitHub's budgets after the accounts, toned by what is left, the reset and reading as the title", async () => {
		const limits: HeaderLimits = {
			accounts: [account({ state: 'CLEAR', windows: [] })],
			github: [
				githubLimit(),
				githubLimit({
					resource: 'graphql',
					limit: 5000,
					remaining: 500,
					used: 4500
				}),
				githubLimit({ resource: 'search', limit: 30, remaining: 0, used: 30 })
			]
		};
		render(AccountLimitsBar, { load: loader(limits), refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['Claude: no limit hit', 'chip success'],
			['GitHub: 86% left', 'chip success'],
			['GitHub GraphQL: 10% left', 'chip warning'],
			['GitHub search: 0% left', 'chip danger']
		]);
		const items = within(screen.getByRole('list', { name: 'Account limits' })).getAllByRole('listitem');
		expect(items[1].getAttribute('title')).toBe('resets Fri 15:00 UTC\n8000/9300 left, 1300 used; read Fri 14:00 UTC');
	});

	it('keeps the last answer under a failed read and clears the mark once read', async () => {
		const load = loader(ACCOUNTS.slice(0, 1), new Error('down'), ACCOUNTS.slice(2, 3));
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(chips()).toEqual([
			['Claude: limited (weekly)', 'chip danger'],
			['limits not read', 'chip warning']
		]);
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(3);
		expect(chips()).toEqual([['spare: no limit hit', 'chip success']]);
	});

	it("keeps GitHub's last budgets under a failed GitHub read, marked, and the new accounts", async () => {
		const first: HeaderLimits = {
			accounts: ACCOUNTS.slice(0, 1),
			github: [githubLimit()]
		};
		const second: HeaderLimits = {
			accounts: ACCOUNTS.slice(2, 3),
			github: null
		};
		const load = loader(first, second, {
			accounts: ACCOUNTS.slice(2, 3),
			github: []
		});
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(chips()).toEqual([
			['spare: no limit hit', 'chip success'],
			['GitHub: 86% left', 'chip success'],
			['limits not read', 'chip warning']
		]);
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(chips()).toEqual([['spare: no limit hit', 'chip success']]);
	});

	it('shows no GitHub budget when the first GitHub read fails', async () => {
		render(AccountLimitsBar, {
			load: loader({ accounts: ACCOUNTS.slice(2, 3), github: null }),
			refreshMs: REFRESH
		});
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(chips()).toEqual([
			['spare: no limit hit', 'chip success'],
			['limits not read', 'chip warning']
		]);
	});

	it('skips the reads of a hidden tab', async () => {
		const load = loader(ACCOUNTS);
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(0));
		Object.defineProperty(document, 'visibilityState', {
			configurable: true,
			get: () => 'hidden'
		});
		await act(() => vi.advanceTimersByTimeAsync(3 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('starts no read while one is under way', async () => {
		const load = vi.fn(() => new Promise<HeaderLimits>(() => {}));
		render(AccountLimitsBar, { load, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(3 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
	});
});

import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import {
	accountLabel,
	accountName,
	accountSummary,
	accountTitle,
	chipLabel,
	accountTone,
	ACCOUNT_LIMIT_FIELDS,
	GITHUB_LIMITS_QUERY,
	LIMITS_QUERY,
	loadLimits,
	needingYou,
	remedy,
	resetLabel,
	usageSummary,
	usageTitle,
	windowLabel
} from './limits';
import { account, accountUsage, githubLimit, limitWindow } from './limits.fixture';

describe('loadLimits', () => {
	/** A fetch answering each query by its operation, recording the bodies sent. */
	function answering(github: Response | undefined) {
		const sent: unknown[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string);
			sent.push(body);
			if (body.query === GITHUB_LIMITS_QUERY) {
				return github ?? new Response(JSON.stringify({ data: { githubRateLimits: [githubLimit()] } }));
			}
			return new Response(JSON.stringify({ data: { accountLimits: [account()] } }), { status: 200 });
		};
		return { fetchFn, sent };
	}

	it('sends the accounts and GitHub queries and returns their answers', async () => {
		const { fetchFn, sent } = answering(undefined);
		expect(await loadLimits(fetchFn)).toEqual({
			accounts: [account()],
			github: [githubLimit()]
		});
		expect(sent).toEqual([
			{ query: LIMITS_QUERY, variables: {} },
			{ query: GITHUB_LIMITS_QUERY, variables: {} }
		]);
		expect(LIMITS_QUERY).toMatch(
			/\baccountLimits\s*\{\s*credential runner account default state lastSuccessAt\s*windows \{ type stoppedAt resetsAt resetKnown active \}\s*usage \{ state plan readAt error account windows \{ type usedPercent resetsAt \} \}\s*\}/
		);
		expect(LIMITS_QUERY).not.toMatch(/githubRateLimits/);
		expect(GITHUB_LIMITS_QUERY).toMatch(/\bgithubRateLimits \{ resource limit remaining used resetsAt readAt \}/);
		expect(ACCOUNT_LIMIT_FIELDS).not.toMatch(/usage/);
	});

	it('keeps the accounts when the GitHub read fails, github null', async () => {
		const { fetchFn } = answering(
			new Response(JSON.stringify({ errors: [{ message: 'db down' }], data: null }), { status: 200 })
		);
		expect(await loadLimits(fetchFn)).toEqual({
			accounts: [account()],
			github: null
		});
	});

	it('fails when the accounts read fails', async () => {
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ errors: [{ message: 'db down' }], data: null }), { status: 200 });
		await expect(loadLimits(fetchFn)).rejects.toThrow('db down');
	});
});

describe('accountLabel', () => {
	it.each([
		['claude-code', 'claude-oauth', 'Claude'],
		['codex', 'codex-oauth', 'ChatGPT'],
		['other', 'other-oauth', 'other-oauth']
	])('names runner %s as %s', (runner, credential, want) => {
		expect(accountLabel({ runner, credential })).toBe(want);
	});
});

describe('windowLabel', () => {
	it.each([
		['five_hour', '5 h'],
		['weekly', 'weekly'],
		['seven_day_opus', 'seven_day_opus'],
		['', 'limit']
	])('names %s %s', (type, want) => {
		expect(windowLabel(type)).toBe(want);
	});
});

describe('resetLabel', () => {
	afterEach(() => {
		vi.unstubAllEnvs();
	});

	it("writes a reported reset under the suite's UTC zone, an assumed one prefixed about", () => {
		expect(resetLabel({ resetsAt: '2026-12-10T09:05:00Z', resetKnown: true })).toBe('Thu 09:05 UTC');
		expect(resetLabel({ resetsAt: '2026-12-08T20:30:00Z', resetKnown: false })).toBe('about Tue 20:30 UTC');
	});

	it("writes the reset in the reader's time zone, its day included", () => {
		// Not UTC (the suite's zone): 02:05 UTC on Thursday is Wednesday evening in Toronto.
		vi.stubEnv('TZ', 'America/Toronto');
		expect(resetLabel({ resetsAt: '2026-12-10T02:05:00Z', resetKnown: true })).toBe('Wed 21:05 EST');
		expect(resetLabel({ resetsAt: '2026-07-10T02:05:00Z', resetKnown: false })).toBe('about Thu 22:05 EDT');
	});

	it('writes midnight as 00, not 24', () => {
		expect(resetLabel({ resetsAt: '2026-12-10T00:05:00Z', resetKnown: true })).toBe('Thu 00:05 UTC');
	});
});

describe('accountSummary', () => {
	it('names the windows of a limited account, in use or not', () => {
		const windows = [limitWindow({ type: 'five_hour', resetsAt: '2026-12-08T20:00:00Z' }), limitWindow()];
		expect(accountSummary(account({ windows }))).toBe('Claude: limited (5 h, weekly)');
		expect(accountSummary(account({ runner: 'codex', state: 'INACTIVE' }))).toBe(
			'ChatGPT: limited, not in use (weekly)'
		);
	});

	it("leaves out a limited account's windows a success followed", () => {
		const windows = [limitWindow({ type: 'five_hour', active: false }), limitWindow()];
		expect(accountSummary(account({ windows }))).toBe('Claude: limited (weekly)');
	});

	it('says a clear or unknown account without windows', () => {
		expect(accountSummary(account({ state: 'CLEAR', windows: [] }))).toBe('Claude: no limit hit');
		expect(accountSummary(account({ state: 'UNKNOWN', windows: [], lastSuccessAt: null }))).toBe(
			'Claude: no recent run'
		);
	});
});

describe('accountSummary with a usage reading', () => {
	it("shows a clear or unknown account's windows used, not their resets", () => {
		expect(accountSummary(account({ state: 'CLEAR', windows: [], usage: accountUsage() }))).toBe(
			'Claude: 5 h 12%, weekly 40%'
		);
		const usage = accountUsage({
			plan: 'plus',
			windows: [{ type: 'weekly', usedPercent: 80.5, resetsAt: null }]
		});
		expect(accountSummary(account({ runner: 'codex', state: 'UNKNOWN', windows: [], usage }))).toBe(
			'ChatGPT plus: weekly 81%'
		);
	});

	it("adds the usage after a limited account's windows", () => {
		const usage = accountUsage({
			state: 'LIMITED',
			windows: [{ type: 'weekly', usedPercent: 100, resetsAt: null }]
		});
		expect(accountSummary(account({ usage }))).toBe('Claude: limited (weekly); weekly 100%');
	});

	it('says a usage not read, and keeps the state of a clear one with no window', () => {
		const failed = accountUsage({
			state: 'ERROR',
			windows: [],
			error: 'claude: HTTP Unauthorized'
		});
		expect(accountSummary(account({ state: 'CLEAR', windows: [], usage: failed }))).toBe('Claude: usage not read');
		expect(accountSummary(account({ state: 'INACTIVE', usage: failed }))).toBe(
			'Claude: limited, not in use (weekly); usage not read'
		);
		expect(accountSummary(account({ state: 'CLEAR', windows: [], usage: null }))).toBe('Claude: no limit hit');
	});
});

describe('accountTitle', () => {
	afterEach(() => {
		vi.unstubAllEnvs();
	});

	it("lists a limited account's active windows' resets, then its usage's and the reading, one per line", () => {
		const windows = [
			limitWindow({ type: 'five_hour', resetsAt: '2026-12-08T20:00:00Z', resetKnown: false }),
			limitWindow({ active: false })
		];
		expect(accountTitle(account({ windows, usage: accountUsage() }))).toBe(
			[
				'5 h until about Tue 20:00 UTC',
				'5 h resets Wed 14:00 UTC',
				'weekly resets Thu 09:00 UTC',
				'usage read Wed 12:03 UTC'
			].join('\n')
		);
	});

	it("lists every window of an inactive account and none of a clear one's", () => {
		const windows = [limitWindow({ type: 'five_hour', active: false }), limitWindow()];
		expect(accountTitle(account({ state: 'INACTIVE', windows }))).toBe(
			'5 h until Thu 09:00 UTC\nweekly until Thu 09:00 UTC'
		);
		expect(accountTitle(account({ state: 'CLEAR', windows }))).toBeUndefined();
	});

	it('skips a usage window without a reset and gives the error of a usage not read', () => {
		const usage = accountUsage({ windows: [{ type: 'weekly', usedPercent: 80, resetsAt: null }] });
		expect(accountTitle(account({ state: 'CLEAR', windows: [], usage }))).toBe('usage read Wed 12:03 UTC');
		const failed = accountUsage({ state: 'ERROR', error: 'claude: HTTP Unauthorized' });
		expect(accountTitle(account({ state: 'CLEAR', windows: [], usage: failed }))).toBe('claude: HTTP Unauthorized');
	});

	it("writes the resets in the reader's time zone", () => {
		// Not UTC (the suite's zone): 09:00 UTC is 04:00 in Toronto.
		vi.stubEnv('TZ', 'America/Toronto');
		expect(accountTitle(account())).toBe('weekly until Thu 04:00 EST');
	});
});

describe('accountName', () => {
	it.each([
		['primary', 'primary (1)'],
		['secondary', 'secondary (2)'],
		['spare', 'spare'],
		['constructor', 'constructor'],
		['toString', 'toString'],
		[null, ''],
		[undefined, '']
	])('names %s as %j', (account, want) => {
		expect(accountName(account)).toBe(want);
	});
});

describe('chipLabel', () => {
	it('names the account in use after the provider and its plan', () => {
		expect(chipLabel(account({ usage: accountUsage({ account: 'primary' }) }))).toBe('Claude · primary (1)');
		const plus = accountUsage({ plan: 'plus', account: 'secondary' });
		expect(chipLabel(account({ runner: 'codex', usage: plus }))).toBe('ChatGPT plus · secondary (2)');
	});

	it('names the configured account, falling back on the one in use, and marks the default', () => {
		expect(chipLabel(account({ account: 'primary', default: true }))).toBe('Claude · primary (1) · default');
		expect(chipLabel(account({ account: 'secondary', default: false }))).toBe('Claude · secondary (2)');
		const used = accountUsage({ account: 'primary' });
		expect(chipLabel(account({ account: 'secondary', default: false, usage: used }))).toBe('Claude · secondary (2)');
		expect(chipLabel(account({ account: null, default: true, usage: used }))).toBe('Claude · primary (1)');
	});

	it('leaves the account out when it is not known', () => {
		expect(chipLabel(account({ usage: accountUsage() }))).toBe('Claude');
		expect(chipLabel(account({ usage: null }))).toBe('Claude');
	});

	it('heads the summary', () => {
		const usage = accountUsage({ account: 'secondary', state: 'ERROR', windows: [] });
		expect(accountSummary(account({ state: 'CLEAR', windows: [], usage }))).toBe(
			'Claude · secondary (2): usage not read'
		);
	});
});

describe('usageSummary', () => {
	it.each([
		['OK', 'under its limits'],
		['WARNING', 'near a limit'],
		['LIMITED', 'at a limit'],
		['ERROR', 'usage not read']
	] as const)('says %s with no window as %s', (state, want) => {
		expect(usageSummary(accountUsage({ state, windows: [] }))).toBe(want);
	});

	it('names a window of another length limit', () => {
		expect(
			usageSummary(
				accountUsage({
					windows: [{ type: '', usedPercent: 3, resetsAt: null }]
				})
			)
		).toBe('limit 3%');
	});
});

describe('accountTone', () => {
	it.each([
		['UNKNOWN', null, ''],
		['CLEAR', null, 'success'],
		['INACTIVE', null, 'warning'],
		['LIMITED', null, 'danger'],
		['UNKNOWN', 'OK', 'success'],
		['CLEAR', 'WARNING', 'warning'],
		['CLEAR', 'ERROR', 'warning'],
		['CLEAR', 'LIMITED', 'danger'],
		['INACTIVE', 'OK', 'warning'],
		['LIMITED', 'OK', 'danger']
	] as const)('tones a %s account with usage %s %s', (state, usageState, want) => {
		const usage = usageState ? accountUsage({ state: usageState }) : null;
		expect(accountTone(account({ state, usage }))).toBe(want);
	});
});

describe('usageTitle', () => {
	it('gives the error of a usage not read, else when it was read', () => {
		expect(usageTitle(account())).toBeUndefined();
		expect(
			usageTitle(
				account({
					usage: accountUsage({
						state: 'ERROR',
						error: 'codex: HTTP Unauthorized'
					})
				})
			)
		).toBe('codex: HTTP Unauthorized');
		expect(usageTitle(account({ usage: accountUsage() }))).toBe('usage read Wed 12:03 UTC');
	});
});

describe('needingYou', () => {
	it('keeps the limited accounts in use only', () => {
		const limited = account();
		const accounts = [
			limited,
			account({ state: 'INACTIVE' }),
			account({ state: 'UNKNOWN', windows: [] }),
			account({ state: 'CLEAR', windows: [] })
		];
		expect(needingYou(accounts)).toEqual([limited]);
	});
});

describe('remedy', () => {
	it('points a Claude account at the switch, others at the reset', () => {
		expect(remedy({ runner: 'claude-code' })).toBe(
			'Switch the Claude subscription (just kelos-claude-use primary|secondary) or wait for the reset.'
		);
		expect(remedy({ runner: 'codex' })).toBe('Wait for the reset.');
	});
});

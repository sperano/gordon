import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	accountLabel,
	accountSummary,
	LIMITS_QUERY,
	loadLimits,
	needingYou,
	remedy,
	resetLabel,
	windowLabel
} from './limits';
import { account, limitWindow } from './limits.fixture';

describe('loadLimits', () => {
	it('sends the limits query and returns its accounts', async () => {
		const accounts = [account()];
		let sent: unknown;
		const fetchFn: Fetch = async (_input, init) => {
			sent = JSON.parse(init.body as string);
			return new Response(JSON.stringify({ data: { accountLimits: accounts } }), { status: 200 });
		};
		expect(await loadLimits(fetchFn)).toEqual(accounts);
		expect(sent).toEqual({ query: LIMITS_QUERY, variables: {} });
		expect(LIMITS_QUERY).toMatch(
			/\baccountLimits\s*\{\s*credential runner state lastSuccessAt\s*windows \{ type stoppedAt resetsAt resetKnown active \}\s*\}/
		);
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
	it('writes a reported reset in UTC, an assumed one prefixed about', () => {
		expect(resetLabel({ resetsAt: '2026-12-10T09:05:00Z', resetKnown: true })).toBe('Thu 09:05 UTC');
		expect(resetLabel({ resetsAt: '2026-12-08T20:30:00Z', resetKnown: false })).toBe('about Tue 20:30 UTC');
	});
});

describe('accountSummary', () => {
	it('names the windows of a limited account, in use or not', () => {
		const windows = [limitWindow({ type: 'five_hour', resetsAt: '2026-12-08T20:00:00Z' }), limitWindow()];
		expect(accountSummary(account({ windows }))).toBe(
			'Claude: limited (5 h until Tue 20:00 UTC, weekly until Thu 09:00 UTC)'
		);
		expect(accountSummary(account({ runner: 'codex', state: 'INACTIVE' }))).toBe(
			'ChatGPT: limited, not in use (weekly until Thu 09:00 UTC)'
		);
	});

	it("leaves out a limited account's windows a success followed", () => {
		const windows = [limitWindow({ type: 'five_hour', active: false }), limitWindow()];
		expect(accountSummary(account({ windows }))).toBe('Claude: limited (weekly until Thu 09:00 UTC)');
	});

	it('says a clear or unknown account without windows', () => {
		expect(accountSummary(account({ state: 'CLEAR', windows: [] }))).toBe('Claude: no limit hit');
		expect(accountSummary(account({ state: 'UNKNOWN', windows: [], lastSuccessAt: null }))).toBe(
			'Claude: no recent run'
		);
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

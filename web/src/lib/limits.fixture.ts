// An account and a GitHub budget for the tests: every field set, overridable.
import type { GitHubRateLimit } from './githubLimits';
import type { AccountLimit, AccountUsage, LimitWindow } from './limits';

export function limitWindow(over: Partial<LimitWindow> = {}): LimitWindow {
	return {
		type: 'weekly',
		stoppedAt: '2026-12-08T15:00:00Z',
		resetsAt: '2026-12-10T09:00:00Z',
		resetKnown: true,
		active: true,
		...over
	};
}

export function account(over: Partial<AccountLimit> = {}): AccountLimit {
	return {
		credential: 'claude-oauth',
		runner: 'claude-code',
		state: 'LIMITED',
		windows: [limitWindow()],
		lastSuccessAt: '2026-12-08T14:00:00Z',
		usage: null,
		...over
	};
}

export function accountUsage(over: Partial<AccountUsage> = {}): AccountUsage {
	return {
		state: 'OK',
		plan: '',
		windows: [
			{ type: 'five_hour', usedPercent: 12.4, resetsAt: '2026-12-09T14:00:00Z' },
			{ type: 'weekly', usedPercent: 40, resetsAt: '2026-12-10T09:00:00Z' }
		],
		readAt: '2026-12-09T12:03:00Z',
		error: '',
		account: null,
		...over
	};
}

export function githubLimit(over: Partial<GitHubRateLimit> = {}): GitHubRateLimit {
	return {
		resource: 'core',
		limit: 9300,
		remaining: 8000,
		used: 1300,
		resetsAt: '2026-12-11T15:00:00Z',
		readAt: '2026-12-11T14:00:00Z',
		...over
	};
}

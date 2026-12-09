// An account for the tests: every field set, overridable.
import type { AccountLimit, LimitWindow } from './limits';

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
		...over
	};
}

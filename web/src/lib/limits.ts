// The agents' subscription accounts and their limits (the web API's
// accountLimits query): what Gordon learned from its runs' results, not
// from the providers, so a limit shows once a run stopped on it, with no
// percentage used.
import { graphql, type Fetch } from './api';

export const ACCOUNT_LIMIT_FIELDS = `credential runner state lastSuccessAt
    windows { type stoppedAt resetsAt resetKnown active }`;

export const LIMITS_QUERY = `query AccountLimits {
  accountLimits { ${ACCOUNT_LIMIT_FIELDS} }
}`;

export type AccountLimitState = 'UNKNOWN' | 'CLEAR' | 'LIMITED' | 'INACTIVE';

export interface LimitWindow {
	/** The agent image's limit-type (five_hour, weekly); '' for none. */
	type: string;
	stoppedAt: string;
	resetsAt: string;
	/** False when resetsAt is an hour after the stop, not a reported reset. */
	resetKnown: boolean;
	/** No run on the account succeeded since the stop. */
	active: boolean;
}

export interface AccountLimit {
	/** The credential Secret: claude-oauth, codex-oauth. */
	credential: string;
	/** The runner type using it: claude-code, codex. */
	runner: string;
	state: AccountLimitState;
	windows: LimitWindow[];
	lastSuccessAt: string | null;
}

/** Reads the accounts' limits. */
export async function loadLimits(fetchFn: Fetch): Promise<AccountLimit[]> {
	return (await graphql<{ accountLimits: AccountLimit[] }>(fetchFn, LIMITS_QUERY)).accountLimits;
}

const PROVIDERS: Record<string, string> = { 'claude-code': 'Claude', codex: 'ChatGPT' };

/** The account as the owner names it: its provider, else its credential. */
export function accountLabel(a: Pick<AccountLimit, 'runner' | 'credential'>): string {
	return PROVIDERS[a.runner] ?? a.credential;
}

const WINDOWS: Record<string, string> = { five_hour: '5 h', weekly: 'weekly' };

/** A window's name: 5 h, weekly, the reported type as is, or `limit` for none. */
export function windowLabel(type: string): string {
	return WINDOWS[type] ?? (type || 'limit');
}

/** What the header says of an account's state. */
export const STATE_LABELS: Record<AccountLimitState, string> = {
	UNKNOWN: 'no recent run',
	CLEAR: 'no limit hit',
	LIMITED: 'limited',
	INACTIVE: 'limited, not in use'
};

/** An account in the header: `Claude: limited (weekly until Thu 09:00
 * UTC)`; the windows only for a limited or inactive account: a limited
 * one's active windows (as the inbox card), an inactive one's all. */
export function accountSummary(a: AccountLimit): string {
	const text = `${accountLabel(a)}: ${STATE_LABELS[a.state]}`;
	if (a.state !== 'LIMITED' && a.state !== 'INACTIVE') {
		return text;
	}
	const windows = a.state === 'LIMITED' ? a.windows.filter((w) => w.active) : a.windows;
	return `${text} (${windows.map((w) => `${windowLabel(w.type)} until ${resetLabel(w)}`).join(', ')})`;
}

/** The accounts that need the owner: the ones in use and limited. */
export function needingYou(accounts: AccountLimit[]): AccountLimit[] {
	return accounts.filter((a) => a.state === 'LIMITED');
}

/** A reset time as the page writes it, in UTC (the agents' limit
 * messages give UTC): `Thu 09:00 UTC`, prefixed `about` when Gordon
 * only assumed it. */
export function resetLabel(w: Pick<LimitWindow, 'resetsAt' | 'resetKnown'>): string {
	const at = new Date(w.resetsAt);
	const day = at.toLocaleDateString('en-US', { weekday: 'short', timeZone: 'UTC' });
	const time = at.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: 'UTC' });
	return `${w.resetKnown ? '' : 'about '}${day} ${time} UTC`;
}

/** The command that switches the Claude subscription the agents use. */
export const CLAUDE_SWITCH = 'just kelos-claude-use primary|secondary';

/** What the owner can do about a limited account in use. */
export function remedy(a: Pick<AccountLimit, 'runner'>): string {
	return a.runner === 'claude-code'
		? `Switch the Claude subscription (${CLAUDE_SWITCH}) or wait for the reset.`
		: 'Wait for the reset.';
}

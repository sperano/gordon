// The agents' subscription accounts and their limits (the web API's
// accountLimits query): what Gordon learned from its runs' results (a
// limit shows once a run stopped on it) and, for an account whose token
// the deployment gives Gordon, the share of each window used as its
// provider reports it.
import { graphql, type Fetch } from './api';
import type { GitHubRateLimit } from './githubLimits';

export const ACCOUNT_LIMIT_FIELDS = `credential runner account default state lastSuccessAt
    windows { type stoppedAt resetsAt resetKnown active }`;

/** The header's accounts query: the limits and the usage (the inbox's
 * leaves the usage out, so only the header asks the providers). */
export const LIMITS_QUERY = `query AccountLimits {
  accountLimits { ${ACCOUNT_LIMIT_FIELDS}
    usage { state plan readAt error account windows { type usedPercent resetsAt } } }
}`;

/** The header's GitHub query, apart from the accounts' so a failed read
 * of either leaves the other shown. */
export const GITHUB_LIMITS_QUERY = `query GitHubRateLimits {
  githubRateLimits { resource limit remaining used resetsAt readAt }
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

export type UsageState = 'OK' | 'WARNING' | 'LIMITED' | 'ERROR';

export interface UsageWindow {
	/** five_hour, weekly; '' for another length. */
	type: string;
	/** The share used, 0 to 100. */
	usedPercent: number;
	resetsAt: string | null;
}

/** What the account's provider says of its windows. */
export interface AccountUsage {
	state: UsageState;
	/** The plan the provider named (ChatGPT: plus, pro); '' for none. */
	plan: string;
	windows: UsageWindow[];
	readAt: string;
	/** For ERROR: why it was not read; '' otherwise. */
	error: string;
	/** The account in use (primary, secondary); null when not known. */
	account: string | null;
}

export interface AccountLimit {
	/** The credential Secret: claude-oauth, codex-oauth. */
	credential: string;
	/** The runner type using it: claude-code, codex. */
	runner: string;
	/** The runner's name of the account (primary, secondary); null for a runner without accounts (undefined when the query did not ask). */
	account?: string | null;
	/** Whether it is its runner's default account. */
	default?: boolean;
	state: AccountLimitState;
	windows: LimitWindow[];
	lastSuccessAt: string | null;
	/** Null when Gordon has no token for the account; undefined when the
	 * query did not ask (the inbox's). */
	usage?: AccountUsage | null;
}

/** What the header shows: the accounts and the GitHub App's budgets. */
export interface HeaderLimits {
	accounts: AccountLimit[];
	/** Null when the GitHub read failed. */
	github: GitHubRateLimit[] | null;
}

/** Reads the accounts' limits and the GitHub App's rate limits in two
 * queries: a failed accounts read throws, a failed GitHub read answers
 * github null. */
export async function loadLimits(fetchFn: Fetch): Promise<HeaderLimits> {
	const [accounts, github] = await Promise.all([
		graphql<{ accountLimits: AccountLimit[] }>(fetchFn, LIMITS_QUERY).then((d) => d.accountLimits),
		graphql<{ githubRateLimits: GitHubRateLimit[] }>(fetchFn, GITHUB_LIMITS_QUERY).then(
			(d) => d.githubRateLimits,
			() => null
		)
	]);
	return { accounts, github };
}

const PROVIDERS: Record<string, string> = {
	'claude-code': 'Claude',
	codex: 'ChatGPT'
};

/** The account as the owner names it: its provider, else its credential. */
export function accountLabel(a: Pick<AccountLimit, 'runner' | 'credential'>): string {
	return PROVIDERS[a.runner] ?? a.credential;
}

/** The subscriptions' numbers, as `just kelos-claude-use` names them. */
const ACCOUNT_NUMBERS: ReadonlyMap<string, number> = new Map([
	['primary', 1],
	['secondary', 2]
]);

/** The account in use as the header names it: `primary (1)`, another
 * name as is, '' when not known. */
export function accountName(account: string | null | undefined): string {
	if (!account) {
		return '';
	}
	const n = ACCOUNT_NUMBERS.get(account);
	return n === undefined ? account : `${account} (${n})`;
}

/** What marks the runner's default account in its chip. */
const DEFAULT_MARK = ' · default';

/** The chip's label: the provider, its plan, then the account (the
 * configured one, else the one in use): `Claude · primary (1)`,
 * `Claude · primary (1) · default`, `ChatGPT plus`. */
export function chipLabel(a: AccountLimit): string {
	const label = a.usage?.plan ? `${accountLabel(a)} ${a.usage.plan}` : accountLabel(a);
	const name = accountName(a.account || a.usage?.account);
	if (!name) {
		return label;
	}
	return `${label} · ${name}${a.account && a.default ? DEFAULT_MARK : ''}`;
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

/** An account in the header: `Claude: limited (weekly)`; the windows
 * only for a limited or inactive account: a limited one's active windows
 * (as the inbox card), an inactive one's all. With its usage read, a
 * clear or unknown account shows it instead (`Claude: 5 h 12%, weekly
 * 40%`), a limited or inactive one after its windows. The label names
 * the account in use when known (chipLabel). The resets are left to the
 * chip's tooltip (accountTitle). */
export function accountSummary(a: AccountLimit): string {
	const label = chipLabel(a);
	const usage = a.usage ? usageSummary(a.usage) : '';
	if (a.state !== 'LIMITED' && a.state !== 'INACTIVE') {
		return `${label}: ${usage || STATE_LABELS[a.state]}`;
	}
	const windows = limitedWindows(a).map((w) => windowLabel(w.type));
	const text = `${label}: ${STATE_LABELS[a.state]} (${windows.join(', ')})`;
	return usage ? `${text}; ${usage}` : text;
}

/** The stopped windows the header names: a limited account's active
 * ones, an inactive one's all, none for another state. */
function limitedWindows(a: AccountLimit): LimitWindow[] {
	switch (a.state) {
		case 'LIMITED':
			return a.windows.filter((w) => w.active);
		case 'INACTIVE':
			return a.windows;
		default:
			return [];
	}
}

/** A usage reading as the header writes it: each window's share used,
 * `usage not read` for ERROR, the state for no window. */
export function usageSummary(u: AccountUsage): string {
	if (u.state === 'ERROR') {
		return 'usage not read';
	}
	if (u.windows.length === 0) {
		return USAGE_LABELS[u.state];
	}
	return u.windows.map((w) => `${windowLabel(w.type)} ${Math.round(w.usedPercent)}%`).join(', ');
}

/** The resets an account's chip shows on hover, one per line, in the
 * reader's time zone: each stopped window's (`weekly until Thu 09:00
 * UTC`), then each usage window's with a reset (`5 h resets Wed 14:00
 * UTC`), then the reading (usageTitle); undefined for none of them. */
export function accountTitle(a: AccountLimit): string | undefined {
	const lines = limitedWindows(a).map((w) => `${windowLabel(w.type)} until ${resetLabel(w)}`);
	if (a.usage && a.usage.state !== 'ERROR') {
		for (const w of a.usage.windows) {
			if (w.resetsAt) {
				lines.push(`${windowLabel(w.type)} resets ${resetLabel({ resetsAt: w.resetsAt, resetKnown: true })}`);
			}
		}
	}
	const reading = usageTitle(a);
	if (reading) {
		lines.push(reading);
	}
	return lines.length > 0 ? lines.join('\n') : undefined;
}

/** What the header says of a usage reading with no window. */
const USAGE_LABELS: Record<UsageState, string> = {
	OK: 'under its limits',
	WARNING: 'near a limit',
	LIMITED: 'at a limit',
	ERROR: 'usage not read'
};

export type Tone = '' | 'success' | 'warning' | 'danger';

const TONE_RANK: Tone[] = ['', 'success', 'warning', 'danger'];
const STATE_TONES: Record<AccountLimitState, Tone> = {
	UNKNOWN: '',
	CLEAR: 'success',
	LIMITED: 'danger',
	INACTIVE: 'warning'
};
const USAGE_TONES: Record<UsageState, Tone> = {
	OK: 'success',
	WARNING: 'warning',
	LIMITED: 'danger',
	ERROR: 'warning'
};

/** An account's chip tone: the graver of its runs' state's and its
 * usage's. */
export function accountTone(a: AccountLimit): Tone {
	const tones = [STATE_TONES[a.state], a.usage ? USAGE_TONES[a.usage.state] : ''];
	return tones.reduce((worst, t) => (TONE_RANK.indexOf(t) > TONE_RANK.indexOf(worst) ? t : worst), '');
}

/** The reading's line of the chip's tooltip: why the usage was not
 * read, else when it was. */
export function usageTitle(a: AccountLimit): string | undefined {
	if (!a.usage) {
		return undefined;
	}
	if (a.usage.state === 'ERROR') {
		return a.usage.error;
	}
	return `usage read ${resetLabel({ resetsAt: a.usage.readAt, resetKnown: true })}`;
}

/** The accounts that need the owner: the ones in use and limited. */
export function needingYou(accounts: AccountLimit[]): AccountLimit[] {
	return accounts.filter((a) => a.state === 'LIMITED');
}

/** A time's weekday, its hour and minute (24 h) and its zone's short
 * name, in the reader's time zone. */
const RESET_FORMAT: Intl.DateTimeFormatOptions = {
	weekday: 'short',
	hour: '2-digit',
	minute: '2-digit',
	hourCycle: 'h23',
	timeZoneName: 'short'
};

/** A reset time as the page writes it, in the reader's time zone:
 * `Thu 09:00 UTC`, `Thu 04:00 EST`, prefixed `about` when Gordon only
 * assumed it. */
export function resetLabel(w: Pick<LimitWindow, 'resetsAt' | 'resetKnown'>): string {
	// Built per call: a formatter keeps the zone it was made in.
	const parts = new Intl.DateTimeFormat('en-US', RESET_FORMAT).formatToParts(new Date(w.resetsAt));
	const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? '';
	return `${w.resetKnown ? '' : 'about '}${part('weekday')} ${part('hour')}:${part('minute')} ${part('timeZoneName')}`;
}

/** The command that switches the Claude subscription the agents use. */
export const CLAUDE_SWITCH = 'just kelos-claude-use primary|secondary';

/** What the owner can do about a limited account in use. */
export function remedy(a: Pick<AccountLimit, 'runner'>): string {
	return a.runner === 'claude-code'
		? `Switch the Claude subscription (${CLAUDE_SWITCH}) or wait for the reset.`
		: 'Wait for the reset.';
}

// The GitHub App installation's API rate limits (the web API's
// githubRateLimits query): the budget Gordon's GitHub reads and writes
// and every agent's GH_TOKEN share, as the worker last read it.
import { resetLabel, type Tone } from './limits';

export interface GitHubRateLimit {
	/** GitHub's name for the budget: core (the REST API), graphql. */
	resource: string;
	limit: number;
	remaining: number;
	used: number;
	resetsAt: string;
	/** When the worker read it. */
	readAt: string;
}

/** The share of a budget left at or below which its chip warns. */
export const LOW_SHARE = 0.1;

/** The scale of a share written as a percent. */
const PERCENT = 100;

const RESOURCES: Record<string, string> = { core: 'GitHub', graphql: 'GitHub GraphQL' };

/** A budget as the owner names it: GitHub for the REST API's. */
export function githubLabel(resource: string): string {
	return RESOURCES[resource] ?? `GitHub ${resource}`;
}

/** The whole percent of a budget left, rounded down so a budget in use
 * never reads 100%; 0 for a budget without a limit. */
export function leftPercent(l: GitHubRateLimit): number {
	if (l.limit <= 0) {
		return 0;
	}
	return Math.floor((Math.max(l.remaining, 0) * PERCENT) / l.limit);
}

/** A budget in the header as the share left, its reset in the reader's
 * time zone: `GitHub: 86% left (resets Fri 10:00 EST)`. */
export function githubSummary(l: GitHubRateLimit): string {
	return `${githubLabel(l.resource)}: ${leftPercent(l)}% left (resets ${resetLabel({ resetsAt: l.resetsAt, resetKnown: true })})`;
}

/** A budget's chip tone: danger once spent, warning at LOW_SHARE left or
 * less, success above. */
export function githubTone(l: GitHubRateLimit): Tone {
	if (l.remaining <= 0) {
		return 'danger';
	}
	return l.remaining <= l.limit * LOW_SHARE ? 'warning' : 'success';
}

/** The chip's tooltip: the exact counts and when they were read. */
export function githubTitle(l: GitHubRateLimit): string {
	return `${l.remaining}/${l.limit} left, ${l.used} used; read ${resetLabel({ resetsAt: l.readAt, resetKnown: true })}`;
}

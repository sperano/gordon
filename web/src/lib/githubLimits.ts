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

/** The query's fields, asked beside the accounts' limits. */
export const GITHUB_LIMIT_FIELDS = 'githubRateLimits { resource limit remaining used resetsAt readAt }';

/** The share of a budget left at or below which its chip warns. */
export const LOW_SHARE = 0.1;

const RESOURCES: Record<string, string> = { core: 'GitHub', graphql: 'GitHub GraphQL' };

/** A budget as the owner names it: GitHub for the REST API's. */
export function githubLabel(resource: string): string {
	return RESOURCES[resource] ?? `GitHub ${resource}`;
}

/** A budget in the header: `GitHub: 8000/9300 left (resets Fri 15:00 UTC)`. */
export function githubSummary(l: GitHubRateLimit): string {
	return `${githubLabel(l.resource)}: ${l.remaining}/${l.limit} left (resets ${resetLabel({ resetsAt: l.resetsAt, resetKnown: true })})`;
}

/** A budget's chip tone: danger once spent, warning at LOW_SHARE left or
 * less, success above. */
export function githubTone(l: GitHubRateLimit): Tone {
	if (l.remaining <= 0) {
		return 'danger';
	}
	return l.remaining <= l.limit * LOW_SHARE ? 'warning' : 'success';
}

/** The chip's tooltip: what is used and when it was read. */
export function githubTitle(l: GitHubRateLimit): string {
	return `${l.used} used; read ${resetLabel({ resetsAt: l.readAt, resetKnown: true })}`;
}

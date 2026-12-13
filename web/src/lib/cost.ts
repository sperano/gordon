// A task's cost tab: what its runs' runners reported, summed by Gordon
// from its stored run streams (the task query's cost). The amounts are
// decimal strings and are rounded as strings, never through a float.
import { graphql, type Fetch } from './api';
import type { TaskStatus } from './thread';

const TOKENS = 'tokens { input output cacheRead cacheWrite reasoning }';

export const COST_QUERY = `query TaskCost($id: ID!) {
  task(id: $id) {
    id vikunjaId project title status
    cost {
      status costUSD omittedRuns ${TOKENS}
      runs {
        taskUid runName runner final status costUSD notes createdAt ${TOKENS}
        attempts { id status costUSD source ${TOKENS} }
      }
    }
  }
}`;

export type CostStatus = 'COMPLETE' | 'PARTIAL' | 'UNKNOWN';

export interface Tokens {
	input: number;
	output: number;
	cacheRead: number;
	cacheWrite: number;
	reasoning: number;
}

export interface AttemptCost {
	id: string;
	status: CostStatus;
	costUSD: string | null;
	source: string;
	tokens: Tokens;
}

export interface RunCost {
	taskUid: string;
	runName: string;
	runner: string | null;
	final: boolean;
	status: CostStatus;
	costUSD: string | null;
	notes: string[];
	createdAt: string;
	tokens: Tokens;
	attempts: AttemptCost[];
}

export interface TaskCost {
	status: CostStatus;
	costUSD: string | null;
	omittedRuns: number;
	tokens: Tokens;
	runs: RunCost[];
}

export interface CostPageData {
	id: string;
	vikunjaId: number | null;
	project: string;
	title: string;
	status: TaskStatus;
	cost: TaskCost;
}

/** Reads task id's cost; null when there is no such task. */
export async function loadCost(fetchFn: Fetch, id: string): Promise<CostPageData | null> {
	return (await graphql<{ task: CostPageData | null }>(fetchFn, COST_QUERY, { id })).task;
}

/** Each note's words: why a figure is not complete. */
export const NOTE_TEXT: Record<string, string> = {
	'in-progress': 'still running: more usage may come',
	'no-usage-reported': 'an attempt reported no usage',
	'cost-not-reported': 'the runner reported no cost',
	'events-dropped': 'some usage events were dropped: a lower bound'
};

export function noteText(note: string): string {
	return NOTE_TEXT[note] ?? note;
}

const DECIMAL = /^(\d+)(?:\.(\d+))?$/;
const CENTS_PER_DOLLAR = 100n;
const CENT_DIGITS = 2;
const HALF_DIGIT = '5';
const dollars = new Intl.NumberFormat('en-US');

/**
 * An amount as the page writes it. Unknown (or no amount) is "unknown",
 * never $0. Complete rounds half up to the cent ("under $0.01" for a
 * positive amount that rounds to zero); partial is a lower bound, so it
 * rounds down ("at least $x", "more than $0.00" under a cent).
 */
export function formatCost(cost: string | null, status: CostStatus): string {
	const m = cost === null || status === 'UNKNOWN' ? null : DECIMAL.exec(cost);
	if (!m) {
		return 'unknown';
	}
	const fraction = m[2] ?? '';
	const padded = fraction.padEnd(CENT_DIGITS, '0');
	let cents = BigInt(m[1]) * CENTS_PER_DOLLAR + BigInt(padded.slice(0, CENT_DIGITS));
	const rest = padded.slice(CENT_DIGITS);
	const positive = /[1-9]/.test(m[1] + fraction);
	if (status === 'COMPLETE' && rest !== '' && rest[0] >= HALF_DIGIT) {
		cents += 1n;
	}
	if (cents === 0n && positive) {
		return status === 'COMPLETE' ? 'under $0.01' : 'more than $0.00';
	}
	const text = `$${dollars.format(cents / CENTS_PER_DOLLAR)}.${String(cents % CENTS_PER_DOLLAR).padStart(CENT_DIGITS, '0')}`;
	return status === 'PARTIAL' ? `at least ${text}` : text;
}

/** The cost tab of a task (the app's route; see route.ts). */
export function costHref(id: string): string {
	return `/tasks/${encodeURIComponent(id)}/cost`;
}

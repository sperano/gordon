// What became of the owner's go or no-go once it is sent: the mutation
// only queues it, so the page asks its stored command what the worker made
// of it (commandOutcome) and says sent, approved or rejected, refused and
// why, or that Gordon has not said yet.
import { notDoneText, UNKNOWN_OUTCOME_TEXT, type Outcome } from './commands';
import { pollOutcomes } from './outbox.svelte';
import type { Decision } from './subtasks';

/** A decision Gordon stored. */
export interface SentDecision {
	decision: Decision;
	/** The task it was sent on: the proposals' parent. */
	task: string;
	/** The idempotency key it was stored under. */
	key: string;
	/** The proposals it names. */
	proposals: string[];
	/** Whether Gordon already held the key. */
	duplicate: boolean;
}

/** How a decision's line reads: its tone picks its colors; an alert is announced at once. */
export interface DecisionView {
	text: string;
	tone: 'info' | 'success' | 'danger' | 'neutral';
	role: 'status' | 'alert';
}

/** Reads what became of the command stored on task under key (commandOutcome). */
export type ReadOutcome = (task: string, key: string) => Promise<Outcome>;

/** How each decision is named before Gordon applied it. */
const SUBJECTS: Record<Decision, string> = { approve: 'Go', start: 'Go and start', reject: 'No-go' };

/** What each decision did once applied. */
const DONE: Record<Decision, string> = {
	approve: 'approved',
	start: 'approved and the chain started',
	reject: 'rejected'
};

function subject(d: SentDecision): string {
	const n = d.proposals.length;
	const what = n === 0 ? 'every proposal' : n === 1 ? '1 proposal' : `${n} proposals`;
	return `${SUBJECTS[d.decision]} for ${what}`;
}

function done(d: SentDecision): string {
	const n = d.proposals.length;
	const what = n === 0 ? 'Every proposal' : n === 1 ? '1 proposal' : `${n} proposals`;
	return `${what} ${DONE[d.decision]}.`;
}

/**
 * The line of a sent decision: its refusal or failure once Gordon says so;
 * approved or rejected once its command is recorded or the page shows its
 * proposals decided (applied); else sent, waiting for Gordon, until the
 * page stops asking (unknown).
 */
export function decisionView(d: SentDecision, outcome: Outcome, applied: boolean): DecisionView {
	if (outcome.state === 'refused' || outcome.state === 'failed') {
		const quiet = outcome.state === 'refused' && outcome.unchanged;
		return {
			text: `${subject(d)} ${notDoneText(outcome)}.`,
			tone: quiet ? 'neutral' : 'danger',
			role: quiet ? 'status' : 'alert'
		};
	}
	if (outcome.state === 'recorded' || applied) {
		return { text: done(d), tone: 'success', role: 'status' };
	}
	if (outcome.state === 'unknown') {
		return { text: `${subject(d)} ${UNKNOWN_OUTCOME_TEXT}.`, tone: 'neutral', role: 'status' };
	}
	const sent = d.duplicate ? 'was already sent' : 'sent';
	return { text: `${subject(d)} ${sent}: waiting for Gordon to apply it.`, tone: 'info', role: 'status' };
}

/** Whether Gordon said the decision did nothing: the page has nothing left to wait for. */
export function didNothing(outcome: Outcome): boolean {
	return outcome.state === 'refused' || outcome.state === 'failed';
}

/** The last decision a page sent and what its command was read to say. */
export class DecisionTracker {
	sent: SentDecision | undefined = $state.raw();
	outcome: Outcome = $state.raw({ state: 'waiting' });
	private stop: (() => void) | undefined;
	private closed = false;

	/**
	 * Follows d: asks read every pollMs, in visible time up to limitMs (then
	 * unknown), and calls onrecorded once the worker acted on it. Without a
	 * read, only the page's proposals say it was applied.
	 */
	track(d: SentDecision, read: ReadOutcome | undefined, pollMs: number, limitMs: number, onrecorded: () => void): void {
		this.clear();
		if (this.closed) {
			return;
		}
		this.sent = d;
		this.outcome = { state: 'waiting' };
		if (!read) {
			return;
		}
		this.stop = pollOutcomes(
			[d.key],
			(key) => key,
			(key) => read(d.task, key),
			(_key, o) => {
				if (this.sent !== d) {
					return;
				}
				this.outcome = o;
				if (o.state === 'recorded') {
					onrecorded();
				}
			},
			pollMs,
			limitMs
		);
	}

	/** Forgets the decision: a new one is under way. */
	clear(): void {
		this.stop?.();
		this.stop = undefined;
		this.sent = undefined;
		this.outcome = { state: 'waiting' };
	}

	/** Forgets the decision for good: the page went, so a decision whose
	 * request was still in flight starts no poll. */
	close(): void {
		this.closed = true;
		this.clear();
	}
}

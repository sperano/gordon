// What became of a plan command (approve-plan, keep-plan, plan-now) once
// sent: the mutation only queues it, so the panel asks what its stored
// command became of it (commandOutcome), the same way a subtask decision
// does (decision.svelte.ts), under its own revision-keyed shape.
import { pollOutcomes } from './outbox.svelte';
import type { Outcome } from './commands';

export type PlanCommandKind = 'approve' | 'keep' | 'request-changes' | 'edit-plan';

/** A plan command Gordon stored. */
export interface SentPlanCommand {
	kind: PlanCommandKind;
	revision: number;
	key: string;
	/** Whether Gordon already held the key. */
	duplicate: boolean;
}

/** Reads what became of the command stored under key (commandOutcome). */
export type ReadPlanOutcome = (key: string) => Promise<Outcome>;

/** The last plan command a page sent and what its command was read to say. */
export class PlanCommandTracker {
	sent: SentPlanCommand | undefined = $state.raw();
	outcome: Outcome = $state.raw({ state: 'waiting' });
	private stop: (() => void) | undefined;
	private closed = false;

	/**
	 * Follows d: asks read every pollMs, in visible time up to limitMs (then
	 * unknown), and calls onrecorded once the worker acted on it.
	 */
	track(d: SentPlanCommand, read: ReadPlanOutcome | undefined, pollMs: number, limitMs: number, onrecorded: () => void): void {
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
			(key) => read(key),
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

	/** Forgets the command: a new one is under way. */
	clear(): void {
		this.stop?.();
		this.stop = undefined;
		this.sent = undefined;
		this.outcome = { state: 'waiting' };
	}

	/** Forgets the command for good: the page went. */
	close(): void {
		this.closed = true;
		this.clear();
	}
}

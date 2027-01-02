// What became of a command a panel sent (a planning command: plan-now,
// cancel-planning): the mutation only queues it, so the panel asks what
// its stored command became of it (commandOutcome), the same way a
// subtask decision does (decision.svelte.ts).
import { pollOutcomes } from './outbox.svelte';
import type { Outcome } from './commands';

/** Reads what became of the command stored under key (commandOutcome). */
export type ReadPlanOutcome = (key: string) => Promise<Outcome>;

/** What one sent command of a kind, under a key, needs to be tracked. */
export interface SentCommand {
	kind: string;
	key: string;
	/** Whether Gordon already held the key. */
	duplicate: boolean;
}

/**
 * The last command of its kind a panel sent and what it was read to say
 * (commandOutcome, polled through ReadPlanOutcome), generic over what the
 * caller's sent shape carries beyond a key and a kind (a planning
 * command's: PlanningCommandTracker).
 */
export class CommandTracker<TSent extends SentCommand> {
	sent: TSent | undefined = $state.raw();
	outcome: Outcome = $state.raw({ state: 'waiting' });
	private stop: (() => void) | undefined;
	private closed = false;

	/**
	 * Follows d: asks read every pollMs, in visible time up to limitMs (then
	 * unknown), and calls onrecorded once the worker acted on it.
	 */
	track(d: TSent, read: ReadPlanOutcome | undefined, pollMs: number, limitMs: number, onrecorded: () => void): void {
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

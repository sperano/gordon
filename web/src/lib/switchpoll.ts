// Reading the global chat's Session while it switches templates: a swap
// emits no task event, so the chat's header and Settings read it again
// until the switch is over. One read at a time, the newest answer wins,
// no read while the tab is hidden, and the poll gives up after a while.
import type { GlobalChat } from './globalchat';

/** How long a switch is read again at most before the poll gives up. */
export const SWITCH_POLL_LIMIT_MS = 10 * 60_000;

/** Applies the newest of the answers it is handed, dropping one older than the last applied. */
export class SessionReads {
	private issued = 0;
	private applied = 0;
	private pending = 0;

	constructor(
		private readonly apply: (chat: GlobalChat) => void,
		private readonly fail: (e: unknown) => void
	) {}

	/** True while a read has not answered. */
	get busy(): boolean {
		return this.pending > 0;
	}

	/** Awaits op and applies its answer, or reports its failure (to fail
	 * when given), unless a newer answer was applied meanwhile. */
	async run(op: () => Promise<GlobalChat>, fail: (e: unknown) => void = this.fail): Promise<void> {
		const seq = ++this.issued;
		this.pending++;
		try {
			const chat = await op();
			if (seq > this.applied) {
				this.applied = seq;
				this.apply(chat);
			}
		} catch (e) {
			if (seq > this.applied) {
				fail(e);
			}
		} finally {
			this.pending--;
		}
	}
}

/** Calls read every pollMs until limitMs passed, skipping a tick while the
 * tab is hidden or the last read has not answered; returns the stop. */
export function pollSwitch(
	reads: SessionReads,
	read: () => Promise<GlobalChat>,
	pollMs: number,
	limitMs: number = SWITCH_POLL_LIMIT_MS
): () => void {
	const until = Date.now() + limitMs;
	const timer = setInterval(() => {
		if (Date.now() > until) {
			clearInterval(timer);
		} else if (document.visibilityState !== 'hidden' && !reads.busy) {
			void reads.run(read);
		}
	}, pollMs);
	return () => clearInterval(timer);
}

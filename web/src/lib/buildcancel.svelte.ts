// The cancels sent from the builds page, shared by its views (the queue
// cards and the list) so a switch of view keeps them: the build waiting
// for Confirm or Keep, those sent and not answered yet, and each build's
// last answer until it is dismissed.
import { SvelteMap, SvelteSet } from 'svelte/reactivity';
import { cancelText, cancelTone, type Build } from './builds';
import type { Watched } from './newtaskoutcome';
import { queueKey, type CancelControls } from './buildsview';

/** A cancel's answer as the view shows it. */
export interface CancelNotice {
	text: string;
	tone: 'success' | 'warning' | 'danger';
	/** The queue of the build it answers (queueKey): its card shows it. */
	queue: string;
}

/** The fields of a build a cancel needs: its id and its queue. */
export type CancelTarget = Pick<Build, 'id' | 'image' | 'environment'>;

export class BuildCancels {
	/** The builds a cancel was sent for and not answered yet. */
	readonly cancelling = new SvelteSet<string>();
	/** The build whose cancel waits for Confirm or Keep. */
	confirming = $state<string>();
	/**
	 * Each build's last cancel answer, until its next cancel or its dismissal:
	 * one per build, so cancels answered together never hide each other.
	 */
	readonly notices = new SvelteMap<string, CancelNotice>();

	/** Sends the cancel of a build under a fresh key and resolves what became of it. */
	readonly #cancel: (id: string) => Promise<Watched>;

	constructor(cancel: (id: string) => Promise<Watched>) {
		this.#cancel = cancel;
	}

	async confirm(build: CancelTarget): Promise<void> {
		const { id } = build;
		const queue = queueKey(build);
		this.confirming = undefined;
		this.cancelling.add(id);
		try {
			const result = await this.#cancel(id);
			this.notices.set(id, {
				text: cancelText(id, result),
				tone: cancelTone(result),
				queue
			});
		} catch (e) {
			this.notices.set(id, {
				text: `Could not cancel build ${id}: ${e instanceof Error ? e.message : String(e)}`,
				tone: 'danger',
				queue
			});
		} finally {
			this.cancelling.delete(id);
		}
	}

	/** A build's cancel controls; none while the snapshot is not live. */
	controls(build: CancelTarget, live: boolean): CancelControls | undefined {
		if (!live) {
			return undefined;
		}
		return {
			confirming: this.confirming === build.id,
			cancelling: this.cancelling.has(build.id),
			onask: () => (this.confirming = build.id),
			onconfirm: () => void this.confirm(build),
			onkeep: () => (this.confirming = undefined)
		};
	}
}

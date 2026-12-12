// The cancels sent from one view of the builds (a queue's card, or the
// list): the build waiting for Confirm or Keep, those sent and not
// answered yet, and each build's last answer until it is dismissed.
import { SvelteMap, SvelteSet } from 'svelte/reactivity';
import { cancelText, cancelTone, type Build, type CancelResult } from './builds';
import type { CancelControls } from './buildsview';

/** A cancel's answer as the view shows it. */
export interface CancelNotice {
	text: string;
	tone: 'success' | 'warning' | 'danger';
}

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

	readonly #cancel: (id: string) => Promise<CancelResult>;

	constructor(cancel: (id: string) => Promise<CancelResult>) {
		this.#cancel = cancel;
	}

	async confirm(id: string): Promise<void> {
		this.confirming = undefined;
		this.cancelling.add(id);
		try {
			const result = await this.#cancel(id);
			this.notices.set(id, {
				text: cancelText(id, result),
				tone: cancelTone(result)
			});
		} catch (e) {
			this.notices.set(id, {
				text: `Could not cancel build ${id}: ${e instanceof Error ? e.message : String(e)}`,
				tone: 'danger'
			});
		} finally {
			this.cancelling.delete(id);
		}
	}

	/** A build's cancel controls; none while the snapshot is not live. */
	controls(build: Pick<Build, 'id'>, live: boolean): CancelControls | undefined {
		if (!live) {
			return undefined;
		}
		return {
			confirming: this.confirming === build.id,
			cancelling: this.cancelling.has(build.id),
			onask: () => (this.confirming = build.id),
			onconfirm: () => void this.confirm(build.id),
			onkeep: () => (this.confirming = undefined)
		};
	}
}

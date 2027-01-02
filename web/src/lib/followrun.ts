// The thread's item keys, and the run block the page scrolls to once the
// owner approved and started the task's plan: the first run the thread
// did not hold when the start was sent.
import type { Outcome } from './commands';
import type { ThreadItem } from './placeruns';

/** An item's key in the thread. */
export function itemKey(item: ThreadItem): string {
	switch (item.kind) {
		case 'entry':
			return `e${item.entry.id}`;
		case 'run':
			return `r${item.uid}`;
		default:
			return `w${item.run}`;
	}
}

/** The keys of the thread's run blocks, waiting or stored. */
export function runKeys(items: ThreadItem[]): Set<string> {
	return new Set(items.filter((i) => i.kind !== 'entry').map(itemKey));
}

/** The key of the first run block of items not in before, or undefined. */
export function firstNewRun(items: ThreadItem[], before: Set<string>): string | undefined {
	return items.filter((i) => i.kind !== 'entry').map(itemKey).find((k) => !before.has(k));
}

/**
 * Whether an approval's outcome means no run is coming to follow: Gordon
 * refused or failed it, or the panel stopped asking (unknown) without
 * hearing it was recorded.
 */
export function approvalEnded(o: Outcome): boolean {
	return o.state === 'refused' || o.state === 'failed' || o.state === 'unknown';
}

/** The key of the thread's last run block, waiting or stored (the live run's, Live log scrolls to it); undefined without one. */
export function lastRunKey(items: ThreadItem[]): string | undefined {
	return [...runKeys(items)].at(-1);
}

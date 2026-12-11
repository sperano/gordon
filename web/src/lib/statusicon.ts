import type { TaskStatus } from './thread';

/** The viewBox the status icons are drawn in (24 × 24, stroked). */
export const STATUS_ICON_VIEWBOX = '0 0 24 24';

/**
 * Each status's icon: the `d` of its stroked SVG paths, drawn in the
 * status's own colour beside its label on the task page.
 */
const STATUS_ICONS: Record<TaskStatus, readonly string[]> = {
	// An inbox tray.
	BACKLOG: ['M3 13h5l2 3h4l2-3h5', 'M5 5h14l2 8v6H3v-6z'],
	// A clock.
	QUEUED: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z', 'M12 7v5l3 2'],
	// A play button.
	RUNNING: ['M7 4l13 8l-13 8z'],
	// A person.
	WAITING_ON_YOU: ['M12 4a4 4 0 1 0 0 8a4 4 0 1 0 0-8z', 'M4 21c0-4 4-6 8-6s8 2 8 6'],
	// An eye.
	REVIEW: ['M2 12s4-7 10-7s10 7 10 7s-4 7-10 7S2 12 2 12z', 'M12 9a3 3 0 1 0 0 6a3 3 0 1 0 0-6z'],
	// A merge: two branches joining.
	READY_TO_MERGE: ['M6 3v18', 'M6 9c0 5 12 4 12 12', 'M18 3a2 2 0 1 0 0 4a2 2 0 1 0 0-4z'],
	// A check mark.
	DONE: ['M4 12l5 5l11-11'],
	// A struck circle.
	WONT_DO: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z', 'M5.6 5.6l12.8 12.8']
};

/** The paths of a status's icon. */
export function statusIcon(status: TaskStatus): readonly string[] {
	return STATUS_ICONS[status];
}

// The owner's snooze of a task (the snoozeTask and unsnoozeTask
// mutations): a deferral that leaves its status alone and only takes it
// out of the inbox until it ends.
import { graphql, type Fetch } from './api';
import type { TaskSummary } from './thread';

/** The snooze the one-click button sets: five days. */
export const DEFAULT_SNOOZE_DAYS = 5;

/** The fields of a task a snooze changes, as the mutations answer them. */
export const SNOOZE_FIELDS = 'id snoozedUntil snoozedUntilUnblocked openBlockers';

export const SNOOZE_MUTATION = `mutation Snooze($id: ID!, $days: Int, $until: Time, $untilUnblocked: Boolean) {
  snoozeTask(id: $id, days: $days, until: $until, untilUnblocked: $untilUnblocked) { ${SNOOZE_FIELDS} }
}`;

export const UNSNOOZE_MUTATION = `mutation Unsnooze($id: ID!) {
  unsnoozeTask(id: $id) { ${SNOOZE_FIELDS} }
}`;

/** How long a snooze lasts: days from now, until a time, or until the blockers settle. */
export type SnoozeChoice = { days: number } | { until: string } | { untilUnblocked: true };

/** A task's snooze, as the mutations answer it. */
export type SnoozeState = Pick<TaskSummary, 'id' | 'snoozedUntil' | 'snoozedUntilUnblocked' | 'openBlockers'>;

export interface SnoozeApi {
	snooze(id: string, choice: SnoozeChoice): Promise<SnoozeState>;
	unsnooze(id: string): Promise<SnoozeState>;
}

/** The snooze API over fetchFn. */
export function snoozeApi(fetchFn: Fetch): SnoozeApi {
	return {
		snooze: async (id, choice) =>
			(await graphql<{ snoozeTask: SnoozeState }>(fetchFn, SNOOZE_MUTATION, { id, ...choice })).snoozeTask,
		unsnooze: async (id) =>
			(await graphql<{ unsnoozeTask: SnoozeState }>(fetchFn, UNSNOOZE_MUTATION, { id })).unsnoozeTask
	};
}

/** The start of day date (YYYY-MM-DD) in the browser's time zone, as an
 * RFC 3339 time: a snooze until a date ends as that day begins.
 * undefined for a value that is no date. */
export function dateStart(date: string): string | undefined {
	if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
		return undefined;
	}
	const at = new Date(`${date}T00:00:00`);
	return Number.isNaN(at.getTime()) ? undefined : at.toISOString();
}

/** What the header says of the task's snooze; undefined for none. */
export function snoozeLabel(task: Pick<TaskSummary, 'snoozedUntil' | 'snoozedUntilUnblocked'>): string | undefined {
	if (task.snoozedUntilUnblocked) {
		return 'snoozed until unblocked';
	}
	if (task.snoozedUntil) {
		return `snoozed until ${new Date(task.snoozedUntil).toLocaleDateString(undefined, { dateStyle: 'medium' })}`;
	}
	return undefined;
}

/** Whether a task of status takes a snooze: an open one. */
export function snoozable(task: Pick<TaskSummary, 'status' | 'archived'>): boolean {
	return !task.archived && task.status !== 'DONE' && task.status !== 'WONT_DO';
}

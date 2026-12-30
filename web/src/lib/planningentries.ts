// A Plan Now's owner message repeats what the task page already shows.
// Keep the stored transcript intact, but leave those entries out of the
// task page's thread.
import type { Entry, TaskSummary } from './thread';

/** The stored detail of a Plan Now command's owner message (Go's event.CommandPlanNow). */
export const PLAN_NOW_DETAIL = 'plan-now';

/** The synthetic key lifecycle gives the Plan Now of a task created with it (Go's event.PlanNowKey). */
export const PLAN_NOW_KEY = 'gordon-plan-now';

/** Whether entry is a Plan Now owner message Gordon recorded. */
function isPlanNow(entry: Pick<Entry, 'source' | 'kind' | 'detail'>): boolean {
	return entry.source === 'gordon' && entry.kind === 'owner_message' && entry.detail === PLAN_NOW_DETAIL;
}

/**
 * The transcript entries worth showing on task's thread: without the Plan
 * Now of its creation (its text is the description the page shows) and
 * without a later Plan Now sent with no text. A later one with the owner's
 * text stays: the description does not hold it.
 */
export function withoutRedundantPlanNow(task: Pick<TaskSummary, 'id'>, entries: Entry[]): Entry[] {
	const creationKey = `command/task/${task.id}/${PLAN_NOW_KEY}`;
	return entries.filter(
		(entry) => !isPlanNow(entry) || (entry.key !== creationKey && entry.body.trim() !== '')
	);
}

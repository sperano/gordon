// The owner's priority of a task (the setPriority mutation): low,
// medium, high or urgent, or none. Gordon holds it alone; nothing routes
// on it.
import { graphql, type Fetch } from './api';
import type { TaskSummary } from './thread';

/** The priorities a task takes, lowest first. */
export const PRIORITIES = ['LOW', 'MEDIUM', 'HIGH', 'URGENT'] as const;

export type TaskPriority = (typeof PRIORITIES)[number];

/** The fields of a task a priority change answers. */
export const PRIORITY_FIELDS = 'id priority';

export const PRIORITY_MUTATION = `mutation SetPriority($id: ID!, $priority: TaskPriority) {
  setPriority(id: $id, priority: $priority) { ${PRIORITY_FIELDS} }
}`;

/** A task's priority, as the mutation answers it. */
export type PriorityState = Pick<TaskSummary, 'id' | 'priority'>;

export interface PriorityApi {
	/** Sets task id's priority; null clears it. */
	set(id: string, priority: TaskPriority | null): Promise<PriorityState>;
}

/** The priority API over fetchFn. */
export function priorityApi(fetchFn: Fetch): PriorityApi {
	return {
		set: async (id, priority) =>
			(await graphql<{ setPriority: PriorityState }>(fetchFn, PRIORITY_MUTATION, { id, priority })).setPriority
	};
}

/** How a priority reads: its lowercase name. */
export function priorityLabel(priority: TaskPriority): string {
	return priority.toLowerCase();
}

/** The chip tone (an app.css .chip class) a priority is drawn in: none for low. */
const TONES: Record<TaskPriority, string> = { LOW: '', MEDIUM: 'info', HIGH: 'warning', URGENT: 'danger' };

/** The chip classes of a priority. */
export function priorityChip(priority: TaskPriority): string {
	return `chip ${TONES[priority]}`.trim();
}

// The first ask of a task created without a description repeats its title.
// Keep the stored transcript intact, but leave that redundant owner message
// out of the task page's thread.
import type { Entry, TaskSummary } from './thread';

/** The synthetic key lifecycle gives a newly created task's first command. */
const NEW_TASK_COMMAND_KEY = 'gordon-new-task';

/** Transcript metadata on a description-less task's title-only first ask. */
const TITLE_ONLY_CREATION_REF = 'creation/title-only';

/** The transcript entries worth showing on task's thread. */
export function withoutRedundantCreationAsk(
	task: Pick<TaskSummary, 'id'>,
	entries: Entry[]
): Entry[] {
	const key = `command/task/${task.id}/${NEW_TASK_COMMAND_KEY}`;
	return entries.filter((entry) => entry.key !== key || entry.ref !== TITLE_ONLY_CREATION_REF);
}

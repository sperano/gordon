// The notices the task page's thread leaves out: the stored transcript
// keeps them, but the page already shows what they say.
import type { Entry } from './thread';

/** The kind (an entry's detail) of the notice listing an agent's subtask proposals (Go's notice.SubtasksProposed): the task page's proposals list them, with their approve and reject buttons. */
export const SUBTASKS_PROPOSED = 'subtasks-proposed';

/** Whether entry is a notice Gordon recorded of the subtasks-proposed kind. */
function isSubtasksProposed(entry: Pick<Entry, 'source' | 'kind' | 'detail'>): boolean {
	return entry.source === 'gordon' && entry.kind === 'notice' && entry.detail === SUBTASKS_PROPOSED;
}

/** The transcript entries without the notices the thread leaves out. */
export function withoutHiddenNotices(entries: Entry[]): Entry[] {
	return entries.filter((entry) => !isSubtasksProposed(entry));
}

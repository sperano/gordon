// Gordon's start notice on a pull request (internal/notice.PRStartText):
// the comment Gordon posts there when it starts a follow-up or conflict
// run, recorded on the task's transcript as a GitHub entry. The thread
// shows the run's output in its place when the task has a stream for the
// start it announces; otherwise the notice stays.
import type { Entry } from './thread';

/** The last line of Gordon's start notices (internal/notice startCloser). */
export const START_CLOSER = 'COFFEE TIME! REPORT TO FOLLOW.';

/** The notice's row naming its run: `| KELOS TASK | \`<name>\` |`. */
const KELOS_TASK_ROW = /^\| KELOS TASK \| `([^`|]+)` \|$/m;

/**
 * The kinds the transcript gives Gordon's own pull request comments: an
 * allowed pull request author's (its GitHub App), or the owner's when it
 * posts with the owner's token.
 */
const PR_START_KINDS: ReadonlySet<string> = new Set(['agent_reply', 'owner_message']);

/** The run a GitHub entry announces as Gordon's pull request start notice; null for any other entry. */
export function prStartRun(entry: Pick<Entry, 'source' | 'kind' | 'body'>): string | null {
	if (entry.source !== 'github' || !PR_START_KINDS.has(entry.kind)) {
		return null;
	}
	const body = entry.body.replaceAll('\r\n', '\n').trim();
	if (!body.endsWith(START_CLOSER)) {
		return null;
	}
	return KELOS_TASK_ROW.exec(body)?.[1] ?? null;
}

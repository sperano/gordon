// The one-line summary of how a run ended, for the task's run list.
import { formatDuration } from '../run/lib/format';
import type { RunEnd } from './thread';

/** How many characters of a head SHA the summary shows. */
export const SHORT_SHA = 8;

const MS_PER_SECOND = 1000;

/** The exit, the duration and the head of an ended run, joined; '' when none is known. */
export function runEndText(end: RunEnd): string {
	const parts: string[] = [];
	if (end.exitCode !== null) {
		parts.push(end.reason ? `exit ${end.exitCode} (${end.reason})` : `exit ${end.exitCode}`);
	} else if (end.reason) {
		parts.push(end.reason);
	}
	if (end.durationSeconds !== null) {
		parts.push(formatDuration(end.durationSeconds * MS_PER_SECOND));
	}
	if (end.headSha) {
		parts.push(`on ${end.headSha.slice(0, SHORT_SHA)}`);
	}
	return parts.join(' · ');
}

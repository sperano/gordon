// A task's mode as the task page changes it: DO, or OPS with a target
// (the backend its run may change). Only the owner's web app sends it
// (setMode, CommandsApi's); each target the task's project is covered by
// is offered.
import type { OpsTarget, TaskMode } from './inbox';
import { opsTargetLabel } from './inbox';
import { hasLiveRun } from './commands';
import type { RunSummary, TaskStatus } from './thread';

/** The outbox slot of a mode change. */
export const MODE_SLOT = 'setMode';

/** A mode the task page's mode select offers. */
export interface ModeChoice {
	/** The select's value: DO, or OPS:<target>. */
	value: string;
	label: string;
	mode: 'DO' | 'OPS';
	opsTarget: OpsTarget | null;
}

/** The statuses in which the task's mode may change: open (the worker refuses a done one). */
const MODE_CHANGEABLE: TaskStatus[] = ['BACKLOG', 'QUEUED', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'];

/** The choice of mode (and target) a task has. */
function choice(mode: 'DO' | 'OPS', opsTarget: OpsTarget | null): ModeChoice {
	return opsTarget
		? { value: `OPS:${opsTarget}`, label: `ops · ${opsTargetLabel(opsTarget)}`, mode, opsTarget }
		: { value: mode, label: 'do', mode, opsTarget: null };
}

/**
 * The modes the task page's mode select offers: do, and ops with each
 * target the task's project is covered by, but the task's own; none for
 * an archived or closed task, an ask or a plan task, a task one of whose
 * runs is live, or one no target covers. The worker decides from the
 * fresh task and may still refuse; the row then says why.
 */
export function modeTargets(
	status: TaskStatus,
	archived: boolean,
	mode: TaskMode,
	opsTarget: OpsTarget | null,
	opsTargets: OpsTarget[],
	runs: Pick<RunSummary, 'family' | 'state'>[]
): ModeChoice[] {
	if (archived || !MODE_CHANGEABLE.includes(status) || (mode !== 'DO' && mode !== 'OPS') || opsTargets.length === 0 ||
		hasLiveRun(runs)) {
		return [];
	}
	const all = [choice('DO', null), ...opsTargets.map((t) => choice('OPS', t))];
	const current = mode === 'OPS' ? choice('OPS', opsTarget).value : 'DO';
	return all.filter((c) => c.value !== current);
}

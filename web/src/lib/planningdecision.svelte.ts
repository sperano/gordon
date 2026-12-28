// What became of a planning command (cancelPlanning, whether to cancel
// an open request or to keep a failed one's task for later, a retry
// planNow, or an explicit startTask sent from the planning activity
// panel) once sent:
// the same tracking plan commands use (plandecision.svelte's
// CommandTracker), under planning's own sent shape (no revision: a
// planning request carries none).
import { CommandTracker, type ReadPlanOutcome, type SentCommand } from './plandecision.svelte';

export type PlanningCommandKind = 'cancel' | 'keep' | 'retry' | 'start-now';

/** A planning command Gordon stored. */
export interface SentPlanningCommand extends SentCommand {
	kind: PlanningCommandKind;
}

export type { ReadPlanOutcome as ReadPlanningOutcome };

/** The planning activity panel's tracker (cancel planning, keep for later, retry, start now). */
export class PlanningCommandTracker extends CommandTracker<SentPlanningCommand> {}

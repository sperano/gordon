// The owner's picks over a one-task plan's execution choices, made in the
// plan panel before approving: each field null while the owner left the
// revision's own choice. The approval sends only what differs from the
// revision (approvalChoices); Gordon checks each against its trusted
// configuration, so nothing here validates beyond offering configured
// names. Picks belong to the revision they were made on (picksFor): a
// newer revision starts from its own choices.
import { effortsOf, type NewTaskProject } from './newtask';
import type { PlanChoices, PlanRevision } from './plan';

/** No pick: every choice is the revision's. */
export const NO_PICKS: PlanChoices = { agent: null, effort: null, cores: null, memory: null };

/** The picks made on one revision. */
export interface RevisionPicks {
	revision: number;
	choices: PlanChoices;
}

/** The picks that apply to revision: stored's when made on it, else none. */
export function picksFor(stored: RevisionPicks | null, revision: number): PlanChoices {
	return stored?.revision === revision ? stored.choices : NO_PICKS;
}

/** Each choice the revision takes once picks apply: the pick, else the revision's (null: the inherited default). */
export function pickedChoices(revision: PlanChoices, picks: PlanChoices): PlanChoices {
	return {
		agent: picks.agent ?? revision.agent,
		effort: picks.effort ?? revision.effort,
		cores: picks.cores ?? revision.cores,
		memory: picks.memory ?? revision.memory
	};
}

/** The choices a revision takes at its approval without picks: its own, else the task's own (Gordon's planTaskChoices). */
export function inheritedChoices(revision: PlanChoices, own: PlanChoices): PlanChoices {
	return pickedChoices(own, revision);
}

/** The agent the picks run: the picked or revision's agent, else the project's default; '' when none is known. */
export function pickedAgent(revision: PlanChoices, picks: PlanChoices, project: NewTaskProject | undefined): string {
	return picks.agent ?? revision.agent ?? project?.defaultAgent ?? '';
}

/**
 * picks with agent picked. When the effort the picks then take (the
 * picked or revision's one; the inherited default counts as none) is not
 * one agent accepts, the effort falls back to agent's first, or to no
 * pick (the revision's) when agent lists none.
 */
export function pickAgent(
	revision: PlanChoices,
	picks: PlanChoices,
	project: NewTaskProject | undefined,
	agent: string
): PlanChoices {
	const efforts = effortsOf(project, agent).filter((e) => e !== '');
	const effort = picks.effort ?? revision.effort ?? '';
	const next = { ...picks, agent };
	return efforts.includes(effort) ? next : { ...next, effort: efforts[0] ?? null };
}

/** The overrides the approval sends: each pick that differs from the revision's choice, else null (the revision's stays). */
export function approvalChoices(revision: PlanChoices, picks: PlanChoices): PlanChoices {
	const changed = (pick: string | null, own: string | null) => (pick !== null && pick !== own ? pick : null);
	return {
		agent: changed(picks.agent, revision.agent),
		effort: changed(picks.effort, revision.effort),
		cores: changed(picks.cores, revision.cores),
		memory: changed(picks.memory, revision.memory)
	};
}

/** What the approval of plan sends with picks: a one-task plan's overrides (approvalChoices); undefined for a children plan, which takes none. */
export function planApprovalChoices(plan: PlanRevision, picks: PlanChoices): PlanChoices | undefined {
	return plan.shape === 'TASK' && plan.task ? approvalChoices(plan.task, picks) : undefined;
}

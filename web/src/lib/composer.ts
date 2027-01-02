// The task page's composer (design 3): Note and Chat always, plus one
// primary verb that depends on the task's stage. A plan proposed takes
// Revise (the text goes to the project Session as the next revision's
// request, planNow); a started task takes Send to agent (a do message,
// which the API offers only there: messageModes); any other task takes
// none, as the stage stepper's actions start it.
import type { MessageMode } from './commands';
import { planAwaitsDecision, type PlanApproval, type PlanRevision } from './plan';
import { planFinishing, planRevisionAwaited, type PlanningActivity } from './planning';
import type { Stage } from './stage';
import type { TaskMode } from './inbox';

/** The composer's primary verb: Revise the plan proposed, or send the message to the task's agent. */
export type ComposerVerb = 'REVISE' | 'DO';

/** What a composer button sends: a message in one of the API's modes, or a plan revision's request. */
export type ComposerAction = MessageMode | 'REVISE';

/** Each button's label, in the composer's words ("Chat", never "Ask"). */
export const ACTION_LABELS: Record<ComposerAction, string> = {
	NOTE: 'Note',
	ASK: 'Chat',
	DO: 'Send to agent',
	REVISE: 'Revise'
};

/** What Chat does. */
export const CHAT_HINT = 'Chat: the chat lane answers in seconds and changes nothing.';

/** What the page reads to tell whether the plan shown can be revised. */
export interface ReviseFacts {
	stage: Stage | undefined;
	mode: TaskMode;
	archived: boolean;
	plan: Pick<PlanRevision, 'revision'> | null;
	approval: Pick<PlanApproval, 'revision'> | null;
	planning: PlanningActivity | null | undefined;
}

/**
 * Whether the composer offers Revise: a do task, not archived, at its
 * Plan stage (no run of its work recorded), whose plan still waits for
 * the owner's decision and is not already being revised or finished
 * (PlanPanel hides its actions in both cases, and the router refuses
 * a second request while one is pending).
 */
export function revisable(f: ReviseFacts): boolean {
	return (
		!f.archived &&
		f.mode === 'DO' &&
		f.stage === 'PLAN' &&
		f.plan !== null &&
		planAwaitsDecision(f.plan, f.approval) &&
		!planRevisionAwaited(f.planning, f.plan.revision) &&
		!planFinishing(f.planning, f.plan.revision)
	);
}

/** The composer's primary verb: Revise where the plan can be revised, else Send to agent where the task takes a do, else none. */
export function composerVerb(revise: boolean, modes: readonly MessageMode[]): ComposerVerb | undefined {
	if (revise) {
		return 'REVISE';
	}
	return modes.includes('DO') ? 'DO' : undefined;
}

/** What Revise does, on the plan revision shown. */
export function reviseHint(project: string, revision: number): string {
	return `Revise: the ${project} Session drafts v${revision + 1} from your text.`;
}

/** What Ctrl+Enter sends: Chat where the task takes it, else the primary verb; undefined when neither applies. */
export function shortcutAction(verb: ComposerVerb | undefined, modes: readonly MessageMode[]): ComposerAction | undefined {
	return modes.includes('ASK') ? 'ASK' : verb;
}

/** The Ctrl+Enter chords, as aria-keyshortcuts names them. */
export const SEND_KEYS = 'Control+Enter Meta+Enter';
/** The Ctrl+Shift+Enter chords, as aria-keyshortcuts names them. */
export const SHIFT_SEND_KEYS = 'Control+Shift+Enter Meta+Shift+Enter';

/** A button's aria-keyshortcuts: the chords that send its action, or undefined when none does. */
export function keyShortcuts(
	action: ComposerAction,
	plain: ComposerAction | undefined,
	shifted: ComposerAction | undefined
): string | undefined {
	const keys = [plain === action ? SEND_KEYS : '', shifted === action ? SHIFT_SEND_KEYS : ''].filter((k) => k !== '');
	return keys.length > 0 ? keys.join(' ') : undefined;
}

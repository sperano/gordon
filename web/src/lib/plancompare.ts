// Two revisions of a task's plan compared field by field, for the plan
// pane's side-by-side view: each field's lines in the older and the newer
// revision, every line marked as kept, removed (only in the older) or
// added (only in the newer). A text field is one line; a list field one
// line per item, compared as a set so a reordered item is not a change.
import { childLabel, type PlanChild, type PlanChoices, type PlanRevision } from './plan';

export type LineState = 'same' | 'removed' | 'added';

export interface DiffLine {
	text: string;
	state: LineState;
}

/** One field of the two revisions. */
export interface FieldDiff {
	label: string;
	before: DiffLine[];
	after: DiffLine[];
	changed: boolean;
}

/** How a choice the revision leaves to the inherited default reads. */
export const INHERITED_CHOICE = 'default';

/** A one-task plan's choices as one line: "agent claude-opus · effort high · cores default · memory default". */
export function choicesLine(c: PlanChoices): string {
	const v = (x: string | null) => x ?? INHERITED_CHOICE;
	return `agent ${v(c.agent)} · effort ${v(c.effort)} · cores ${v(c.cores)} · memory ${v(c.memory)}`;
}

/** A child as one line: "B · Title (after A)". */
function childLine(c: PlanChild): string {
	const after = c.blockedBy.length > 0 ? ` (after ${c.blockedBy.map(childLabel).join(', ')})` : '';
	return `${childLabel(c.position)} · ${c.title}${after}`;
}

/** The shape as one line: "One task" or "2 subtasks". */
function shapeLine(r: PlanRevision): string {
	if (r.shape === 'TASK') {
		return 'One task';
	}
	return r.children.length === 1 ? '1 subtask' : `${r.children.length} subtasks`;
}

/** The lines of a list field, blanks left out. */
function lines(items: readonly string[]): string[] {
	return items.filter((i) => i.trim() !== '');
}

/** before's and after's lines marked against each other. */
function diffLines(before: readonly string[], after: readonly string[]): Pick<FieldDiff, 'before' | 'after' | 'changed'> {
	const inBefore = new Set(before);
	const inAfter = new Set(after);
	const b = before.map((text) => ({
		text,
		state: (inAfter.has(text) ? 'same' : 'removed') as LineState
	}));
	const a = after.map((text) => ({
		text,
		state: (inBefore.has(text) ? 'same' : 'added') as LineState
	}));
	return {
		before: b,
		after: a,
		changed: [...b, ...a].some((l) => l.state !== 'same')
	};
}

/** The compared fields, in the plan tab's order. */
const FIELDS: { label: string; read: (r: PlanRevision) => string[] }[] = [
	{ label: 'Title', read: (r) => lines([r.title]) },
	{ label: 'Outcome', read: (r) => lines([r.outcome]) },
	{ label: 'Scope', read: (r) => lines([r.scope]) },
	{ label: 'Brief', read: (r) => lines(r.brief.split('\n')) },
	{ label: 'Acceptance', read: (r) => lines(r.acceptanceCriteria) },
	{ label: 'Exclusions', read: (r) => lines(r.exclusions) },
	{ label: 'Assumptions', read: (r) => lines(r.assumptions) },
	{ label: 'Open questions', read: (r) => lines(r.openQuestions) },
	{ label: 'Shape', read: (r) => [shapeLine(r), ...r.children.map(childLine)] },
	{
		label: 'Runs with',
		read: (r) => (r.shape === 'TASK' && r.task ? [choicesLine(r.task)] : [])
	}
];

/** before and after compared field by field; a field empty in both is left out. */
export function comparePlans(before: PlanRevision, after: PlanRevision): FieldDiff[] {
	return FIELDS.map((f) => ({
		label: f.label,
		...diffLines(f.read(before), f.read(after))
	})).filter((d) => d.before.length > 0 || d.after.length > 0);
}

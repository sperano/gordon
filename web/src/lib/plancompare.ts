// Two revisions of a task's plan compared field by field, for the plan
// pane's side-by-side view: each field's lines in the older and the newer
// revision, every line marked as kept, removed (only in the older) or
// added (only in the newer). The title, outcome and scope are one line
// each; the brief is one line per non-blank line of its text, compared in
// order, so a moved line is removed where it was and added where it is. A
// list field is one line per item, and the shape one line per subtask
// plus its brief and run choices; both are compared as multisets, so a
// reordered item is not a change but a repeated one counts each time.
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

/** A child's lines: "B · Title (after A)", "B brief · its text on one line" when it has one, and "B runs with agent … · memory …". */
function childLines(c: PlanChild): string[] {
	const label = childLabel(c.position);
	const after = c.blockedBy.length > 0 ? ` (after ${c.blockedBy.map(childLabel).join(', ')})` : '';
	const brief = c.brief.split(/\s+/).filter((w) => w !== '').join(' ');
	return [
		`${label} · ${c.title}${after}`,
		...(brief !== '' ? [`${label} brief · ${brief}`] : []),
		`${label} runs with ${choicesLine(c.choices)}`
	];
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

type Marked = Pick<FieldDiff, 'before' | 'after' | 'changed'>;

/** The field's lines, each marked kept when kept[i] is true, else as gone. */
function mark(lines: readonly string[], kept: readonly boolean[], gone: LineState): DiffLine[] {
	return lines.map((text, i) => ({ text, state: kept[i] ? 'same' : gone }));
}

function marked(before: DiffLine[], after: DiffLine[]): Marked {
	return { before, after, changed: [...before, ...after].some((l) => l.state !== 'same') };
}

/** Which of lines the other side matches, each of its lines matching once: a multiset match. */
function matchedOnce(lines: readonly string[], other: readonly string[]): boolean[] {
	const left = new Map<string, number>();
	for (const o of other) {
		left.set(o, (left.get(o) ?? 0) + 1);
	}
	return lines.map((l) => {
		const n = left.get(l) ?? 0;
		left.set(l, n - 1);
		return n > 0;
	});
}

/** before's and after's lines marked against each other as multisets: order aside, a repeated line counts each time. */
function diffUnordered(before: readonly string[], after: readonly string[]): Marked {
	return marked(mark(before, matchedOnce(before, after), 'removed'), mark(after, matchedOnce(after, before), 'added'));
}

/** before's and after's lines marked against each other in order: the kept lines are a longest common subsequence. */
function diffOrdered(before: readonly string[], after: readonly string[]): Marked {
	// lcs[i][j]: the longest common subsequence of before[i:] and after[j:].
	const lcs = Array.from({ length: before.length + 1 }, () => new Array<number>(after.length + 1).fill(0));
	for (let i = before.length - 1; i >= 0; i--) {
		for (let j = after.length - 1; j >= 0; j--) {
			lcs[i][j] = before[i] === after[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
		}
	}
	const keptBefore = before.map(() => false);
	const keptAfter = after.map(() => false);
	for (let i = 0, j = 0; i < before.length && j < after.length; ) {
		if (before[i] === after[j]) {
			keptBefore[i++] = true;
			keptAfter[j++] = true;
		} else if (lcs[i + 1][j] >= lcs[i][j + 1]) {
			i++;
		} else {
			j++;
		}
	}
	return marked(mark(before, keptBefore, 'removed'), mark(after, keptAfter, 'added'));
}

/** The compared fields, in the plan tab's order. */
const FIELDS: { label: string; read: (r: PlanRevision) => string[]; ordered?: boolean }[] = [
	{ label: 'Title', read: (r) => lines([r.title]) },
	{ label: 'Outcome', read: (r) => lines([r.outcome]) },
	{ label: 'Scope', read: (r) => lines([r.scope]) },
	{ label: 'Brief', read: (r) => lines(r.brief.split('\n')), ordered: true },
	{ label: 'Acceptance', read: (r) => lines(r.acceptanceCriteria) },
	{ label: 'Exclusions', read: (r) => lines(r.exclusions) },
	{ label: 'Assumptions', read: (r) => lines(r.assumptions) },
	{ label: 'Open questions', read: (r) => lines(r.openQuestions) },
	{ label: 'Shape', read: (r) => [shapeLine(r), ...r.children.flatMap(childLines)] },
	{
		label: 'Runs with',
		read: (r) => (r.shape === 'TASK' && r.task ? [choicesLine(r.task)] : [])
	}
];

/** before and after compared field by field; a field empty in both is left out. */
export function comparePlans(before: PlanRevision, after: PlanRevision): FieldDiff[] {
	return FIELDS.map((f) => ({
		label: f.label,
		...(f.ordered ? diffOrdered : diffUnordered)(f.read(before), f.read(after))
	})).filter((d) => d.before.length > 0 || d.after.length > 0);
}

// Branching a message into a subtask: the draft the form opens with, and
// what the parent's thread says of each branch. createTask answers with no
// task id (the task exists once the worker created it), so the
// link comes from the thread: the command Gordon records there names the
// message's entry, and the entry it adds once the task exists names the
// task.
import { outcomeOf, refusalText, REFUSED_SUFFIX } from './commands';
import { isHtml, sanitize, withoutComments, type HtmlNode } from './html';
import { isMarkdownNotice, noticeLines } from './notice';
import { createVariables, emptyDraft, type Draft, type NewTaskProject } from './newtask';
import { entryAuthor, isGlobalChat, isProjectChat, type Entry, type TaskSummary } from './thread';

/** The ref of a branch's command: the entry it was branched from follows. */
export const ENTRY_REF = 'entry/';
/** The ref of the entry of a branch created: the task's Gordon id follows. */
export const TASK_REF = 'task/';
/** The detail of a create-task command, and of the entry of a branch created. */
export const CREATE_DETAIL = 'create-task';
export const BRANCHED_DETAIL = 'branched';
/** Ends the key of the entry of a branch created. */
export const CREATED_SUFFIX = '/created';

/** The longest title a branch's draft starts with, in characters. */
export const BRANCH_TITLE_CHARS = 80;

/** The kinds shown as messages: each can be branched into a subtask. */
export const MESSAGE_KINDS = new Set(['owner_message', 'agent_reply', 'comment', 'review_verdict', 'notice', 'task_created']);

/** The transcript key of the create-task a mutation stored under key in project. */
export function branchKey(project: string, key: string): string {
	return `command/project/${project}/web-${key}`;
}

/** The elements whose text is a line of its own. */
const BLOCKS = new Set(['p', 'br', 'li', 'pre', 'blockquote', 'tr', 'hr', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6']);

/** The text of nodes, each block element on its own line. */
function linesOf(nodes: HtmlNode[]): string {
	return nodes.map((n) => (n.type === 'text' ? n.text : linesOf(n.children) + (BLOCKS.has(n.tag) ? '\n' : ''))).join('');
}

/** A message's text: HTML (isHtml) reduced to its text, a line per
 * paragraph or item; a Markdown notice to its plain text (noticeLines);
 * anything else as written but its HTML comments. */
export function messageText(entry: Pick<Entry, 'source' | 'body'> & Partial<Pick<Entry, 'kind'>>): string {
	if (isMarkdownNotice(entry)) return noticeLines(entry.body).join('\n').trim();
	const text = isHtml(entry) ? linesOf(sanitize(entry.body)).replace(/\n{3,}/g, '\n\n') : withoutComments(entry.body);
	return text.trim();
}

function titleOf(text: string): string {
	const line = text.split('\n').map((l) => l.replace(/^[#>*\-\s]+/, '').trim()).find((l) => l !== '') ?? '';
	const chars = [...line];
	return chars.length > BRANCH_TITLE_CHARS ? `${chars.slice(0, BRANCH_TITLE_CHARS - 1).join('').trimEnd()}…` : line;
}

/**
 * The draft of a subtask branched from entry of task's thread: the
 * task's project, the message's first line as its title, the message
 * quoted as its description, the task as its parent. All of it can be
 * edited in the form. From the global chat, a plain new task instead:
 * the first project's, with no parent, so no branch either; from a
 * project's chat, a plain new task in that project.
 */
export function branchDraft(options: NewTaskProject[], task: TaskSummary, entry: Entry): Draft {
	const text = messageText(entry);
	const quote = text.split('\n').map((l) => (l === '' ? '>' : `> ${l}`)).join('\n');
	const who = entryAuthor(entry);
	if (isGlobalChat(task)) {
		// The global chat is no project's and takes no subtask: a plain new task in the first project.
		return {
			...emptyDraft(options, null),
			title: titleOf(text),
			description: `${quote}\n\nBranched from a message by ${who} in the global chat.\n`
		};
	}
	if (isProjectChat(task)) {
		// A project's chat takes no subtask either: a plain new task in its project.
		return {
			...emptyDraft(options, task.project),
			title: titleOf(text),
			description: `${quote}\n\nBranched from a message by ${who} in the ${task.project} chat.\n`
		};
	}
	return {
		...emptyDraft(options, task.project),
		title: titleOf(text),
		description: `${quote}\n\nBranched from a message by ${who} in “${task.title}”.\n`,
		relations: [{ kind: 'PARENT', task: task.id, title: task.title }],
		branchedFrom: { entry: entry.id, parent: task.id }
	};
}

/** Whether draft is still the branch it started as: its one parent is the
 * message's task (what createVariables sends branchedFrom on). */
export function isBranch(draft: Draft): boolean {
	return createVariables(draft, '', false).fields.branchedFrom !== undefined;
}

/** A branch of a message, as far as the thread (or this page) knows. */
export type Branch =
	/** Sent from this page; the worker has not recorded it yet. */
	| { state: 'deciding'; key: string; title: string }
	/** Recorded: the worker is creating the task. */
	| { state: 'creating'; key: string; title: string }
	| { state: 'created'; key: string; title: string; task: string }
	| { state: 'refused'; key: string; title: string; why: string };

/** A branch sent from this page, kept until the thread holds its command. */
export interface SentBranch {
	entry: string;
	/** The command's transcript key (branchKey). */
	key: string;
	title: string;
}

/** Each message's branches, by entry id, oldest first: those the thread
 * records, then those sent from this page it does not hold yet. */
export function branchesOf(entries: Entry[], sent: SentBranch[] = []): Map<string, Branch[]> {
	const out = new Map<string, Branch[]>();
	const add = (entry: string, b: Branch) => out.set(entry, [...(out.get(entry) ?? []), b]);
	const created = new Map<string, Entry>();
	const recorded = new Set<string>();
	for (const e of entries) {
		if (e.kind === 'subtask_event' && e.detail === BRANCHED_DETAIL && e.key?.endsWith(CREATED_SUFFIX) && e.ref.startsWith(TASK_REF)) {
			created.set(e.key.slice(0, -CREATED_SUFFIX.length), e);
		}
	}
	for (const e of entries) {
		if (e.kind !== 'command' || e.detail !== CREATE_DETAIL || !e.key || !e.ref.startsWith(ENTRY_REF)) {
			continue;
		}
		recorded.add(e.key);
		const from = e.ref.slice(ENTRY_REF.length);
		const done = created.get(e.key);
		const outcome = outcomeOf(e.key, entries);
		if (done) {
			add(from, { state: 'created', key: e.key, title: done.body || e.body, task: done.ref.slice(TASK_REF.length) });
		} else if (outcome.state === 'refused') {
			add(from, { state: 'refused', key: e.key, title: e.body, why: refusalText(outcome) });
		} else {
			add(from, { state: 'creating', key: e.key, title: e.body });
		}
	}
	for (const s of sent) {
		if (!recorded.has(s.key) && !entries.some((e) => e.key === s.key + REFUSED_SUFFIX)) {
			add(s.entry, { state: 'deciding', key: s.key, title: s.title });
		}
	}
	return out;
}

/** The task an entry's ref names (task/<Gordon id>); undefined for any other ref. */
export function refTask(ref: string): string | undefined {
	const m = /^task\/([1-9]\d*)$/.exec(ref);
	return m ? m[1] : undefined;
}

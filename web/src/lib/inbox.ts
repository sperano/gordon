// The inbox page's data: who needs the owner, from Gordon's own tables
// (the web API's inbox query) instead of Vigie's polling.
import { graphql, type Fetch } from './api';
import { UNREAD_CHAT_FIELDS, type UnreadChat } from './chatreads';
import { ACCOUNT_LIMIT_FIELDS, needingYou, type AccountLimit } from './limits';
import type { PullRequest } from './thread';

export const INBOX_QUERY = `query Inbox {
  inbox {
    waitingOnYou { ...InboxTask }
    awaitingApproval { ...InboxTask }
    readyToMerge { ...InboxTask }
    review { ...InboxTask }
    readyToMergePullRequests { task pullRequests { repository number url } }
    unreadChats { ${UNREAD_CHAT_FIELDS} }
  }
  accountLimits { ${ACCOUNT_LIMIT_FIELDS} }
}
fragment InboxTask on TaskSummary {
  id project title status mode agent effort local manualSteps origin updatedAt planAwaitingApproval
}`;

/** How often the page reads the inbox again while it is visible: the
 * inbox has no event stream (the stream is per task). */
export const REFRESH_MS = 30_000;

export type TaskMode = 'ASK' | 'DO' | 'OPS' | 'AWS_APPLY' | 'ANSIBLE_APPLY';

/** What an ops task's run may change: each target is its own backend. */
export type OpsTarget = 'CLUSTER' | 'AWS' | 'ANSIBLE';

/** An ops target as the form names it: AWS is aws. */
export function opsTargetLabel(target: OpsTarget): string {
	return target.toLowerCase();
}

/** What filed a task, when an agent filed it on its own (not the owner, nor an agent run on another task). */
export type TaskOrigin = 'CLUSTER_TRIAGE';

export interface InboxTask {
	id: string;
	project: string;
	title: string;
	status: string;
	mode: TaskMode;
	agent: string | null;
	effort: string | null;
	local: boolean;
	manualSteps: boolean;
	/** What filed the task; null for the owner, or an agent other than the cluster triage agent. */
	origin: TaskOrigin | null;
	updatedAt: string;
	/** Whether the task's plan waits for the owner's go: the reason it is in awaitingApproval when it is no proposed subtask. */
	planAwaitingApproval: boolean;
	/** The task's agent pull requests, the highest number first: read
	 * for the ready-to-merge rows only, which link them. */
	pullRequests?: PullRequest[];
}

/** A ready task's pull requests, as the inbox query answers them. */
interface TaskPullRequests {
	task: string;
	pullRequests: PullRequest[];
}

interface InboxAnswer {
	waitingOnYou: InboxTask[];
	awaitingApproval: InboxTask[];
	readyToMerge: InboxTask[];
	review: InboxTask[];
	readyToMergePullRequests: TaskPullRequests[];
	unreadChats: UnreadChat[];
}

export interface Inbox {
	waitingOnYou: InboxTask[];
	/** Agents' open subtasks and the tasks whose plan wait for the owner's go, whatever their status: in no other list. */
	awaitingApproval: InboxTask[];
	/** In review, the pull request's head ready to merge. */
	readyToMerge: InboxTask[];
	review: InboxTask[];
	/** The chats with agent replies the owner has not read, the most recent reply first. */
	unreadChats: UnreadChat[];
	/** The agents' subscription accounts: a limited one in use needs the owner. */
	accounts: AccountLimit[];
}

/** Reads the inbox and the accounts' limits, each ready task with its
 * pull requests (none when the answer lists none for it). */
export async function loadInbox(fetchFn: Fetch): Promise<Inbox> {
	const data = await graphql<{ inbox: InboxAnswer; accountLimits: AccountLimit[] }>(fetchFn, INBOX_QUERY);
	const { readyToMergePullRequests, ...inbox } = data.inbox;
	const byTask = new Map(readyToMergePullRequests.map((p) => [p.task, p.pullRequests]));
	const readyToMerge = inbox.readyToMerge.map((t) => ({ ...t, pullRequests: byTask.get(t.id) ?? [] }));
	return { ...inbox, readyToMerge, accounts: data.accountLimits };
}

/** The thread page of a task (the app's route; see route.ts). */
export function taskHref(task: Pick<InboxTask, 'id'>): string {
	return `/tasks/${encodeURIComponent(task.id)}`;
}

/** An origin as the chip names it: CLUSTER_TRIAGE is cluster triage. */
export function originLabel(origin: TaskOrigin): string {
	return origin.toLowerCase().replaceAll('_', ' ');
}

/** A mode as the tracker writes it: AWS_APPLY is aws-apply. */
export function modeLabel(mode: TaskMode): string {
	if (mode === 'ASK') return 'chat';
	return mode.toLowerCase().replaceAll('_', '-');
}

/** The new task form's send button in each mode: what sending starts.
 * The ops modes start an agent on the task, as DO does. */
const SEND_LABELS: Record<TaskMode, string> = {
	ASK: 'Chat now',
	DO: 'Do now',
	OPS: 'Do now',
	AWS_APPLY: 'Do now',
	ANSIBLE_APPLY: 'Do now'
};

/** The send button's label for a task in mode. */
export function sendLabel(mode: TaskMode): string {
	return SEND_LABELS[mode];
}

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** How often a page that is not re-read on a timer reads its clock again, for its ages. */
export const CLOCK_MS = MINUTE;

/** How long ago at was, from now, in its largest whole unit (`just now`,
 * `5m ago`, `3h ago`, `2d ago`); a time in the future (clock skew) is `just now`. */
export function age(at: string, now: number): string {
	const elapsed = now - Date.parse(at);
	if (!(elapsed >= MINUTE)) {
		return 'just now';
	}
	if (elapsed < HOUR) {
		return `${Math.floor(elapsed / MINUTE)}m ago`;
	}
	if (elapsed < DAY) {
		return `${Math.floor(elapsed / HOUR)}h ago`;
	}
	return `${Math.floor(elapsed / DAY)}d ago`;
}

export const APP_TITLE = 'gordon';

/** The tab's title: the count of tasks, unread chats and limited
 * accounts in use needing the owner in front, as Vigie's tab showed it, so a background
 * tab tells at a glance. */
export function inboxTitle(inbox: Inbox | undefined): string {
	const count = inbox
		? inbox.waitingOnYou.length +
			inbox.awaitingApproval.length +
			inbox.readyToMerge.length +
			inbox.review.length +
			inbox.unreadChats.length +
			needingYou(inbox.accounts).length
		: 0;
	return count > 0 ? `(${count}) ${APP_TITLE}` : APP_TITLE;
}

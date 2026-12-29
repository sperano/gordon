// The task thread page's data: the web API's task query (the task, its
// relations, pull requests, runs, siblings, stored run streams and its
// whole transcript) and the stored events of a finished run, page by page.
import { graphql, type Fetch } from './api';
import { isAskHoldNotice } from './askhold';
import type { MessageMode } from './commands';
import type { DescriptionFormat } from './description';
import type { OpsTarget, TaskMode, TaskOrigin } from './inbox';
import type { TaskPriority } from './priority';
import { TASK_TAG_FIELDS, type TaskTag } from './tags';
import type { RunStreamData } from '../run/lib/stored';
import { AGENT_SUBTASKS_FIELDS, OWN_PROPOSAL_FIELDS, type AgentSubtasks, type OwnProposal } from './subtasks';
import { TASK_BUILD_FIELDS, type TaskBuild } from './builds';
import { PLAN_FIELDS, type PlanApproval, type PlanRevision } from './plan';
import { PLANNING_FIELDS, type PlanningActivity } from './planning';

/** The most entries or events one read returns: the API's bound. */
export const PAGE_LIMIT = 1000;

const SUMMARY =
	'id kind project title status mode opsTarget agent effort cores memory account local manualSteps fixSuggestions origin autoMerge archived ' +
	'deleted createdAt updatedAt ' +
	'snoozedUntil snoozedUntilUnblocked openBlockers priority awaitingApproval planAwaitingApproval ' +
	TASK_TAG_FIELDS;

/** An attachment's fields, as the task query and attachUploads read them. */
export const ATTACHMENT_FIELDS = 'id uploadId fileName contentType size createdAt author url missing';

/** The task's fields and what changes around its thread as it goes. */
const SIDE_FIELDS = `${SUMMARY}
    messageModes
    agents
    coreChoices { name cores default }
    memoryChoices { name memory default }
    accountChoices { name default }
    moveProjects
    opsTargets
    description
    descriptionFormat
    attachments { ${ATTACHMENT_FIELDS} }
    relations {
      parents { ...Related }
      subtasks { ...Related }
      blockedBy { ...Related }
      blocking { ...Related }
      related { ...Related }
    }
    siblings { ...Related }
    pullRequests { repository number url }
    builds { ${TASK_BUILD_FIELDS} }
    runs { name family agent account state phase restartable generation createdAt updatedAt pod
      end { phase message response startedAt completedAt durationSeconds headSha exitCode reason } }
    runStreams { taskUid runName run attempts events dropped sourceDropped ended createdAt updatedAt }
    ${AGENT_SUBTASKS_FIELDS}
    ${OWN_PROPOSAL_FIELDS}
    ${PLAN_FIELDS}
    ${PLANNING_FIELDS}`;

const RELATED_FRAGMENT = 'fragment Related on TaskSummary { id project title status }';

export const TASK_QUERY = `query Task($id: ID!) {
  task(id: $id) {
    ${SIDE_FIELDS}
    transcript(limit: ${PAGE_LIMIT}) {
      entries { id at source kind author reviewer detail ref body key }
      next
    }
  }
}
${RELATED_FRAGMENT}`;

export const TRANSCRIPT_QUERY = `query Transcript($id: ID!, $after: ID) {
  task(id: $id) {
    transcript(after: $after, limit: ${PAGE_LIMIT}) {
      entries { id at source kind author reviewer detail ref body key }
      next
    }
  }
}`;

/** What changes around the thread as it goes: read again after a run, PR or subtask event. */
export const SIDE_QUERY = `query TaskSide($id: ID!) {
  task(id: $id) {
    ${SIDE_FIELDS}
  }
}
${RELATED_FRAGMENT}`;

export const RUN_EVENTS_QUERY = `query RunEvents($uid: String!, $after: ID) {
  runEvents(taskUid: $uid, after: $after, limit: ${PAGE_LIMIT}) {
    events { pos event }
    next
  }
}`;

/** The most transcript entries the page reads: five full pages. */
export const MAX_ENTRIES = 5 * PAGE_LIMIT;

export type TaskStatus =
	| 'BACKLOG'
	| 'QUEUED'
	| 'RUNNING'
	| 'WAITING_ON_YOU'
	| 'REVIEW'
	| 'READY_TO_MERGE'
	| 'DONE'
	| 'WONT_DO';

/**
 * What a task is: a project's, the global chat's, or a project's chat
 * (a chat's page hides what a project's task has).
 */
export type TaskKind = 'TASK' | 'GLOBAL_CHAT' | 'PROJECT_CHAT';

/** Whether task is the global chat task. */
export function isGlobalChat(task: Pick<TaskSummary, 'kind'>): boolean {
	return task.kind === 'GLOBAL_CHAT';
}

/** Whether task is a project's chat task. */
export function isProjectChat(task: Pick<TaskSummary, 'kind'>): boolean {
	return task.kind === 'PROJECT_CHAT';
}

/** Whether task is a chat task, the global chat's or a project's. */
export function isChat(task: Pick<TaskSummary, 'kind'>): boolean {
	return isGlobalChat(task) || isProjectChat(task);
}

export interface TaskSummary {
	id: string;
	/** Read by the task page only. */
	kind?: TaskKind;
	project: string;
	title: string;
	status: TaskStatus;
	mode: TaskMode;
	/** An ops task's target; null for any other mode. Read by the task page only. */
	opsTarget?: OpsTarget | null;
	agent: string | null;
	effort: string | null;
	/** The task's cores and memory choices, by name; null for none (the configured default): read by the task page only. */
	cores?: string | null;
	memory?: string | null;
	/** The task's account choice, by name; null for none (its runner's default account): read by the task page only. */
	account?: string | null;
	local: boolean;
	manualSteps: boolean;
	/** Whether review bots' suggestions start follow-ups on the task's pull requests: read by the task page only. */
	fixSuggestions?: boolean;
	/** What filed the task; null for the owner, or an agent other than the cluster triage agent. Read by the board, list and task pages. */
	origin?: TaskOrigin | null;
	/** Whether the task carries the trusted auto-merge label, as the task sync last read it: read by the task page only. */
	autoMerge?: boolean;
	/** Archived by the import: read-only, every command on it refused but a cancel of a run still live on it and the owner's subtask approvals or rejections. */
	archived: boolean;
	/** Deleted by the owner (deleteTask): off the board, the list and the inbox. */
	deleted?: boolean;
	createdAt: string;
	updatedAt: string;
	/** When the owner's timed snooze ends; null without one or once over. Read by the task page and the board. */
	snoozedUntil?: string | null;
	/** Whether the task is snoozed until no open task blocks it. Read by the task page and the board. */
	snoozedUntilUnblocked?: boolean;
	/** How many open tasks block it. Read by the task page and the board. */
	openBlockers?: number;
	/** The owner's priority of the task; null without one. Read by the task page and the board. */
	priority?: TaskPriority | null;
	/** An open agent's subtask waiting for the owner's go. Read by the board. */
	awaitingApproval?: boolean;
	/** The task's plan waits for the owner's go. Read by the board. */
	planAwaitingApproval?: boolean;
	/** The owner's tags on the task, by name. Read by the task page, the board and the list. */
	tags?: TaskTag[];
}

export type RelatedTask = Pick<TaskSummary, 'id' | 'project' | 'title' | 'status'>;

export interface Relations {
	parents: RelatedTask[];
	subtasks: RelatedTask[];
	blockedBy: RelatedTask[];
	blocking: RelatedTask[];
	related: RelatedTask[];
}

export interface PullRequest {
	repository: string;
	number: number;
	url: string;
}

export interface RunSummary {
	name: string;
	family: string;
	agent: string | null;
	/** The subscription account it ran on; null for none. */
	account?: string | null;
	state: string;
	phase: string | null;
	/** Whether a restart submits a run of its family again: the server's answer (Go's route.RestartFamilies). */
	restartable: boolean;
	generation: number;
	createdAt: string;
	updatedAt: string;
	/** How its current generation ended; null (or absent) before it finished. */
	end?: RunEnd | null;
	/** Its live pod's name while it is not finished; null (or absent) without one. */
	pod?: string | null;
}

/** How a run generation ended, kept after Kelos deletes its Task. */
export interface RunEnd {
	phase: string;
	message: string | null;
	/** The agent's final answer, its tail. */
	response: string | null;
	startedAt: string | null;
	completedAt: string | null;
	durationSeconds: number | null;
	headSha: string | null;
	exitCode: number | null;
	reason: string | null;
}

export interface Entry {
	id: string;
	at: string;
	source: string;
	kind: string;
	author: string;
	/** The check of the Gordon review the entry is or was posted in (review/pr-challenger); null for any other. */
	reviewer?: string | null;
	detail: string;
	ref: string;
	body: string;
	/** What deduplicates the entry: the key of the command it records (commands.ts commandKey). */
	key?: string | null;
}

/** Who an entry is by, as the page names them: a Gordon review's check rather than the bot that posted it, else its author, else its source. */
export function entryAuthor(entry: Pick<Entry, 'author' | 'reviewer' | 'source'>): string {
	return entry.reviewer || entry.author || entry.source;
}

/** An attachment Gordon holds: with uploadId the upload it was copied from, when it was uploaded in the web app. url is where its content is served, null when not stored (missing says why). */
export interface Attachment {
	id: string;
	uploadId?: string | null;
	fileName: string;
	contentType: string;
	size: number;
	createdAt: string;
	author: string;
	url: string | null;
	missing: 'too_large' | 'not_found' | null;
}

/** A cores choice a task may name: its name and the whole cores its runs request. */
export interface CoreChoice {
	name: string;
	cores: number;
	/** Whether it is the default: the one a task's runs take without a choice (its project's setting, else the global one, else the deployment's). */
	default: boolean;
}

/** A memory limit choice a task may name: its name and the limit, a Kubernetes quantity (8Gi). */
export interface MemoryChoice {
	name: string;
	memory: string;
	/** Whether it is the default: the one a task's runs take without a choice (its project's setting, else the global one, else the deployment's). */
	default: boolean;
}

/** A subscription account a task may name: its name, and whether it is its runner's default. */
export interface AccountChoice {
	name: string;
	/** Whether it is the runner's default account: the one a task's runs take without a choice. */
	default: boolean;
}

export interface Thread {
	task: TaskSummary;
	/** The responders a message to the task may be sent to; none in a project Gordon does not route. */
	messageModes: MessageMode[];
	/** The agents the task may be set to; none in a project Gordon does not route. */
	agents: string[];
	/** The cores choices the task may be set to, fewest first; none in a project Gordon does not route. */
	coreChoices: CoreChoice[];
	/** The memory limit choices the task may be set to, smallest first; none in a project Gordon does not route. */
	memoryChoices: MemoryChoice[];
	/** The accounts the task may be set to (its agent's runner's); none when that runner lists none. */
	accountChoices: AccountChoice[];
	/** The projects the task may be moved to: every routed one but its own; none in a project Gordon does not route. */
	moveProjects: string[];
	/** The ops targets setMode takes for the task: those covering its project; none in a project Gordon does not route. */
	opsTargets: OpsTarget[];
	/** The task's description in descriptionFormat; null while it has none. */
	description: string | null;
	/** An imported HTML body, or the Markdown of an edit in Gordon. */
	descriptionFormat: DescriptionFormat;
	attachments: Attachment[];
	relations: Relations;
	siblings: RelatedTask[];
	pullRequests: PullRequest[];
	/** The image builds the merges of its pull requests started, as Gordon's latest snapshot holds them. */
	builds: TaskBuild[];
	runs: RunSummary[];
	runStreams: RunStreamData[];
	/** The subtasks the task's agent created, its proposals waiting for the owner's go among them. */
	agentSubtasks: AgentSubtasks;
	/** When the task is an agent's subtask, its own proposal; null otherwise. */
	ownProposal: OwnProposal | null;
	/** The task's latest plan revision; null when it has none. */
	plan: PlanRevision | null;
	/** The owner's approval of the task's plan; null before one. */
	planApproval: PlanApproval | null;
	/** The task's latest planning request; null when it was never planned. */
	planning: PlanningActivity | null;
	entries: Entry[];
	/** Whether the transcript holds more than MAX_ENTRIES: the oldest are read, the stream brings the rest. */
	truncated: boolean;
}

interface TranscriptPage {
	entries: Entry[];
	next: string | null;
}

type TaskAnswer = { task: (TaskSummary & Omit<Thread, 'task' | 'entries' | 'truncated'> & { transcript: TranscriptPage }) | null };

/** Reads task id's thread, every transcript page up to MAX_ENTRIES; null for no such task. */
export async function loadThread(fetchFn: Fetch, id: string): Promise<Thread | null> {
	const answer = await graphql<TaskAnswer>(fetchFn, TASK_QUERY, { id });
	if (!answer.task) {
		return null;
	}
	const {
		description,
		descriptionFormat,
		attachments,
		messageModes,
		agents,
		coreChoices,
		memoryChoices,
		accountChoices,
		moveProjects,
		opsTargets,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
		plan,
		planApproval,
		planning,
		transcript,
		...task
	} = answer.task;
	const entries = [...transcript.entries];
	let next = transcript.next;
	while (next !== null && entries.length < MAX_ENTRIES) {
		const page = await graphql<{ task: { transcript: TranscriptPage } | null }>(fetchFn, TRANSCRIPT_QUERY, {
			id,
			after: next
		});
		if (!page.task) {
			return null;
		}
		entries.push(...page.task.transcript.entries);
		next = page.task.transcript.next;
	}
	return {
		task,
		description,
		descriptionFormat,
		attachments,
		messageModes,
		agents,
		coreChoices,
		memoryChoices,
		accountChoices,
		moveProjects,
		opsTargets,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
		plan,
		planApproval,
		planning,
		entries,
		truncated: next !== null
	};
}

/** The thread less its transcript. */
export type ThreadSide = Omit<Thread, 'entries' | 'truncated'>;

/** Reads what changes around task id's thread; null for no such task. */
export async function loadSide(fetchFn: Fetch, id: string): Promise<ThreadSide | null> {
	const answer = await graphql<{ task: (TaskSummary & Omit<ThreadSide, 'task'>) | null }>(fetchFn, SIDE_QUERY, {
		id
	});
	if (!answer.task) {
		return null;
	}
	const {
		description,
		descriptionFormat,
		attachments,
		messageModes,
		agents,
		coreChoices,
		memoryChoices,
		accountChoices,
		moveProjects,
		opsTargets,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
		plan,
		planApproval,
		planning,
		...task
	} = answer.task;
	return {
		task,
		description,
		descriptionFormat,
		attachments,
		messageModes,
		agents,
		coreChoices,
		memoryChoices,
		accountChoices,
		moveProjects,
		opsTargets,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
		plan,
		planApproval,
		planning
	};
}

export interface RunEventPage {
	events: { pos: string; event: string }[];
	next: string | null;
}

/** Reads a page of run stream uid's stored events after position after (0: from the first). */
export async function loadRunEvents(fetchFn: Fetch, uid: string, after: number): Promise<RunEventPage> {
	const answer = await graphql<{ runEvents: RunEventPage }>(fetchFn, RUN_EVENTS_QUERY, {
		uid,
		after: after > 0 ? String(after) : null
	});
	return answer.runEvents;
}

/** Who has to act next, by status: the "ball" of the page's header. */
export interface Ball {
	holder: 'agent' | 'gordon' | 'you' | 'nobody';
	label: string;
}

export function ballOf(status: TaskStatus): Ball {
	switch (status) {
		case 'RUNNING':
			return { holder: 'agent', label: 'ball: agent' };
		case 'QUEUED':
			return { holder: 'gordon', label: 'ball: Gordon (queued)' };
		case 'WAITING_ON_YOU':
			return { holder: 'you', label: 'ball: you' };
		case 'REVIEW':
			return { holder: 'you', label: 'ball: you (review)' };
		case 'READY_TO_MERGE':
			return { holder: 'you', label: 'ball: you (merge)' };
		case 'BACKLOG':
			return { holder: 'nobody', label: 'ball: nobody (not started)' };
		case 'DONE':
		case 'WONT_DO':
			return { holder: 'nobody', label: 'ball: nobody (closed)' };
	}
}

/** A status as the page writes it: WAITING_ON_YOU is waiting on you. */
export function statusLabel(status: TaskStatus): string {
	return status === 'WONT_DO' ? "won't do" : status.toLowerCase().replaceAll('_', ' ');
}

/** A status's color token suffix (app.css --color-status-*). */
export function statusTone(status: TaskStatus): string {
	return status.toLowerCase().replaceAll('_', '-');
}

/** The transcript's run_event detail of a run that started. */
export const RUN_STARTED = 'started';

/** The entry kinds the thread leaves out: one line of bookkeeping each, shown on the task's history page. */
export const HISTORY_ONLY_KINDS: ReadonlySet<string> = new Set(['run_event', 'command']);

/** The detail of Gordon's start notice (internal/notice.Start). */
export const START_NOTICE = 'start';

/**
 * The detail of Gordon's refusal of a command on a task assigned to no
 * agent (internal/transcript.refusal). Its body names the command; the
 * thread leaves out only the refusal of a start (START_REFUSAL_BODY),
 * which says nothing the owner acts on there, and keeps a refused `do`
 * message's, the only answer that message gets.
 */
export const NO_AGENT_ASSIGNEE_REFUSAL = 'refused no-agent-assignee';

/** The start of the body of Gordon's refusal of a start command. */
export const START_REFUSAL_BODY = 'start was refused:';

/**
 * The message kinds the thread leaves out when their body is blank: a
 * GitHub review with no text (an approval, the review GitHub wraps around
 * an inline reply) is a header with nothing to read.
 */
export const BLANK_HIDDEN_KINDS: ReadonlySet<string> = new Set(['owner_message', 'agent_reply', 'comment', 'review_verdict']);

/**
 * Whether the thread leaves an entry out: HISTORY_ONLY_KINDS, blank
 * BLANK_HIDDEN_KINDS messages, every start notice of Gordon's (the
 * run's output shows where it started), its refusal of a start on a
 * task assigned to no agent and its ask hold and delivered notices (the
 * ask's chip says where it stands: askhold.ts).
 */
export function historyOnly(entry: Pick<Entry, 'kind' | 'detail' | 'body'>): boolean {
	if (HISTORY_ONLY_KINDS.has(entry.kind)) {
		return true;
	}
	if (BLANK_HIDDEN_KINDS.has(entry.kind) && entry.body.trim() === '') {
		return true;
	}
	if (entry.kind !== 'notice') {
		return false;
	}
	if (entry.detail === START_NOTICE || isAskHoldNotice(entry)) {
		return true;
	}
	return entry.detail === NO_AGENT_ASSIGNEE_REFUSAL && entry.body.startsWith(START_REFUSAL_BODY);
}

/** The thread page of a task (the app's route; see route.ts). */
export function threadHref(id: string): string {
	return `/tasks/${encodeURIComponent(id)}`;
}

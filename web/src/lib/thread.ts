// The task thread page's data: the web API's task query (the task, its
// relations, pull requests, runs, siblings, stored run streams and its
// whole transcript) and the stored events of a finished run, page by page.
import { graphql, type Fetch } from './api';
import type { MessageMode } from './commands';
import type { DescriptionFormat } from './description';
import type { TaskMode, TaskOrigin } from './inbox';
import type { TaskPriority } from './priority';
import type { RunStreamData } from '../run/lib/stored';
import { prStartRun } from './prstart';
import { AGENT_SUBTASKS_FIELDS, OWN_PROPOSAL_FIELDS, type AgentSubtasks, type OwnProposal } from './subtasks';
import { TASK_BUILD_FIELDS, type TaskBuild } from './builds';

/** The most entries or events one read returns: the API's bound. */
export const PAGE_LIMIT = 1000;

const SUMMARY =
	'id vikunjaId project title status mode agent effort cores memory local manualSteps fixSuggestions origin autoMerge archived ' +
	'deleted createdAt updatedAt ' +
	'snoozedUntil snoozedUntilUnblocked openBlockers priority';

/** An attachment's fields, as the task query and attachUploads read them. */
export const ATTACHMENT_FIELDS = 'id vikunjaId fileName contentType size createdAt author url missing';

/** The task's fields and what changes around its thread as it goes. */
const SIDE_FIELDS = `${SUMMARY}
    messageModes
    agents
    coreChoices { name cores }
    memoryChoices { name memory }
    moveProjects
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
    runs { name family agent state phase generation createdAt updatedAt
      end { phase message response startedAt completedAt durationSeconds headSha exitCode reason } }
    runStreams { taskUid runName run attempts events dropped sourceDropped ended createdAt updatedAt }
    ${AGENT_SUBTASKS_FIELDS}
    ${OWN_PROPOSAL_FIELDS}`;

const RELATED_FRAGMENT = 'fragment Related on TaskSummary { id vikunjaId project title status }';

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

export interface TaskSummary {
	id: string;
	/** The Vikunja task the task mirrors; null for a task only Gordon holds. */
	vikunjaId: number | null;
	project: string;
	title: string;
	status: TaskStatus;
	mode: TaskMode;
	agent: string | null;
	effort: string | null;
	/** The task's cores and memory choices, by name; null for none (its labels decide): read by the task page only. */
	cores?: string | null;
	memory?: string | null;
	local: boolean;
	manualSteps: boolean;
	/** Whether review bots' suggestions start follow-ups on the task's pull requests: read by the task page only. */
	fixSuggestions?: boolean;
	/** What filed the task; null for the owner, or an agent other than the cluster triage agent. Read by the board, list and task pages. */
	origin?: TaskOrigin | null;
	/** Whether the task carries the trusted auto-merge label, as the task sync last read it: read by the task page only. */
	autoMerge?: boolean;
	/** Archived by the Vikunja import: read-only, every command on it refused. */
	archived: boolean;
	/** Deleted by the owner (deleteTask): off the board, the list and the inbox. */
	deleted?: boolean;
	createdAt: string;
	updatedAt: string;
	/** When the owner's timed snooze ends; null without one or once over. Read by the task page only. */
	snoozedUntil?: string | null;
	/** Whether the task is snoozed until no open task blocks it. Read by the task page only. */
	snoozedUntilUnblocked?: boolean;
	/** How many open tasks block it. Read by the task page only. */
	openBlockers?: number;
	/** The owner's priority of the task; null without one. Read by the task page and the board. */
	priority?: TaskPriority | null;
}

export type RelatedTask = Pick<TaskSummary, 'id' | 'vikunjaId' | 'project' | 'title' | 'status'>;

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
	state: string;
	phase: string | null;
	generation: number;
	createdAt: string;
	updatedAt: string;
	/** How its current generation ended; null (or absent) before it finished. */
	end?: RunEnd | null;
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

/** An attachment Gordon holds: imported from Vikunja (vikunjaId), or uploaded in the web app (vikunjaId null). url is where its content is served, null when not stored (missing says why). */
export interface Attachment {
	id: string;
	vikunjaId: number | null;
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
}

/** A memory limit choice a task may name: its name and the limit, a Kubernetes quantity (8Gi). */
export interface MemoryChoice {
	name: string;
	memory: string;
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
	/** The projects the task may be moved to: every routed one but its own; none in a project Gordon does not route. */
	moveProjects: string[];
	/** The task's description in descriptionFormat; null while it has none. */
	description: string | null;
	/** Vikunja's HTML, or the Markdown of an edit in Gordon. */
	descriptionFormat: DescriptionFormat;
	attachments: Attachment[];
	relations: Relations;
	siblings: RelatedTask[];
	pullRequests: PullRequest[];
	/** The image builds the merges of its pull requests started, as fonderie's latest snapshot holds them. */
	builds: TaskBuild[];
	runs: RunSummary[];
	runStreams: RunStreamData[];
	/** The subtasks the task's agent created, its proposals waiting for the owner's go among them. */
	agentSubtasks: AgentSubtasks;
	/** When the task is an agent's subtask, its own proposal; null otherwise. */
	ownProposal: OwnProposal | null;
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
		moveProjects,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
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
		moveProjects,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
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
		moveProjects,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal,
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
		moveProjects,
		relations,
		siblings,
		pullRequests,
		builds,
		runs,
		runStreams,
		agentSubtasks,
		ownProposal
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

/** A status's colour token suffix (app.css --color-status-*). */
export function statusTone(status: TaskStatus): string {
	return status.toLowerCase().replaceAll('_', '-');
}

/** One row of the thread: an entry, or a run's output where it started. */
export type ThreadItem = { kind: 'entry'; entry: Entry } | { kind: 'run'; uid: string };

/** The transcript's run_event detail of a run that started. */
export const RUN_STARTED = 'started';

/** The entry kinds the thread leaves out: one line of bookkeeping each, shown on the task's history page. */
export const HISTORY_ONLY_KINDS: ReadonlySet<string> = new Set(['run_event', 'command']);

/** The detail of Gordon's start notice (internal/notice.Start). */
export const START_NOTICE = 'start';

/**
 * A start notice recorded as HTML (before notices became Markdown) with a
 * single paragraph: the terse form. The verbose HTML one is also one line,
 * but has several paragraphs and a table.
 */
const SINGLE_HTML_PARAGRAPH = /^<p>(?:(?!<\/?p>|<table)[^])*<\/p>$/;

/**
 * Whether a start notice is the terse one (notice.StartLinkText): the
 * run's name alone, which the run's inline output already shows. In
 * Markdown it is one line; recorded as HTML, one paragraph. The verbose
 * one (notice.StartText: opener, model, effort) spans paragraphs and a
 * table, and stays in the thread, as does an empty start notice.
 */
function terseStart(body: string): boolean {
	const text = body.trim();
	if (text === '' || text.includes('\n')) {
		return false;
	}
	return !text.startsWith('<') || SINGLE_HTML_PARAGRAPH.test(text);
}

/**
 * The message kinds the thread leaves out when their body is blank: a
 * GitHub review with no text (an approval, the review GitHub wraps around
 * an inline reply) is a header with nothing to read.
 */
export const BLANK_HIDDEN_KINDS: ReadonlySet<string> = new Set(['owner_message', 'agent_reply', 'comment', 'review_verdict']);

/** Whether the thread leaves an entry out: HISTORY_ONLY_KINDS, blank BLANK_HIDDEN_KINDS messages, and Gordon's terse start notices. */
export function historyOnly(entry: Pick<Entry, 'kind' | 'detail' | 'body'>): boolean {
	if (HISTORY_ONLY_KINDS.has(entry.kind)) {
		return true;
	}
	if (BLANK_HIDDEN_KINDS.has(entry.kind) && entry.body.trim() === '') {
		return true;
	}
	return entry.kind === 'notice' && entry.detail === START_NOTICE && terseStart(entry.body);
}

/**
 * The thread in order: each entry, and each run stream where its run
 * started: right after the entry of its run's start (a run_event entry
 * whose ref is the run's name and whose detail is "started"), or in place
 * of Gordon's start notice on a pull request naming it (prStartRun),
 * whichever comes first; the n-th stream of a name at its n-th start. A
 * stream whose start is not in the transcript follows every entry, oldest
 * first. Entries historyOnly matches are left out, and so is a pull
 * request start notice whose run has a stream: a run's start still places
 * its stream.
 */
export function placeRuns(entries: Entry[], streams: Pick<RunStreamData, 'taskUid' | 'runName'>[]): ThreadItem[] {
	const starts = new RunStarts(streams);
	const items: ThreadItem[] = [];
	for (const entry of entries) {
		const announced = prStartRun(entry);
		if (announced !== null && starts.count('notice', announced, items)) {
			continue;
		}
		if (!historyOnly(entry)) {
			items.push({ kind: 'entry', entry });
		}
		if (entry.kind === 'run_event' && entry.detail === RUN_STARTED) {
			starts.count('event', entry.ref, items);
		}
	}
	const placed = new Set(items.flatMap((i) => (i.kind === 'run' ? [i.uid] : [])));
	for (const s of streams) {
		if (!placed.has(s.taskUid)) {
			items.push({ kind: 'run', uid: s.taskUid });
		}
	}
	return items;
}

/**
 * The starts of each run name seen so far, by what marked them: its
 * run_event or its pull request start notice. The k-th of either marks
 * the name's k-th start, so a run announced both ways places one stream.
 */
class RunStarts {
	private readonly pending = new Map<string, string[]>();
	private readonly total = new Map<string, number>();
	private readonly seen = { event: new Map<string, number>(), notice: new Map<string, number>() };

	constructor(streams: Pick<RunStreamData, 'taskUid' | 'runName'>[]) {
		for (const s of streams) {
			this.pending.set(s.runName, [...(this.pending.get(s.runName) ?? []), s.taskUid]);
			this.total.set(s.runName, (this.total.get(s.runName) ?? 0) + 1);
		}
	}

	/**
	 * Counts a start of name marked by mark; places its next stream in items
	 * when no other mark counted it. Whether that start has a stream: the
	 * k-th start of a name has one when the task has at least k of them.
	 */
	count(mark: 'event' | 'notice', name: string, items: ThreadItem[]): boolean {
		const other = mark === 'event' ? this.seen.notice : this.seen.event;
		const n = (this.seen[mark].get(name) ?? 0) + 1;
		this.seen[mark].set(name, n);
		if (n > (other.get(name) ?? 0)) {
			const uid = this.pending.get(name)?.shift();
			if (uid !== undefined) {
				items.push({ kind: 'run', uid });
			}
		}
		return n <= (this.total.get(name) ?? 0);
	}
}

/** The thread page of a task (the app's route; see route.ts). */
export function threadHref(id: string): string {
	return `/tasks/${encodeURIComponent(id)}`;
}

export const BY_VIKUNJA_ID_QUERY = `query TaskByVikunjaId($vikunjaId: Int!) {
  taskByVikunjaId(vikunjaId: $vikunjaId) { id }
}`;

/** The Gordon task id of Vikunja task vikunjaId; null when Gordon has none. */
export async function loadGordonId(fetchFn: Fetch, vikunjaId: number): Promise<string | null> {
	const answer = await graphql<{ taskByVikunjaId: { id: string } | null }>(fetchFn, BY_VIKUNJA_ID_QUERY, { vikunjaId });
	return answer.taskByVikunjaId?.id ?? null;
}

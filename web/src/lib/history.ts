// A task's history (Sillage's story folded into the transcript): every
// transcript entry as a dated event on its actor's lane, and each stored
// run as an interval on the agents' lane. Sillage's rules hold: a
// duration only when both ends are known, an unknown end stays unknown,
// and a quiet stretch is never filled in.
import { decodeHeader, type RunStreamData } from '../run/lib/stored';
import { entryAuthor, type Entry } from './thread';

/** Who acted: the owner and other people, agents, GitHub, Gordon. */
export type Lane = 'people' | 'agents' | 'github' | 'gordon';

export const LANES: readonly { lane: Lane; label: string }[] = [
	{ lane: 'people', label: 'People' },
	{ lane: 'agents', label: 'Agents' },
	{ lane: 'github', label: 'GitHub' },
	{ lane: 'gordon', label: 'Gordon' }
];

/** The kinds Gordon writes about others' work (its notices, a run's, a subtask's, a step's events). */
const GORDON_KINDS = new Set(['notice', 'run_event', 'subtask_event', 'step']);

/** The words of each kind in a row's label. */
const KIND_WORDS: Record<string, string> = {
	task_created: 'created the task',
	owner_message: 'wrote',
	agent_reply: 'replied',
	comment: 'commented',
	review_verdict: 'review',
	notice: 'notice',
	pr_event: 'pull request',
	run_event: 'run',
	subtask_event: 'subtask',
	step: 'steps',
	command: 'command'
};

export interface HistoryEvent {
	kind: 'event';
	key: string;
	lane: Lane;
	/** Milliseconds since the epoch. */
	at: number;
	label: string;
	entry: Entry;
}

export interface HistoryRun {
	kind: 'run';
	key: string;
	lane: 'agents';
	runName: string;
	runner: string | undefined;
	phase: string | undefined;
	/** The run's start (else its creation, else when Gordon first stored it); start says which. */
	at: number;
	start: 'started' | 'created' | 'stored';
	/** Its completion, when the run gave one. */
	end: number | undefined;
	/** Why there is no end: still followed (running), or ended without a completion time (unknown). */
	open: 'running' | 'unknown' | undefined;
	label: string;
}

export type HistoryItem = HistoryEvent | HistoryRun;

export interface History {
	/** Every item, by time (ties: entries before runs, then in transcript or stream order). */
	items: HistoryItem[];
	/** The earliest and latest time drawn (a running run reaches now); equal for a single instant, undefined with nothing. */
	from: number | undefined;
	to: number | undefined;
}

/** The lane of an entry: by its kind, then its source. */
export function laneOf(entry: Entry): Lane {
	if (entry.kind === 'agent_reply') {
		return 'agents';
	}
	if (entry.source === 'github') {
		return 'github';
	}
	if (GORDON_KINDS.has(entry.kind)) {
		return 'gordon';
	}
	return 'people';
}

/** An entry as one line: who, what, and its detail and ref. */
export function eventLabel(entry: Entry): string {
	const who = entryAuthor(entry);
	const words = [who, KIND_WORDS[entry.kind] ?? entry.kind];
	if (entry.detail) {
		words.push(entry.detail);
	}
	if (entry.ref && entry.kind !== 'comment' && entry.kind !== 'owner_message') {
		words.push(entry.ref);
	}
	return words.join(' ');
}

function time(text: string | undefined): number | undefined {
	if (!text) {
		return undefined;
	}
	const t = Date.parse(text);
	return Number.isNaN(t) ? undefined : t;
}

/** A stored run as an interval. */
export function runOf(data: RunStreamData): HistoryRun {
	const header = decodeHeader(data);
	const run = header.run;
	const started = time(run?.started);
	const created = time(run?.created);
	const start = started !== undefined ? 'started' : created !== undefined ? 'created' : 'stored';
	const at = started ?? created ?? time(data.createdAt) ?? 0;
	const end = time(run?.completed);
	const open = end !== undefined ? undefined : data.ended === '' ? 'running' : 'unknown';
	const runner = header.attempts[0]?.runner.kind ?? run?.runner;
	return {
		kind: 'run',
		key: `r${data.taskUid}`,
		lane: 'agents',
		runName: data.runName,
		runner,
		phase: run?.phase,
		at,
		start,
		end,
		open,
		label: `run ${data.runName}${runner ? ` (${runner})` : ''}`
	};
}

/** The history of a task's entries and run streams, read at now (a run still running reaches it). */
export function historyOf(entries: Entry[], streams: RunStreamData[], now: number): History {
	const items: HistoryItem[] = [];
	for (const entry of entries) {
		const at = time(entry.at);
		if (at !== undefined) {
			items.push({ kind: 'event', key: `e${entry.id}`, lane: laneOf(entry), at, label: eventLabel(entry), entry });
		}
	}
	for (const s of streams) {
		items.push(runOf(s));
	}
	// A stable sort keeps transcript and stream order within a time.
	items.sort((a, b) => a.at - b.at || (a.kind === b.kind ? 0 : a.kind === 'event' ? -1 : 1));
	const times = items.flatMap((i) => {
		if (i.kind === 'run' && i.end !== undefined) {
			return [i.at, i.end];
		}
		return i.kind === 'run' && i.open === 'running' ? [i.at, Math.max(i.at, now)] : [i.at];
	});
	return {
		items,
		from: times.length ? Math.min(...times) : undefined,
		to: times.length ? Math.max(...times) : undefined
	};
}

/** What a run's interval says of its length: a duration only when both ends are known. */
export function runSpan(run: HistoryRun, format: (ms: number) => string): string {
	if (run.open === 'running') {
		return 'still running';
	}
	if (run.open === 'unknown') {
		return 'ended, end time not recorded';
	}
	if (run.start !== 'started') {
		return 'start not recorded';
	}
	return format((run.end ?? run.at) - run.at);
}

/** The history page of a task (the app's route; see route.ts). */
export function historyHref(id: string): string {
	return `/tasks/${encodeURIComponent(id)}/history`;
}

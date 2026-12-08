// What the thread page sends: a message to the task's responder (ask or
// do) and the one-click commands no model answers. Each is a mutation that
// stores a command under an idempotency key; the worker decides it from
// the fresh task, and the transcript says what became of it: the entry
// keyed by the command once it is recorded, and a notice keyed by it and
// REFUSED_SUFFIX when it did nothing.
import { graphql, type Fetch } from './api';
import type { Entry, PullRequest, TaskStatus } from './thread';

export type MessageMode = 'ASK' | 'DO';

export const SEND_MUTATION = `mutation SendMessage($id: ID!, $key: String!, $mode: MessageMode!, $text: String!) {
  sendMessage(id: $id, key: $key, mode: $mode, text: $text) { task command duplicate }
}`;

export const RETRACT_MUTATION = `mutation Retract($id: ID!, $key: String!, $message: ID) {
  retract(id: $id, key: $key, message: $message) { task command duplicate }
}`;

/** The one-click commands, by the mutation that sends each. */
export type RowCommand = 'rereview' | 'mergeWhenGreen' | 'closeTask' | 'cancelTask';

export function commandMutation(command: RowCommand): string {
	return `mutation Command($id: ID!, $key: String!) {
  ${command}(id: $id, key: $key) { task command duplicate }
}`;
}

export interface Receipt {
	task: string;
	command: string;
	/** Whether the key was sent before: the first command under it stands. */
	duplicate: boolean;
}

/** The mutations the thread page sends, bound to a transport. */
export interface CommandsApi {
	sendMessage: (id: string, key: string, mode: MessageMode, text: string) => Promise<Receipt>;
	/** Takes back the queued follow-up of Gordon message `message`. */
	retract: (id: string, key: string, message: string) => Promise<Receipt>;
	command: (command: RowCommand, id: string, key: string) => Promise<Receipt>;
}

export function commandsApi(fetchFn: Fetch): CommandsApi {
	return {
		sendMessage: async (id, key, mode, text) =>
			(await graphql<{ sendMessage: Receipt }>(fetchFn, SEND_MUTATION, { id, key, mode, text })).sendMessage,
		retract: async (id, key, message) =>
			(await graphql<{ retract: Receipt }>(fetchFn, RETRACT_MUTATION, { id, key, message })).retract,
		command: async (command, id, key) =>
			(await graphql<Record<RowCommand, Receipt>>(fetchFn, commandMutation(command), { id, key }))[command]
	};
}

/** The API's bound on a message, in bytes. */
export const MAX_MESSAGE_BYTES = 16 * 1024;

export function byteLength(text: string): number {
	return new TextEncoder().encode(text).length;
}

/** The transcript key of the command a mutation stored under key on the task. */
export function commandKey(vikunjaId: number, key: string): string {
	return `command/task/${vikunjaId}/web-${key}`;
}

/** Ends the key of the notice of a command that did nothing. */
export const REFUSED_SUFFIX = '/refused';

export interface RowCommandSpec {
	command: RowCommand;
	label: string;
	/** What the confirmation asks, for a command hard to undo; none sends at once. */
	confirm?: string;
	/** What the button's title says the command does. */
	hint: string;
}

const OPEN: TaskStatus[] = ['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW'];

export const ROW_COMMANDS: RowCommandSpec[] = [
	{ command: 'rereview', label: 'Re-review', hint: "Review the pull request's current head again" },
	{ command: 'mergeWhenGreen', label: 'Merge when green', hint: 'Merge the pull request once its checks and reviews pass' },
	{
		command: 'closeTask',
		label: "Close as won't do",
		confirm: "Close this task as won't do? Its runs are cancelled.",
		hint: "Close the task as won't do"
	},
	{
		command: 'cancelTask',
		label: 'Cancel',
		confirm: "Cancel this task's run? Its work so far stays on the branch.",
		hint: 'Stop the running or queued agent'
	}
];

/**
 * The commands that apply to a task as the page shows it: a re-review
 * needs a pull request, a merge when green and a close an open task, a
 * cancel a running or queued one. The worker decides from the fresh task
 * and may still refuse; the thread then says why.
 */
export function rowCommands(status: TaskStatus, pullRequests: Pick<PullRequest, 'number'>[]): RowCommandSpec[] {
	const open = OPEN.includes(status);
	return ROW_COMMANDS.filter((c) => {
		switch (c.command) {
			case 'rereview':
				return open && pullRequests.length > 0;
			case 'mergeWhenGreen':
			case 'closeTask':
				return open;
			case 'cancelTask':
				return status === 'RUNNING' || status === 'QUEUED';
		}
	});
}

/** What the transcript says of a command sent under an entry key. */
export type Outcome =
	| { state: 'waiting' }
	| { state: 'recorded' }
	/** The worker did nothing: refused, or the task was already as asked. */
	| { state: 'refused'; unchanged: boolean; reason: string };

/** Reads a refusal notice's detail: "refused <reason>" or "unchanged <reason>". */
function refusalOf(notice: Entry): Outcome {
	const [verdict, ...rest] = notice.detail.split(' ');
	return { state: 'refused', unchanged: verdict === 'unchanged', reason: rest.join(' ') || verdict };
}

export function outcomeOf(entryKey: string, entries: Entry[]): Outcome {
	let recorded = false;
	for (const e of entries) {
		if (e.key === entryKey + REFUSED_SUFFIX) {
			return refusalOf(e);
		}
		recorded ||= e.key === entryKey;
	}
	return recorded ? { state: 'recorded' } : { state: 'waiting' };
}

/** What a refusal reads as. */
export function refusalText(o: Extract<Outcome, { state: 'refused' }>): string {
	return o.unchanged ? `changed nothing: ${o.reason}` : `refused: ${o.reason}`;
}

/** The ref of the entry of a message sent with mode DO: its id follows. */
export const MESSAGE_REF = 'message/';

/** How far a message sent through Gordon got. */
export interface Progress {
	label: string;
	tone: 'info' | 'running' | 'success' | 'danger' | 'neutral';
	/** The Gordon message whose queued follow-up can still be taken back. */
	retract?: string;
}

/** Whether entry is a message the owner sent through Gordon (sendMessage). */
export function sentThroughGordon(entry: Entry): boolean {
	return entry.source === 'gordon' && entry.kind === 'owner_message' && (entry.detail === 'ask' || entry.detail === 'do');
}

/** The run events of the follow-up of Gordon message id: its run is named
 * ...-followup-msg<id>, a retry of it ...-retry<n>. */
function followUpEvents(id: string, entries: Entry[]): Entry[] {
	const name = new RegExp(`-followup-msg${id}(-retry\\d+)?$`);
	return entries.filter((e) => e.kind === 'run_event' && name.test(e.ref));
}

const RUN_PROGRESS: Record<string, Pick<Progress, 'label' | 'tone'>> = {
	queued: { label: 'do · queued', tone: 'info' },
	started: { label: 'do → run started', tone: 'running' },
	succeeded: { label: 'do · run finished', tone: 'success' },
	failed: { label: 'do · run failed', tone: 'danger' },
	stopped: { label: 'do · taken back or stopped', tone: 'neutral' }
};

/**
 * How far the message of entry got, from the entries after it: refused
 * (the notice keyed by it), an ask answered or still answering (its reply
 * is keyed ask/<session>/<task>/<key>), a do's follow-up run queued,
 * started or ended. A queued do can be retracted until it starts.
 */
export function progressOf(entry: Entry, entries: Entry[]): Progress | undefined {
	if (!sentThroughGordon(entry) || !entry.key) {
		return undefined;
	}
	const outcome = outcomeOf(entry.key, entries);
	if (outcome.state === 'refused') {
		return { label: `${entry.detail} · ${refusalText(outcome)}`, tone: outcome.unchanged ? 'neutral' : 'danger' };
	}
	if (entry.detail === 'ask') {
		const reply = '/' + entry.key.slice('command/task/'.length);
		const answered = entries.some((e) => e.kind === 'agent_reply' && !!e.key && e.key.startsWith('ask/') && e.key.endsWith(reply));
		return answered ? { label: 'ask · answered', tone: 'success' } : { label: 'ask · answering…', tone: 'info' };
	}
	if (!entry.ref.startsWith(MESSAGE_REF)) {
		return undefined;
	}
	const id = entry.ref.slice(MESSAGE_REF.length);
	const last = followUpEvents(id, entries).at(-1);
	if (!last) {
		return { label: 'do · deciding…', tone: 'info' };
	}
	const p = RUN_PROGRESS[last.detail] ?? { label: `do · run ${last.detail}`, tone: 'neutral' as const };
	return last.detail === 'queued' ? { ...p, retract: id } : p;
}

/** The mode the reply box starts in: ask where the task takes one, else do. */
export function defaultMode(modes: MessageMode[]): MessageMode | undefined {
	return modes.includes('ASK') ? 'ASK' : modes[0];
}

/** Why the reply box cannot send text, or undefined when it can. */
export function sendProblem(text: string): string | undefined {
	if (text.trim() === '') {
		return 'Write a message first.';
	}
	if (byteLength(text) > MAX_MESSAGE_BYTES) {
		return `The message is over ${MAX_MESSAGE_BYTES / 1024} KiB.`;
	}
	return undefined;
}

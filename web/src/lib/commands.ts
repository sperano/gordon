// What the thread page sends: a message to the task's responder (ask or
// do) or a note, which starts nothing and agents read, and the one-click commands no model answers. Each is a mutation that
// stores a command under an idempotency key; the worker decides it from
// the fresh task, and the transcript says what became of it: the entry
// keyed by the command once it is recorded, and a notice keyed by it and
// REFUSED_SUFFIX when it did nothing.
import { graphql, type Fetch } from './api';
import { askHold } from './askhold';
import { dropCommand } from './board';
import { DISPATCH, type OpsTarget, type TaskMode } from './inbox';
import type { PlanningActivity, PlanningState } from './planning';
import type { PlanChoices } from './plan';
import type { AccountChoice, CoreChoice, Entry, MemoryChoice, PullRequest, RunSummary, TaskStatus, TaskSummary } from './thread';

export type MessageMode = 'ASK' | 'DO' | 'NOTE';

/** How the reply box and its pending messages name each mode. */
export const MODE_LABELS: Record<MessageMode, string> = { ASK: 'chat', DO: 'do', NOTE: 'note' };

/** What a note does: nothing but its entry in the thread, which agents read. */
export const NOTE_HINT = 'Note: recorded in the thread; it starts nothing, and agents read it as yours.';

export const SEND_MUTATION = `mutation SendMessage($id: ID!, $key: String!, $mode: MessageMode!, $text: String!) {
  sendMessage(id: $id, key: $key, mode: $mode, text: $text) { task command duplicate }
}`;

export const RETRACT_MUTATION = `mutation Retract($id: ID!, $key: String!, $message: ID) {
  retract(id: $id, key: $key, message: $message) { task command duplicate }
}`;

export const SET_AGENT_MUTATION = `mutation SetAgent($id: ID!, $key: String!, $agent: String!) {
  setAgent(id: $id, key: $key, agent: $agent) { task command duplicate }
}`;

export const SET_RESOURCES_MUTATION = `mutation SetResources($id: ID!, $key: String!, $cores: String!, $memory: String!) {
  setResources(id: $id, key: $key, cores: $cores, memory: $memory) { task command duplicate }
}`;

export const SET_ACCOUNT_MUTATION = `mutation SetAccount($id: ID!, $key: String!, $account: String!) {
  setAccount(id: $id, key: $key, account: $account) { task command duplicate }
}`;

export const SET_MODE_MUTATION = `mutation SetMode($id: ID!, $key: String!, $mode: TaskMode!, $opsTarget: OpsTarget) {
  setMode(id: $id, key: $key, mode: $mode, opsTarget: $opsTarget) { task command duplicate }
}`;

export const MOVE_MUTATION = `mutation MoveTask($id: ID!, $key: String!, $project: String!) {
  moveTask(id: $id, key: $key, project: $project) { task command duplicate }
}`;

export const APPROVE_PLAN_MUTATION = `mutation ApprovePlan($id: ID!, $key: String!, $revision: Int!, $agent: String, $effort: String, $cores: String, $memory: String) {
  approvePlan(id: $id, key: $key, revision: $revision, agent: $agent, effort: $effort, cores: $cores, memory: $memory) { task command duplicate }
}`;

export const KEEP_PLAN_MUTATION = `mutation KeepPlan($id: ID!, $key: String!, $revision: Int!) {
  keepPlan(id: $id, key: $key, revision: $revision) { task command duplicate }
}`;

export const PLAN_NOW_MUTATION = `mutation PlanNow($id: ID!, $key: String!, $text: String) {
  planNow(id: $id, key: $key, text: $text) { task command duplicate }
}`;

export const CANCEL_PLANNING_MUTATION = `mutation CancelPlanning($id: ID!, $key: String!) {
  cancelPlanning(id: $id, key: $key) { task command duplicate }
}`;

/** The one-click commands, by the mutation that sends each (restartChatSession: a chat header's). */
export type RowCommand =
	| 'rereview'
	| 'mergeWhenGreen'
	| 'cancelMergeWhenGreen'
	| 'mergePullRequest'
	| 'completeTask'
	| 'closeTask'
	| 'cancelTask'
	| 'startTask'
	| 'planNow'
	| 'restartTask'
	| 'restartChatSession'
	| 'deleteTask';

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

export const OUTCOME_QUERY = `query CommandOutcome($id: ID!, $key: String!) {
  commandOutcome(id: $id, key: $key) { state unchanged reason }
}`;

/** A commandOutcome or createTaskOutcome answer. */
export interface ApiOutcome {
	state: 'WAITING' | 'RECORDED' | 'REFUSED' | 'FAILED';
	unchanged: boolean;
	reason: string | null;
	/** createTaskOutcome's, once RECORDED: the created task's Gordon id. */
	task?: string | null;
}

export function outcomeFrom(o: ApiOutcome): Outcome {
	switch (o.state) {
		case 'WAITING':
			return { state: 'waiting' };
		case 'RECORDED':
			return o.task ? { state: 'recorded', task: o.task } : { state: 'recorded' };
		case 'REFUSED':
			return { state: 'refused', unchanged: o.unchanged, reason: o.reason ?? '' };
		case 'FAILED':
			return { state: 'failed', reason: o.reason ?? '' };
	}
}

/** The mutations the thread page sends, bound to a transport. */
export interface CommandsApi {
	sendMessage: (id: string, key: string, mode: MessageMode, text: string) => Promise<Receipt>;
	/** Takes back the queued follow-up of Gordon message `message`. */
	retract: (id: string, key: string, message: string) => Promise<Receipt>;
	command: (command: RowCommand, id: string, key: string) => Promise<Receipt>;
	/** Makes agent the task's agent, the model its next runs take. */
	setAgent: (id: string, key: string, agent: string) => Promise<Receipt>;
	/** Sets the task's cores and memory choices ('' for none: the configured default), from its next run. */
	setResources: (id: string, key: string, choice: ResourceChoice) => Promise<Receipt>;
	/** Sets the task's account choice ('' for none: its runner's default account), from its next run. */
	setAccount: (id: string, key: string, account: string) => Promise<Receipt>;
	/** Moves the task to the routed project project. */
	moveTask: (id: string, key: string, project: string) => Promise<Receipt>;
	/** Sets the task's mode: DO, or OPS with opsTarget (taskmode.ts modeTargets). */
	setMode: (id: string, key: string, mode: 'DO' | 'OPS', opsTarget: OpsTarget | null) => Promise<Receipt>;
	/** Approves revision of the task's plan: starts the task (a one-task plan) or queues its children (a children plan).
	 * choices replaces a one-task plan's own, each where not null; omitted, the revision's stand. */
	approvePlan: (id: string, key: string, revision: number, choices?: PlanChoices) => Promise<Receipt>;
	/** Keeps revision of the task's plan as an unapproved draft. */
	keepPlan: (id: string, key: string, revision: number) => Promise<Receipt>;
	/** Asks the project's Session for the task's plan, with text when given (an answer, or what to change). */
	planNow: (id: string, key: string, text: string | null) => Promise<Receipt>;
	/** Cancels the task's open planning request: a late reply is archived as superseded. */
	cancelPlanning: (id: string, key: string) => Promise<Receipt>;
	/** What became of the command sent under key on task id: the transcript's word, else its stored row's. */
	outcome: (id: string, key: string) => Promise<Outcome>;
}

export function commandsApi(fetchFn: Fetch): CommandsApi {
	return {
		sendMessage: async (id, key, mode, text) =>
			(await graphql<{ sendMessage: Receipt }>(fetchFn, SEND_MUTATION, { id, key, mode, text })).sendMessage,
		retract: async (id, key, message) =>
			(await graphql<{ retract: Receipt }>(fetchFn, RETRACT_MUTATION, { id, key, message })).retract,
		command: async (command, id, key) =>
			(await graphql<Record<RowCommand, Receipt>>(fetchFn, commandMutation(command), { id, key }))[command],
		setAgent: async (id, key, agent) =>
			(await graphql<{ setAgent: Receipt }>(fetchFn, SET_AGENT_MUTATION, { id, key, agent })).setAgent,
		setResources: async (id, key, { cores, memory }) =>
			(await graphql<{ setResources: Receipt }>(fetchFn, SET_RESOURCES_MUTATION, { id, key, cores, memory }))
				.setResources,
		setAccount: async (id, key, account) =>
			(await graphql<{ setAccount: Receipt }>(fetchFn, SET_ACCOUNT_MUTATION, { id, key, account })).setAccount,
		moveTask: async (id, key, project) =>
			(await graphql<{ moveTask: Receipt }>(fetchFn, MOVE_MUTATION, { id, key, project })).moveTask,
		setMode: async (id, key, mode, opsTarget) =>
			(await graphql<{ setMode: Receipt }>(fetchFn, SET_MODE_MUTATION, { id, key, mode, opsTarget })).setMode,
		approvePlan: async (id, key, revision, choices) =>
			(
				await graphql<{ approvePlan: Receipt }>(fetchFn, APPROVE_PLAN_MUTATION, {
					id,
					key,
					revision,
					agent: choices?.agent ?? null,
					effort: choices?.effort ?? null,
					cores: choices?.cores ?? null,
					memory: choices?.memory ?? null
				})
			).approvePlan,
		keepPlan: async (id, key, revision) =>
			(await graphql<{ keepPlan: Receipt }>(fetchFn, KEEP_PLAN_MUTATION, { id, key, revision })).keepPlan,
		planNow: async (id, key, text) =>
			(await graphql<{ planNow: Receipt }>(fetchFn, PLAN_NOW_MUTATION, { id, key, text })).planNow,
		cancelPlanning: async (id, key) =>
			(await graphql<{ cancelPlanning: Receipt }>(fetchFn, CANCEL_PLANNING_MUTATION, { id, key })).cancelPlanning,
		outcome: async (id, key) =>
			outcomeFrom((await graphql<{ commandOutcome: ApiOutcome }>(fetchFn, OUTCOME_QUERY, { id, key })).commandOutcome)
	};
}

/** The API's bound on a message, in bytes. */
export const MAX_MESSAGE_BYTES = 16 * 1024;

export function byteLength(text: string): number {
	return new TextEncoder().encode(text).length;
}

/** The transcript key of the command a mutation stored under key on the task with task key taskKey. */
export function commandKey(taskKey: number, key: string): string {
	return `command/task/${taskKey}/web-${key}`;
}

/** What precedes the web key in a task command's transcript key: command/task/<digits>. */
const TASK_COMMAND_PREFIX = /^command\/task\/\d+$/;

/** Whether entryKey is the key of the task command the web sent under key (the task key it names is not needed: the web key is unique). */
function isWebCommandKey(entryKey: string, key: string): boolean {
	const suffix = `/web-${key}`;
	return entryKey.endsWith(suffix) && TASK_COMMAND_PREFIX.test(entryKey.slice(0, -suffix.length));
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
	/** For a toggle, whether its setting is on: its button shows pressed, and its command turns the setting off. */
	on?: boolean;
	/** What the Commands sent list names the command, when its label names the setting instead. */
	sent?: string;
}

/**
 * The statuses of a task already started (route's startedStatuses): a run
 * under way, its pull request in review or ready to merge, or the owner's
 * answer awaited. The worker refuses a start in them, so the page offers
 * none, and a do there is a follow-up of the task's work. A queued task
 * (a start waiting) and an idle one are not started: the worker refuses a
 * do on them.
 */
export const STARTED: TaskStatus[] = ['RUNNING', 'REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU'];

const OPEN: TaskStatus[] = ['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'];

/** The statuses of a task whose pull request is in review (Go's reviewStatuses). */
const IN_REVIEW: TaskStatus[] = ['REVIEW', 'READY_TO_MERGE'];

export const ROW_COMMANDS: RowCommandSpec[] = [
	{
		command: 'startTask',
		label: DISPATCH,
		hint: "Dispatch the task's agent to work on it (the board's drag to running)"
	},
	{
		command: 'restartTask',
		label: 'Restart',
		hint: 'Run the failed run again: its failed Kelos Task is deleted and the same run starts anew'
	},
	{ command: 'rereview', label: 'Re-review', hint: "Review the pull request's current head again" },
	{
		command: 'mergePullRequest',
		label: 'Merge',
		confirm: 'Merge this pull request now?',
		hint: 'Merge the pull request now, at the head found ready to merge'
	},
	{ command: 'mergeWhenGreen', label: 'Auto merge', hint: 'Merge the pull request once its checks and reviews pass' },
	{
		command: 'completeTask',
		label: 'Close as done',
		confirm: 'Close this task as done? Its runs are cancelled.',
		hint: 'Close the task as done, as a merged pull request or a finished chain does'
	},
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
	},
	{
		command: 'deleteTask',
		label: 'Delete',
		confirm:
			"Delete this task? Its runs are cancelled, its pull request closed, and it is closed as won't do and left out of the board, the list and the inbox.",
		hint: 'Delete a task filed by mistake: its page and thread stay'
	}
];

/** The command that turns the task's auto merge on. */
export const MERGE_WHEN_GREEN: RowCommand = 'mergeWhenGreen';

/** The command that turns the task's auto merge off. */
export const CANCEL_MERGE_WHEN_GREEN: RowCommand = 'cancelMergeWhenGreen';

/** The auto-merge button while the task's auto merge is on: a click turns it off. */
export const AUTO_MERGE_ON: Pick<RowCommandSpec, 'command' | 'label' | 'hint' | 'sent'> = {
	command: CANCEL_MERGE_WHEN_GREEN,
	label: 'Auto merge on',
	sent: 'Auto merge off',
	hint: 'Auto merge is on: the pull request is merged once its checks and reviews pass. Click to turn it off'
};

/** The reason a merge when green is refused on a task whose auto merge is on already. */
export const AUTO_MERGE_SET = 'auto-merge-set';

/** The reason a cancel merge when green is refused on a task whose auto merge is off already. */
export const AUTO_MERGE_UNSET = 'auto-merge-unset';

/** An auto-merge toggle sent from the page: its key, and whether it turns auto merge on. */
export interface AutoMergeSend {
	key: string;
	on: boolean;
}

/**
 * The index in sends, oldest first, of the last one that set the task's
 * auto merge as it asked, as the transcript says: done, or refused as so
 * already; -1 when none has. It shows the setting before the task sync
 * reads it into the task; a refusal recorded later takes it back.
 */
export function autoMergeSent(sends: AutoMergeSend[], entries: Entry[]): number {
	for (let i = sends.length - 1; i >= 0; i--) {
		const o = webOutcomeOf(sends[i].key, entries);
		const so = sends[i].on ? AUTO_MERGE_SET : AUTO_MERGE_UNSET;
		if (o.state === 'recorded' || (o.state === 'refused' && o.reason === so)) {
			return i;
		}
	}
	return -1;
}

/** The run families a close cancels: the task's implementation run, the one agent run (Go's run.AgentFamilies). */
const AGENT_FAMILIES = ['task-implement'];

/** The pull-request run families a task leads (Go's prFamilies): a cancel stops them too, in review or not. */
const PR_FAMILIES = ['pr-followup', 'pr-review', 'pr-conflict'];

/** The state of a run no longer live; a close cancels a run in any other. */
const RUN_FINISHED = 'finished';

/** The phase of a run whose Task failed. */
const PHASE_FAILED = 'Failed';

/**
 * A run as a restart reads it: phase is its Task's last phase, restartable
 * the server's answer (RunSummary's); a run without it is none a restart
 * submits again.
 */
export type RestartRun = Pick<RunSummary, 'family' | 'state'> & Partial<Pick<RunSummary, 'phase' | 'restartable'>>;

/**
 * Whether the task's latest run a restart submits again (runs, the most
 * recently created first, as the task page lists them) has finished
 * failed: the worker restarts only that run.
 */
export function latestRunFailed(runs: RestartRun[]): boolean {
	const latest = runs.find((r) => r.restartable);
	return latest !== undefined && latest.state === RUN_FINISHED && latest.phase === PHASE_FAILED;
}

/** The commands whose confirmation only warns that the task's live runs are cancelled. */
const CLOSES: RowCommand[] = ['completeTask', 'closeTask'];

/** Whether a close of the task would cancel a run: one of its agent runs is not finished. */
export function hasLiveRun(runs: Pick<RunSummary, 'family' | 'state'>[]): boolean {
	return runs.some((r) => AGENT_FAMILIES.includes(r.family) && r.state !== RUN_FINISHED);
}

/** Whether a pull-request run the task leads (a follow-up, review or conflict run) is live. */
export function hasLivePRRun(runs: Pick<RunSummary, 'family' | 'state'>[]): boolean {
	return runs.some((r) => PR_FAMILIES.includes(r.family) && r.state !== RUN_FINISHED);
}

/**
 * Whether a cancel would stop something, as the worker decides it
 * (cmdCancel): a running or queued task; a live pull-request run of the
 * task, in review or not; a live agent run out of review (in review the
 * worker leaves an agent run be).
 */
function cancels(status: TaskStatus, runs: Pick<RunSummary, 'family' | 'state'>[]): boolean {
	return (
		status === 'RUNNING' ||
		status === 'QUEUED' ||
		hasLivePRRun(runs) ||
		(hasLiveRun(runs) && !IN_REVIEW.includes(status))
	);
}

/**
 * The commands that apply to a task as the page shows it: a start an open
 * task the board's drag to running would start (dropCommand), but an
 * archived one, read-only, one already started (STARTED) or one whose
 * agent run is live (the worker answers it as a duplicate); a restart an
 * open task, neither archived nor deleted, whose latest run failed
 * (latestRunFailed) and none of whose agent runs is live (the worker
 * refuses it as running); a re-review needs a pull request, a merge a
 * pull request of a task ready to merge, neither archived nor deleted,
 * whose auto merge is off (auto merge merges it), a merge when
 * green and both closes an open task, a cancel an open one it would stop something on (cancels: running,
 * queued, or with a live run it stops, the task's pull-request runs included), a delete any task but an archived or
 * deleted one, always asked first. The worker decides from the fresh task
 * and may still refuse; the thread then says why. A close asks first only
 * when it would cancel a live run of the task; otherwise it sends at once.
 * The merge when green shows whether the task's auto merge is on (autoMerge):
 * while it is, the button is pressed and sends a cancel merge when green.
 * A cancel's confirmation explains that its subtasks are not cancelled with
 * it when the task has any (hasSubtasks): cancelTask stops only the task's
 * own run, parent or not.
 */
export function rowCommands(
	status: TaskStatus,
	pullRequests: Pick<PullRequest, 'number'>[],
	runs: RestartRun[],
	archived = false,
	deleted = false,
	autoMerge = false,
	hasSubtasks = false
): RowCommandSpec[] {
	const open = OPEN.includes(status);
	const live = hasLiveRun(runs);
	return ROW_COMMANDS.filter((c) => {
		switch (c.command) {
			case 'startTask':
				return !archived && !live && !STARTED.includes(status) && dropCommand(status, 'RUNNING') !== null;
			case 'restartTask':
				return !archived && !deleted && open && !live && latestRunFailed(runs);
			case 'rereview':
				return open && pullRequests.length > 0;
			case 'mergePullRequest':
				return !archived && !deleted && !autoMerge && status === 'READY_TO_MERGE' && pullRequests.length > 0;
			case 'mergeWhenGreen':
			case 'completeTask':
			case 'closeTask':
				return open;
			case 'cancelTask':
				return open && cancels(status, runs);
			case 'deleteTask':
				return !archived && !deleted;
		}
	}).map((c) => {
		if (c.command === MERGE_WHEN_GREEN) {
			return autoMerge ? { ...c, ...AUTO_MERGE_ON, on: true } : { ...c, on: false };
		}
		if (c.command === 'cancelTask' && hasSubtasks) {
			return { ...c, confirm: CANCEL_WITH_SUBTASKS_CONFIRM };
		}
		return CLOSES.includes(c.command) && !live ? { ...c, confirm: undefined } : c;
	});
}

/** A cancel's confirmation on a task with subtasks (a parent, or a step of a chain): cancelTask stops only this task's own run, so its subtasks keep running, queued or waiting, each its own to cancel. */
export const CANCEL_WITH_SUBTASKS_CONFIRM =
	"Cancel this task's run? Its work so far stays on the branch. Its subtasks are not cancelled with it: cancel a running or queued one from its own page.";

/** The outbox slot of a start: its command's name. */
export const START_SLOT: RowCommand = 'startTask';

/**
 * Whether a start sent from the page is recorded: the task is starting
 * even while the page has yet to read its new status, so it offers no
 * other start.
 */
export function startRecorded(sent: { slot: string; outcome: Outcome }[]): boolean {
	return sent.some((i) => i.slot === START_SLOT && i.outcome.state === 'recorded');
}

/** The outbox slot of a Plan sent from the task page's row: its command's name. */
export const PLAN_NOW_SLOT: RowCommand = 'planNow';

/** The task page's Plan: the board card's, placed before Dispatch (pageCommands). */
export const PLAN_NOW_COMMAND: RowCommandSpec = {
	command: PLAN_NOW_SLOT,
	label: 'Plan',
	hint: "Ask the project's Session for the task's plan, starting nothing (the board card's Plan)"
};

/** Whether a Plan sent from the page is recorded: the request is under way even while the page has yet to read the task's new planning. */
export function planNowRecorded(sent: { slot: string; outcome: Outcome }[]): boolean {
	return sent.some((i) => i.slot === PLAN_NOW_SLOT && i.outcome.state === 'recorded');
}

/** The run families of a task's own work (Go's run.TaskFamilies); a plan run (task-plan) is none of them. */
export const TASK_FAMILIES = ['task-implement', 'task-followup', 'task-wake', 'alert-triage'];

/** What workRun reads of a run. */
export type WorkRunFacts = Pick<RunSummary, 'family'> & Partial<Pick<RunSummary, 'moved'>>;

/**
 * Whether a run counts as the task's work (Go's route.workRuns): one of
 * TASK_FAMILIES and no moved run, which an agent that moved the task out
 * of its old project leaves behind.
 */
export function workRun(r: WorkRunFacts): boolean {
	return TASK_FAMILIES.includes(r.family) && !r.moved;
}

/** Whether the task's work runs are all moved runs, and at least one (Go's route.onlyMovedRuns): the moved task reads as a draft. */
export function onlyMovedRuns(runs: WorkRunFacts[]): boolean {
	const work = runs.filter((r) => TASK_FAMILIES.includes(r.family));
	return work.length > 0 && work.every((r) => r.moved === true);
}

/** The planning states of an answered request, whose task waits on the owner (Go's route.PlanningAnswered). */
const PLANNING_ANSWERED: PlanningState[] = ['NEEDS_YOUR_ANSWER', 'PLAN_READY'];

/**
 * Whether a start of the task is the owner's Dispatch on its answered
 * planning request (Go's route.planningHeldStart): the request holds the
 * unarchived task in waiting on you and no run of its work was ever
 * recorded (workRun: a moved run is none). The worker accepts that start, superseding the request,
 * though it refuses any other start of a task waiting on you.
 */
export function planningHeldStart(
	status: TaskStatus,
	planning: Pick<PlanningActivity, 'state'> | null | undefined,
	runs: WorkRunFacts[],
	archived = false
): boolean {
	return (
		!archived &&
		status === 'WAITING_ON_YOU' &&
		planning !== null &&
		planning !== undefined &&
		PLANNING_ANSWERED.includes(planning.state) &&
		!runs.some(workRun)
	);
}

/** The row's Dispatch: ROW_COMMANDS' own spec. */
const START_COMMAND = ROW_COMMANDS.find((c) => c.command === START_SLOT) as RowCommandSpec;

/**
 * The task page's row commands: specs (rowCommands) with Dispatch added when
 * heldStart (planningHeldStart) says the worker accepts it though specs
 * hold none, and Plan placed before Dispatch when planNow
 * (planNowOffered) says it applies. Dispatch stays offered until a start
 * sent from the page is recorded, a planning request under way or a
 * recorded Plan included: the worker's start supersedes the request.
 * Plan goes once a start or a Plan sent from the page is
 * recorded: the page has yet to read the task's new status or planning,
 * and offering it then would send a second command.
 */
export function pageCommands(
	specs: RowCommandSpec[],
	planNow: boolean,
	heldStart: boolean,
	sent: { slot: string; outcome: Outcome }[]
): RowCommandSpec[] {
	const started = startRecorded(sent);
	const kept = specs.filter((c) => c.command !== START_SLOT || !started);
	const row = heldStart && !started && !kept.some((c) => c.command === START_SLOT) ? withStart(kept) : kept;
	if (!planNow || started || planNowRecorded(sent)) {
		return row;
	}
	const at = row.findIndex((c) => c.command === START_SLOT);
	return at < 0 ? [PLAN_NOW_COMMAND, ...row] : [...row.slice(0, at), PLAN_NOW_COMMAND, ...row.slice(at)];
}

/** specs with Dispatch first, where rowCommands places it. */
function withStart(specs: RowCommandSpec[]): RowCommandSpec[] {
	return [START_COMMAND, ...specs.filter((c) => c.command !== START_SLOT)];
}

/** Whether what became of a sent command is decided: the task may have changed. */
export function commandDecided(outcome: Outcome): boolean {
	return outcome.state !== 'waiting' && outcome.state !== 'unknown';
}

/** The outbox slot of an agent change. */
export const AGENT_SLOT = 'setAgent';

/** The statuses in which the task's agent may change: open, and no run of it live (the worker refuses one then). */
const AGENT_CHANGEABLE: TaskStatus[] = ['BACKLOG', 'QUEUED', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'];

/**
 * The agents the task page's agent select offers: every agent the task
 * may be set to but its own, none for an archived task, a closed one or
 * one whose agent is running. The worker decides from the fresh task and
 * may still refuse; the row then says why.
 */
export function agentTargets(status: TaskStatus, archived: boolean, agents: string[], current: string | null): string[] {
	return archived || !AGENT_CHANGEABLE.includes(status) ? [] : agents.filter((a) => a !== current);
}

/** The outbox slot of a cores or memory change. */
export const RESOURCES_SLOT = 'setResources';

/** A task's cores and memory choices, by name; '' for none, when its runs take the configured default. */
export interface ResourceChoice {
	cores: string;
	memory: string;
}

/** What the task page's cores and memory selects offer. */
export interface ResourceOptions {
	cores: CoreChoice[];
	memory: MemoryChoice[];
	/** The task's choices, '' for none. */
	current: ResourceChoice;
	/** Whether a run of the task is live: it keeps what it started with. */
	live: boolean;
}

/** How the outbox line names no choice. */
export const DEFAULT_CHOICE = 'default';

/** The outbox line of a resources change. */
export function resourcesLabel(choice: ResourceChoice): string {
	return `Cores: ${choice.cores || DEFAULT_CHOICE} · memory: ${choice.memory || DEFAULT_CHOICE}`;
}

/**
 * Whether the task page offers the cores and memory selects: on an open
 * task that is not archived, a running one included (the change applies
 * from its next run). The worker decides from the fresh task and may
 * still refuse; the row then says why.
 */
export function resourcesChangeable(status: TaskStatus, archived: boolean): boolean {
	return !archived && OPEN.includes(status);
}

/** The outbox slot of an account change. */
export const ACCOUNT_SLOT = 'setAccount';

/** What the task page's account select offers. */
export interface AccountOptions {
	choices: AccountChoice[];
	/** The task's choice, '' for none. */
	current: string;
	/** Whether a run of the task is live: it keeps what it started with. */
	live: boolean;
}

/** The outbox line of an account change. */
export function accountChangeLabel(account: string): string {
	return `Account: ${account || DEFAULT_CHOICE}`;
}

/** The outbox slot of a move. */
export const MOVE_SLOT = 'moveTask';

/** The statuses in which a pull request of the task is open: the worker refuses a move then. */
const PR_OPEN: TaskStatus[] = ['REVIEW', 'READY_TO_MERGE'];

/**
 * The projects the task page's move select offers: every routed project
 * but the task's own, none for an archived or closed task, one with a
 * live agent run, or one whose pull request is open (in review). The worker decides
 * from the fresh task and its pull request, and may still refuse; the
 * row then says why.
 */
export function moveTargets(
	status: TaskStatus,
	archived: boolean,
	projects: string[],
	runs: Pick<RunSummary, 'family' | 'state'>[]
): string[] {
	return archived || !OPEN.includes(status) || PR_OPEN.includes(status) || hasLiveRun(runs) ? [] : projects;
}

/** What the transcript (or, without an entry, the command's stored row) says of a command sent under an entry key. */
export type Outcome =
	| { state: 'waiting' }
	/** Acted on; task is the Gordon id of the task a createTask created, when Gordon says it. */
	| { state: 'recorded'; task?: string }
	/** The worker did nothing: refused, or the task was already as asked. */
	| { state: 'refused'; unchanged: boolean; reason: string }
	/** Gordon gave up on it after its last attempt. */
	| { state: 'failed'; reason: string }
	/** Gordon was asked for the row's answer until the page gave up: look at the task. */
	| { state: 'unknown' };

/** What an unknown outcome reads as. */
export const UNKNOWN_OUTCOME_TEXT = 'sent, but Gordon has not said what became of it: look at the task';

/** Reads a refusal notice's detail: "refused <reason>" or "unchanged <reason>". */
function refusalOf(notice: Entry): Outcome {
	const [verdict, ...rest] = notice.detail.split(' ');
	return { state: 'refused', unchanged: verdict === 'unchanged', reason: rest.join(' ') || verdict };
}

export function outcomeOf(entryKey: string, entries: Entry[]): Outcome {
	return outcomeWhere((k) => k === entryKey, (k) => k === entryKey + REFUSED_SUFFIX, entries);
}

/** The outcome of the task command the web sent under key, among the entries of its task. */
export function webOutcomeOf(key: string, entries: Entry[]): Outcome {
	return outcomeWhere(
		(k) => isWebCommandKey(k, key),
		(k) => k.endsWith(REFUSED_SUFFIX) && isWebCommandKey(k.slice(0, -REFUSED_SUFFIX.length), key),
		entries
	);
}

function outcomeWhere(isCommand: (k: string) => boolean, isRefusal: (k: string) => boolean, entries: Entry[]): Outcome {
	let recorded = false;
	for (const e of entries) {
		if (e.key && isRefusal(e.key)) {
			return refusalOf(e);
		}
		recorded ||= !!e.key && isCommand(e.key);
	}
	return recorded ? { state: 'recorded' } : { state: 'waiting' };
}

/** What a refusal reads as. */
export function refusalText(o: Extract<Outcome, { state: 'refused' }>): string {
	return o.unchanged ? `changed nothing: ${o.reason}` : `refused: ${o.reason}`;
}

/** What a decided outcome that did nothing reads as: a refusal, or a failure. */
export function notDoneText(o: Extract<Outcome, { state: 'refused' | 'failed' }>): string {
	return o.state === 'failed' ? `failed: ${o.reason}` : refusalText(o);
}

/** The ref of the entry of a message sent with mode DO: its id follows. */
export const MESSAGE_REF = 'message/';

/** What precedes MESSAGE_REF in the ref of a do an ask relayed for the owner (send_do). */
export const ASK_FOR_OWNER_REF = 'ask-for-owner/';

/** The message id the ref of a do's entry (or a former plan's, in an old thread) names, the owner's or an ask's for the owner; undefined for any other ref. */
export function messageIdOf(ref: string): string | undefined {
	const own = ref.startsWith(ASK_FOR_OWNER_REF) ? ref.slice(ASK_FOR_OWNER_REF.length) : ref;
	return own.startsWith(MESSAGE_REF) ? own.slice(MESSAGE_REF.length) : undefined;
}

/** How far a message sent through Gordon got. */
export interface Progress {
	label: string;
	tone: 'info' | 'running' | 'success' | 'danger' | 'neutral';
	/** More than the label says (a held ask's notice), the chip's tooltip. */
	title?: string;
	/** The Gordon message whose queued follow-up can still be taken back. */
	retract?: string;
}

/** The chat mode's stored detail on a transcript entry. */
const ASK_DETAIL = 'ask';

/** The Plan command's stored detail on a transcript entry. */
const PLAN_NOW_DETAIL = 'plan-now';

/** A transcript entry's detail as shown: the stored `ask` reads as chat, `plan-now` as planning. */
export function detailLabel(detail: string): string {
	if (detail === ASK_DETAIL) {
		return 'chat';
	}
	if (detail === PLAN_NOW_DETAIL) {
		return 'planning';
	}
	return detail;
}

/** The details of a message the owner sent through Gordon: ask, do, and plan, a former mode still in old threads (nothing new is sent as one). */
const SENT_DETAILS = ['ask', 'do', 'plan'];

/** Whether entry is a message the owner sent through Gordon (sendMessage). */
export function sentThroughGordon(entry: Entry): boolean {
	return entry.source === 'gordon' && entry.kind === 'owner_message' && SENT_DETAILS.includes(entry.detail);
}

/** The run events of the follow-up of Gordon message id: its run is named
 * ...-followup-msg<id>, a retry of it ...-retry<n>. */
function followUpEvents(id: string, entries: Entry[]): Entry[] {
	const name = new RegExp(`-followup-msg${id}(-retry\\d+)?$`);
	return entries.filter((e) => e.kind === 'run_event' && name.test(e.ref));
}

/** What names the task's implementation run (grdn-<task>-<project>-impl-<variant>, a retry of it -retry<n>) in a run event's ref. */
const IMPL_RUN = /-impl-/;

/** The run events of the task's implementation run after the entry of message: the run a do on a task not started started, in a thread from before Gordon refused one. One before the message is another start's. */
function implEventsAfter(message: Entry, entries: Entry[]): Entry[] {
	const from = entries.findIndex((e) => e.id === message.id);
	if (from < 0) {
		return [];
	}
	return entries.filter((e, i) => i > from && e.kind === 'run_event' && IMPL_RUN.test(e.ref));
}

/** A message's run progress, by its run event; the label follows the message's mode (do). */
const RUN_PROGRESS: Record<string, Pick<Progress, 'label' | 'tone'>> = {
	queued: { label: '· queued', tone: 'info' },
	started: { label: '→ run started', tone: 'running' },
	succeeded: { label: '· run finished', tone: 'success' },
	failed: { label: '· run failed', tone: 'danger' },
	stopped: { label: '· taken back or stopped', tone: 'neutral' },
	// Taken by the run answering the task while it ran (its queued run stopped first).
	delivered: { label: '→ delivered to the running agent', tone: 'running' }
};

/**
 * How far the message of entry got, from the entries after it: refused
 * (the notice keyed by it), an ask answered or still answering (its reply
 * is keyed ask/<session>/<task>/<key>), a do's follow-up run queued,
 * started or ended; a queued one can be retracted until it starts. A do
 * on a task not started, in a thread from before Gordon refused one,
 * started the task instead: without a follow-up run, the implementation
 * run's events after the message say how far it got, and it is not
 * retractable as a message (the task is cancelled instead).
 */
export function progressOf(entry: Entry, entries: Entry[]): Progress | undefined {
	if (!sentThroughGordon(entry) || !entry.key) {
		return undefined;
	}
	const outcome = outcomeOf(entry.key, entries);
	if (outcome.state === 'refused') {
		return { label: `${detailLabel(entry.detail)} · ${refusalText(outcome)}`, tone: outcome.unchanged ? 'neutral' : 'danger' };
	}
	if (entry.detail === 'ask') {
		return askProgress(entry.key.slice('command/task/'.length), entries);
	}
	const id = messageIdOf(entry.ref);
	if (id === undefined) {
		return undefined;
	}
	const followUp = followUpEvents(id, entries).at(-1);
	if (followUp) {
		const p = runProgress(entry.detail, followUp);
		return followUp.detail === 'queued' ? { ...p, retract: id } : p;
	}
	const start = implEventsAfter(entry, entries).at(-1);
	return start ? runProgress(entry.detail, start) : { label: `${entry.detail} · deciding…`, tone: 'info' };
}

/** How far the run of a message in mode got, as its last run event says. */
function runProgress(mode: string, last: Entry): Progress {
	const known = RUN_PROGRESS[last.detail];
	return known ? { ...known, label: `${mode} ${known.label}` } : { label: `${mode} · run ${last.detail}`, tone: 'neutral' };
}

/** An ask's progress: answered (its reply keyed ask/<session>/<value>), or answering, held on its way to its Session (askHold). */
function askProgress(value: string, entries: Entry[]): Progress {
	const answered = entries.some((e) => e.kind === 'agent_reply' && !!e.key && e.key.startsWith('ask/') && e.key.endsWith('/' + value));
	if (answered) {
		return { label: 'chat · answered', tone: 'success' };
	}
	const hold = askHold(value, entries);
	return hold ? { label: `chat · answering… · ${hold.label}`, tone: hold.tone, title: hold.text } : { label: 'chat · answering…', tone: 'info' };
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

/** What a do message does, by how the worker decides it (route's cmdDo). */
export const DO_HINTS = {
	work: "Send to agent: the task's agent runs on this message, after the run answering the task.",
	archived: 'Send to agent: the task is archived (read-only), so Gordon refuses a do on it.'
} as const;

/**
 * What a do message would do on the task as the page shows it: the worker
 * decides it as a `/gordon` comment (cmdDo), a follow-up of the task's
 * work. A task not started or closed takes none: the API's messageModes
 * leaves do out there, and the reply box does not list it. An archived
 * task is read-only: Gordon refuses a do on it (route's
 * ReasonTaskArchived), whatever its status, and this says why.
 */
export function doHint(archived: boolean): string {
	return archived ? DO_HINTS.archived : DO_HINTS.work;
}

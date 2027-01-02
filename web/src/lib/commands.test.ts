import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	detailLabel,
	autoMergeSent,
	CANCEL_PLANNING_MUTATION,
	commandDecided,
	commandKey,
	commandMutation,
	agentTargets,
	commandsApi,
	defaultMode,
	DO_HINTS,
	doHint,
	hasLivePRRun,
	hasLiveRun,
	MAX_MESSAGE_BYTES,
	MOVE_MUTATION,
	SET_ACCOUNT_MUTATION,
	moveTargets,
	pageCommands,
	planningHeldStart,
	onlyMovedRuns,
	workRun,
	PLAN_NOW_COMMAND,
	planNowRecorded,
	resourcesChangeable,
	resourcesLabel,
	SET_RESOURCES_MUTATION,
	notDoneText,
	OUTCOME_QUERY,
	outcomeFrom,
	outcomeOf,
	webOutcomeOf,
	messageIdOf,
	progressOf,
	sentThroughGordon,
	refusalText,
	RETRACT_MUTATION,
	ROW_COMMANDS,
	rowCommands,
	latestRunFailed,
	SEND_MUTATION,
	sendProblem,
	SET_AGENT_MUTATION,
	APPROVE_PLAN_MUTATION,
	SET_MODE_MUTATION,
	STARTED,
	startRecorded,
	type AutoMergeSend,
	type Outcome,
	type RowCommand
} from './commands';
import type { TaskStatus } from './thread';
import type { PlanningState } from './planning';
import { entry } from './thread.fixture';

function answering(data: unknown, bodies: unknown[]): Fetch {
	return async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
}

const KEY = commandKey(1001, 'k1');
// 'plan' is a former mode: old threads still hold messages sent as one.
const sent = (id: number, mode: 'ask' | 'do' | 'plan', ref = '') =>
	entry(id, { source: 'gordon', kind: 'owner_message', detail: mode, ref, body: 'go', key: KEY });
const runEvent = (id: number, detail: string, ref: string) =>
	entry(id, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail, ref, body: '', key: `run/${ref}/${detail}` });
const refusal = (id: number, detail: string) =>
	entry(id, { source: 'gordon', kind: 'notice', author: 'gordon', detail, body: '', key: `${KEY}/refused` });

describe('commandsApi', () => {
	it('sends a message with its mode, text and key', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'do', duplicate: false };
		const api = commandsApi(answering({ sendMessage: receipt }, bodies));
		expect(await api.sendMessage('1', 'k1', 'DO', 'wrap it')).toEqual(receipt);
		expect(bodies).toEqual([{ query: SEND_MUTATION, variables: { id: '1', key: 'k1', mode: 'DO', text: 'wrap it' } }]);
	});

	it('retracts the message named', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'retract', duplicate: false };
		expect(await commandsApi(answering({ retract: receipt }, bodies)).retract('1', 'k2', '42')).toEqual(receipt);
		expect(bodies).toEqual([{ query: RETRACT_MUTATION, variables: { id: '1', key: 'k2', message: '42' } }]);
	});

	it('cancels the open planning request', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'cancel-planning', duplicate: false };
		expect(await commandsApi(answering({ cancelPlanning: receipt }, bodies)).cancelPlanning('1', 'k3')).toEqual(receipt);
		expect(bodies).toEqual([{ query: CANCEL_PLANNING_MUTATION, variables: { id: '1', key: 'k3' } }]);
	});

	it('sets the agent named', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'set-agent', duplicate: false };
		expect(await commandsApi(answering({ setAgent: receipt }, bodies)).setAgent('1', 'k4', 'gpt-sol')).toEqual(receipt);
		expect(bodies).toEqual([{ query: SET_AGENT_MUTATION, variables: { id: '1', key: 'k4', agent: 'gpt-sol' } }]);
	});

	it('approves the plan revision named, with the choices given and null for the rest', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'approve-plan', duplicate: false };
		const api = commandsApi(answering({ approvePlan: receipt }, bodies));
		expect(await api.approvePlan('1', 'k7', 2, { agent: 'gpt-sol', effort: null, cores: 'cores:8', memory: null })).toEqual(receipt);
		expect(await api.approvePlan('1', 'k8', 3)).toEqual(receipt);
		expect(bodies).toEqual([
			{
				query: APPROVE_PLAN_MUTATION,
				variables: { id: '1', key: 'k7', revision: 2, agent: 'gpt-sol', effort: null, cores: 'cores:8', memory: null }
			},
			{ query: APPROVE_PLAN_MUTATION, variables: { id: '1', key: 'k8', revision: 3, agent: null, effort: null, cores: null, memory: null } }
		]);
	});

	it('sets the mode named, ops with its target', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'set-mode', duplicate: false };
		const api = commandsApi(answering({ setMode: receipt }, bodies));
		expect(await api.setMode('1', 'k5', 'OPS', 'AWS')).toEqual(receipt);
		expect(await api.setMode('1', 'k6', 'DO', null)).toEqual(receipt);
		expect(bodies).toEqual([
			{ query: SET_MODE_MUTATION, variables: { id: '1', key: 'k5', mode: 'OPS', opsTarget: 'AWS' } },
			{ query: SET_MODE_MUTATION, variables: { id: '1', key: 'k6', mode: 'DO', opsTarget: null } }
		]);
	});

	it('sets the cores and memory named, none as empty', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'set-resources', duplicate: false };
		const api = commandsApi(answering({ setResources: receipt }, bodies));
		expect(await api.setResources('1', 'k6', { cores: 'cores-8', memory: '' })).toEqual(receipt);
		expect(bodies).toEqual([
			{ query: SET_RESOURCES_MUTATION, variables: { id: '1', key: 'k6', cores: 'cores-8', memory: '' } }
		]);
		await api.setResources('1', 'k7', { cores: '', memory: '16Gi' });
		expect(bodies[1]).toEqual({ query: SET_RESOURCES_MUTATION, variables: { id: '1', key: 'k7', cores: '', memory: '16Gi' } });
	});

	it('sets the account named, none as empty', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'set-account', duplicate: false };
		const api = commandsApi(answering({ setAccount: receipt }, bodies));
		expect(await api.setAccount('1', 'k8', 'secondary')).toEqual(receipt);
		await api.setAccount('1', 'k9', '');
		expect(bodies).toEqual([
			{ query: SET_ACCOUNT_MUTATION, variables: { id: '1', key: 'k8', account: 'secondary' } },
			{ query: SET_ACCOUNT_MUTATION, variables: { id: '1', key: 'k9', account: '' } }
		]);
	});

	it('moves the task to the project named', async () => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command: 'move', duplicate: false };
		expect(await commandsApi(answering({ moveTask: receipt }, bodies)).moveTask('1', 'k5', 'dummy')).toEqual(receipt);
		expect(bodies).toEqual([{ query: MOVE_MUTATION, variables: { id: '1', key: 'k5', project: 'dummy' } }]);
	});

	it.each<RowCommand>(['rereview', 'mergeWhenGreen', 'cancelMergeWhenGreen', 'mergePullRequest', 'completeTask', 'closeTask', 'cancelTask', 'startTask', 'restartTask', 'deleteTask'])('sends %s as its mutation', async (command) => {
		const bodies: unknown[] = [];
		const receipt = { task: '1', command, duplicate: true };
		expect(await commandsApi(answering({ [command]: receipt }, bodies)).command(command, '1', 'k3')).toEqual(receipt);
		expect(bodies).toEqual([{ query: commandMutation(command), variables: { id: '1', key: 'k3' } }]);
		expect(commandMutation(command)).toContain(`${command}(id: $id, key: $key)`);
	});
});

describe('rowCommands', () => {
	const names = (status: TaskStatus, prs = 0, archived = false, deleted = false) =>
		rowCommands(status, Array.from({ length: prs }, (_, i) => ({ number: i + 1 })), [], archived, deleted).map((c) => c.command);

	it('offers what applies to the status', () => {
		expect(names('BACKLOG')).toEqual(['startTask', 'mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask']);
		expect(names('QUEUED')).toEqual(['startTask', 'mergeWhenGreen', 'completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
		expect(names('RUNNING')).toEqual(['mergeWhenGreen', 'completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
		expect(names('WAITING_ON_YOU')).toEqual(['mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask']);
		expect(names('REVIEW', 1)).toEqual(['rereview', 'mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask']);
		expect(names('READY_TO_MERGE', 1)).toEqual(['rereview', 'mergePullRequest', 'mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask']);
	});

	it('offers a merge only on a ready task with a pull request, whose auto merge is off', () => {
		const merges = (status: TaskStatus, prs: number, archived = false, deleted = false, autoMerge = false) =>
			rowCommands(status, Array.from({ length: prs }, (_, i) => ({ number: i + 1 })), [], archived, deleted, autoMerge).filter(
				(c) => c.command === 'mergePullRequest'
			);
		expect(merges('READY_TO_MERGE', 1)).toEqual([
			{
				command: 'mergePullRequest',
				label: 'Merge',
				confirm: 'Merge this pull request now?',
				hint: 'Merge the pull request now, at the head found ready to merge'
			}
		]);
		expect(merges('READY_TO_MERGE', 1, false, false, true)).toEqual([]);
		expect(merges('READY_TO_MERGE', 0)).toEqual([]);
		expect(merges('READY_TO_MERGE', 1, true)).toEqual([]);
		expect(merges('READY_TO_MERGE', 1, false, true)).toEqual([]);
		expect(merges('REVIEW', 1)).toEqual([]);
	});

	it('counts as started the statuses in which the worker refuses a start', () => {
		expect(STARTED).toEqual(['RUNNING', 'REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU']);
	});

	it.each<TaskStatus>(['RUNNING', 'REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU'])('offers no start once the task is %s', (status) => {
		expect(names(status, 1)).not.toContain('startTask');
	});

	it.each<TaskStatus>(['BACKLOG', 'QUEUED'])('offers a start while the task is %s, not yet started', (status) => {
		expect(names(status, 1)).toContain('startTask');
	});

	it('offers no start and no delete on an archived task, which is read-only', () => {
		expect(names('BACKLOG', 0, true)).toEqual(['mergeWhenGreen', 'completeTask', 'closeTask']);
	});

	it('offers no delete on a task deleted already', () => {
		expect(names('WONT_DO', 1, false, true)).toEqual([]);
		expect(names('BACKLOG', 0, false, true)).not.toContain('deleteTask');
	});

	it('offers a re-review only with a pull request', () => {
		expect(names('RUNNING', 1)).toContain('rereview');
		expect(names('REVIEW')).not.toContain('rereview');
	});

	it('offers only a delete on a closed task', () => {
		expect(names('DONE', 1)).toEqual(['deleteTask']);
		expect(names('WONT_DO', 1)).toEqual(['deleteTask']);
	});

	it('confirms only what is hard to undo', () => {
		expect(ROW_COMMANDS.filter((c) => c.confirm).map((c) => c.command)).toEqual(['mergePullRequest', 'completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
	});

	it('always confirms a delete, whether or not a run is live', () => {
		const del = (runs: { family: string; state: string }[]) => rowCommands('BACKLOG', [], runs).find((c) => c.command === 'deleteTask');
		expect(del([])?.confirm).toBe(
			"Delete this task? Its runs are cancelled, its pull request closed, and it is closed as won't do and left out of the board, the list and the inbox."
		);
		expect(del([{ family: 'task-implement', state: 'active' }])?.confirm).toBe(del([])?.confirm);
	});

	it("explains a cancel's effect on subtasks only when the task has any", () => {
		const cancelOf = (hasSubtasks: boolean) =>
			rowCommands('RUNNING', [], [], false, false, false, hasSubtasks).find((c) => c.command === 'cancelTask');
		expect(cancelOf(false)?.confirm).toBe("Cancel this task's run? Its work so far stays on the branch.");
		expect(cancelOf(true)?.confirm).toBe(
			"Cancel this task's run? Its work so far stays on the branch. Its subtasks are not cancelled with it: cancel a running or queued one from its own page."
		);
	});

	const confirmed = (runs: { family: string; state: string }[]) =>
		rowCommands('RUNNING', [], runs)
			.filter((c) => c.confirm)
			.map((c) => c.command);

	it('confirms a close when it cancels a live agent run', () => {
		expect(confirmed([{ family: 'task-implement', state: 'active' }])).toEqual(['completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
		expect(confirmed([{ family: 'task-implement', state: 'submitting' }])).toEqual(['completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
	});

	it('counts only the implementation run as an agent run: a former discuss run or a follow-up is not one', () => {
		expect(hasLiveRun([{ family: 'task-implement', state: 'active' }])).toBe(true);
		expect(hasLiveRun([{ family: 'task-implement', state: 'finished' }])).toBe(false);
		expect(hasLiveRun([{ family: 'task-discuss', state: 'active' }])).toBe(false);
		expect(hasLiveRun([{ family: 'task-followup', state: 'active' }])).toBe(false);
		expect(confirmed([{ family: 'task-discuss', state: 'active' }])).toEqual(['cancelTask', 'deleteTask']);
	});

	it('confirms a close when any agent run of several is live', () => {
		expect(
			confirmed([
				{ family: 'task-implement', state: 'finished' },
				{ family: 'pr-review', state: 'active' },
				{ family: 'task-implement', state: 'active' }
			])
		).toEqual(['completeTask', 'closeTask', 'cancelTask', 'deleteTask']);
	});

	const cancels = (status: TaskStatus, runs: { family: string; state: string }[]) =>
		rowCommands(status, [{ number: 1 }], runs).some((c) => c.command === 'cancelTask');

	it('offers a cancel on a live pull-request run of the task, in review or not', () => {
		for (const family of ['pr-followup', 'pr-review', 'pr-conflict']) {
			expect(hasLivePRRun([{ family, state: 'active' }])).toBe(true);
			expect(hasLivePRRun([{ family, state: 'submitting' }])).toBe(true);
			expect(hasLivePRRun([{ family, state: 'finished' }])).toBe(false);
			expect(cancels('REVIEW', [{ family, state: 'active' }])).toBe(true);
			expect(cancels('READY_TO_MERGE', [{ family, state: 'submitting' }])).toBe(true);
			expect(cancels('WAITING_ON_YOU', [{ family, state: 'active' }])).toBe(true);
		}
		expect(hasLivePRRun([{ family: 'task-implement', state: 'active' }])).toBe(false);
		expect(hasLivePRRun([{ family: 'task-followup', state: 'active' }])).toBe(false);
	});

	it('offers a cancel on a live agent run out of review only, and none on a finished run or a closed task', () => {
		expect(cancels('WAITING_ON_YOU', [{ family: 'task-implement', state: 'active' }])).toBe(true);
		expect(cancels('BACKLOG', [{ family: 'task-implement', state: 'active' }])).toBe(true);
		expect(cancels('REVIEW', [{ family: 'task-implement', state: 'active' }])).toBe(false);
		expect(cancels('READY_TO_MERGE', [{ family: 'task-implement', state: 'active' }])).toBe(false);
		expect(cancels('REVIEW', [{ family: 'pr-review', state: 'finished' }])).toBe(false);
		expect(cancels('REVIEW', [{ family: 'task-followup', state: 'active' }])).toBe(false);
		expect(cancels('DONE', [{ family: 'pr-review', state: 'active' }])).toBe(false);
		expect(cancels('WONT_DO', [{ family: 'task-implement', state: 'active' }])).toBe(false);
	});

	const restarts = (status: TaskStatus, runs: { family: string; state: string; phase?: string | null; restartable: boolean }[], archived = false, deleted = false) =>
		rowCommands(status, [], runs, archived, deleted).filter((c) => c.command === 'restartTask').length;
	const failed = { family: 'task-implement', state: 'finished', phase: 'Failed', restartable: true };

	it('offers a restart once the latest run failed, whatever kind it was', () => {
		expect(restarts('WAITING_ON_YOU', [failed])).toBe(1);
		const review = [
			{ family: 'pr-review', state: 'finished', phase: 'Failed', restartable: true },
			{ family: 'task-implement', state: 'finished', phase: 'Succeeded', restartable: true }
		];
		expect(restarts('REVIEW', review)).toBe(1);
		expect(restarts('WAITING_ON_YOU', [{ family: 'pr-open', state: 'finished', phase: 'Succeeded', restartable: false }, failed])).toBe(1);
	});

	it('offers no restart when the latest run did not fail, is live, or there is none', () => {
		expect(restarts('WAITING_ON_YOU', [])).toBe(0);
		expect(restarts('WAITING_ON_YOU', [{ family: 'task-followup', state: 'finished', phase: 'Succeeded', restartable: true }, failed])).toBe(0);
		expect(restarts('RUNNING', [{ family: 'task-implement', state: 'active', phase: 'Running', restartable: true }])).toBe(0);
		expect(restarts('WAITING_ON_YOU', [{ family: 'task-implement', state: 'finished', phase: null, restartable: true }])).toBe(0);
	});

	it('offers no restart of a failed latest run while an agent run of the task is live', () => {
		const review = { family: 'pr-review', state: 'finished', phase: 'Failed', restartable: true };
		expect(restarts('REVIEW', [review, { family: 'task-implement', state: 'active', phase: 'Running', restartable: true }])).toBe(0);
		expect(restarts('REVIEW', [review, { family: 'task-implement', state: 'finished', phase: 'Succeeded', restartable: true }])).toBe(1);
	});

	it('offers no restart on a closed, archived or deleted task', () => {
		expect(restarts('DONE', [failed])).toBe(0);
		expect(restarts('WONT_DO', [failed])).toBe(0);
		expect(restarts('WAITING_ON_YOU', [failed], true)).toBe(0);
		expect(restarts('WAITING_ON_YOU', [failed], false, true)).toBe(0);
	});

	it('reads only the latest run the server answers restartable', () => {
		const steps = { family: 'post-merge-steps', state: 'finished', phase: 'Failed', restartable: false };
		expect(latestRunFailed([steps])).toBe(false);
		expect(latestRunFailed([{ family: 'task-implement', state: 'finished', phase: 'Failed' }])).toBe(false);
		expect(latestRunFailed([steps, { family: 'pr-conflict', state: 'finished', phase: 'Failed', restartable: true }])).toBe(true);
		expect(latestRunFailed([steps, { family: 'pr-conflict', state: 'finished', phase: 'Succeeded', restartable: true }])).toBe(false);
	});

	it('offers no start while an agent run of the task is live, and one once it finished', () => {
		const starts = (runs: { family: string; state: string }[]) =>
			rowCommands('QUEUED', [], runs).filter((c) => c.command === 'startTask').length;
		expect(starts([{ family: 'task-implement', state: 'submitting' }])).toBe(0);
		expect(starts([{ family: 'task-implement', state: 'finished' }])).toBe(1);
		expect(starts([{ family: 'pr-review', state: 'active' }])).toBe(1);
	});

	it('closes at once when no agent run is live', () => {
		expect(confirmed([])).toEqual(['cancelTask', 'deleteTask']);
		expect(confirmed([{ family: 'task-implement', state: 'finished' }])).toEqual(['cancelTask', 'deleteTask']);
		expect(confirmed([{ family: 'pr-review', state: 'active' }])).toEqual(['cancelTask', 'deleteTask']);
	});

	const merge = (autoMerge?: boolean) =>
		rowCommands('REVIEW', [{ number: 1 }], [], false, false, autoMerge).find((c) => c.command === 'mergeWhenGreen');

	it('offers an auto merge off by default', () => {
		expect(merge()).toEqual({
			command: 'mergeWhenGreen',
			label: 'Auto merge',
			hint: 'Merge the pull request once its checks and reviews pass',
			on: false
		});
		expect(merge(false)).toEqual(merge());
	});

	it('shows the auto merge on while the task has it, as a toggle that turns it off', () => {
		const on = rowCommands('REVIEW', [{ number: 1 }], [], false, false, true);
		expect(on.find((c) => c.command === 'mergeWhenGreen')).toBeUndefined();
		expect(on.find((c) => c.command === 'cancelMergeWhenGreen')).toEqual({
			command: 'cancelMergeWhenGreen',
			label: 'Auto merge on',
			hint: 'Auto merge is on: the pull request is merged once its checks and reviews pass. Click to turn it off',
			sent: 'Auto merge off',
			on: true
		});
	});

	it('leaves the other commands as they are when auto merge is on', () => {
		const toggles = ['mergeWhenGreen', 'cancelMergeWhenGreen'];
		const others = (autoMerge: boolean) =>
			rowCommands('REVIEW', [{ number: 1 }], [], false, false, autoMerge).filter((c) => !toggles.includes(c.command));
		expect(others(true)).toEqual(others(false));
	});
});

describe('autoMergeSent', () => {
	const on = (key: string): AutoMergeSend => ({ key, on: true });
	const off = (key: string): AutoMergeSend => ({ key, on: false });
	const command = (id: number, k: string, name = 'merge-when-green') =>
		entry(id, { source: 'gordon', kind: 'command', detail: name, body: '', key: commandKey(1001, k) });
	const refused = (id: number, k: string, reason: string, unchanged: boolean) =>
		entry(id, {
			source: 'gordon',
			kind: 'notice',
			detail: `${unchanged ? 'unchanged' : 'refused'} ${reason}`,
			body: `merge-when-green was refused: ${reason}`,
			key: `${commandKey(1001, k)}/refused`
		});

	it('is -1 until the transcript holds a toggle sent', () => {
		expect(autoMergeSent([], [command(1, 'k1')])).toBe(-1);
		expect(autoMergeSent([on('k1')], [])).toBe(-1);
		expect(autoMergeSent([on('k2')], [command(1, 'k1')])).toBe(-1);
	});

	it('is the index of one recorded', () => {
		expect(autoMergeSent([on('k0'), on('k1')], [command(1, 'k1')])).toBe(1);
	});

	it('is the index of one refused because the task has it so already', () => {
		expect(autoMergeSent([on('k1')], [command(1, 'k1'), refused(2, 'k1', 'auto-merge-set', true)])).toBe(0);
		expect(autoMergeSent([off('k1')], [command(1, 'k1', 'cancel-merge-when-green'), refused(2, 'k1', 'auto-merge-unset', true)])).toBe(0);
	});

	it('is -1 when one is refused for another reason, or as so already the other way', () => {
		expect(autoMergeSent([on('k1')], [command(1, 'k1'), refused(2, 'k1', 'auto-merge-off', false)])).toBe(-1);
		expect(autoMergeSent([on('k1')], [command(1, 'k1'), refused(2, 'k1', 'auto-merge-unset', true)])).toBe(-1);
		expect(autoMergeSent([off('k1')], [command(1, 'k1', 'cancel-merge-when-green'), refused(2, 'k1', 'auto-merge-set', true)])).toBe(-1);
	});

	it('is the last decided toggle, whatever the transcript order', () => {
		const entries = [command(2, 'k2', 'cancel-merge-when-green'), command(1, 'k1')];
		expect(autoMergeSent([on('k1'), off('k2')], entries)).toBe(1);
		expect(autoMergeSent([on('k1'), off('k2'), on('k3')], entries)).toBe(1);
	});

	it('reads a toggle by its web key whatever task key the entry names, not a similar key', () => {
		const at = (key: string) => entry(1, { source: 'gordon', kind: 'command', detail: 'merge-when-green', body: '', key });
		expect(autoMergeSent([on('k1')], [at('command/task/1001734/web-k1')])).toBe(0);
		expect(autoMergeSent([on('k1')], [at('command/task/1001734/web-k10')])).toBe(-1);
		expect(autoMergeSent([on('k1')], [at('command/task/1001734/xweb-k1')])).toBe(-1);
		expect(autoMergeSent([on('k1')], [at('command/project/p/web-k1')])).toBe(-1);
	});
});

describe('startRecorded', () => {
	const recorded: Outcome = { state: 'recorded' };
	it('holds only a start the transcript recorded', () => {
		expect(startRecorded([{ slot: 'startTask', outcome: recorded }])).toBe(true);
		expect(startRecorded([{ slot: 'startTask', outcome: { state: 'waiting' } }])).toBe(false);
		expect(startRecorded([{ slot: 'startTask', outcome: { state: 'refused', unchanged: true, reason: 'in-progress' } }])).toBe(false);
		expect(startRecorded([{ slot: 'rereview', outcome: recorded }])).toBe(false);
		expect(startRecorded([])).toBe(false);
	});
});

describe('planNowRecorded', () => {
	const recorded: Outcome = { state: 'recorded' };
	it('holds only a Plan the transcript recorded', () => {
		expect(planNowRecorded([{ slot: 'planNow', outcome: recorded }])).toBe(true);
		expect(planNowRecorded([{ slot: 'planNow', outcome: { state: 'waiting' } }])).toBe(false);
		expect(planNowRecorded([{ slot: 'planNow', outcome: { state: 'refused', unchanged: true, reason: 'in-progress' } }])).toBe(false);
		expect(planNowRecorded([{ slot: 'startTask', outcome: recorded }])).toBe(false);
		expect(planNowRecorded([])).toBe(false);
	});
});

describe('pageCommands', () => {
	const backlog = rowCommands('BACKLOG', [], []);
	const names = (specs: { command: string }[]) => specs.map((c) => c.command);
	const recorded: Outcome = { state: 'recorded' };

	it('places Plan before Dispatch when it applies', () => {
		expect(names(pageCommands(backlog, true, false, []))).toEqual([
			'planNow',
			'startTask',
			'mergeWhenGreen',
			'completeTask',
			'closeTask',
			'deleteTask'
		]);
		expect(pageCommands(backlog, true, false, [])[0]).toEqual({
			command: 'planNow',
			label: 'Plan',
			hint: "Ask the project's Session for the task's plan, starting nothing (the board card's Plan)"
		});
	});

	it('leaves the row as is when Plan does not apply', () => {
		expect(pageCommands(backlog, false, false, [])).toEqual(backlog);
	});

	it('puts Plan first when Dispatch is not offered', () => {
		const noStart = backlog.filter((c) => c.command !== 'startTask');
		expect(pageCommands(noStart, true, false, [])).toEqual([PLAN_NOW_COMMAND, ...noStart]);
	});

	it('keeps Dispatch but drops Plan once a Plan sent from the page is recorded', () => {
		expect(names(pageCommands(backlog, true, false, [{ slot: 'planNow', outcome: recorded }]))).toEqual([
			'startTask',
			'mergeWhenGreen',
			'completeTask',
			'closeTask',
			'deleteTask'
		]);
	});

	it('offers neither Plan nor Dispatch once a start sent from the page is recorded', () => {
		const rest = ['mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask'];
		expect(names(pageCommands(backlog, true, false, [{ slot: 'startTask', outcome: recorded }]))).toEqual(rest);
		expect(names(pageCommands(backlog, true, true, [{ slot: 'startTask', outcome: recorded }]))).toEqual(rest);
	});

	it('keeps both while a sent Plan waits or once it is refused', () => {
		const both = ['planNow', 'startTask', 'mergeWhenGreen', 'completeTask', 'closeTask', 'deleteTask'];
		expect(names(pageCommands(backlog, true, false, [{ slot: 'planNow', outcome: { state: 'waiting' } }]))).toEqual(both);
		const refused: Outcome = { state: 'refused', unchanged: true, reason: 'planning-pending' };
		expect(names(pageCommands(backlog, true, false, [{ slot: 'planNow', outcome: refused }]))).toEqual(both);
	});

	it('adds Dispatch first when the planning request holds the start (heldStart)', () => {
		const waiting = rowCommands('WAITING_ON_YOU', [], []);
		expect(names(waiting)).not.toContain('startTask');
		const row = pageCommands(waiting, false, true, []);
		expect(row[0]).toEqual({
			command: 'startTask',
			label: 'Dispatch',
			hint: "Dispatch the task's agent to work on it (the board's drag to running)"
		});
		expect(names(row.slice(1))).toEqual(names(waiting));
	});

	it('adds no second Dispatch when specs already hold one', () => {
		expect(pageCommands(backlog, false, true, [])).toEqual(backlog);
	});
});

describe('workRun and onlyMovedRuns', () => {
	it('counts a run of the task work unless it is a moved run', () => {
		expect(workRun({ family: 'task-implement' })).toBe(true);
		expect(workRun({ family: 'task-implement', moved: false })).toBe(true);
		expect(workRun({ family: 'task-implement', moved: true })).toBe(false);
		expect(workRun({ family: 'task-plan' })).toBe(false);
	});

	it('reads a task whose work runs are all moved runs, and at least one', () => {
		expect(onlyMovedRuns([{ family: 'task-implement', moved: true }, { family: 'task-plan' }])).toBe(true);
		expect(onlyMovedRuns([{ family: 'task-implement', moved: true }, { family: 'task-followup' }])).toBe(false);
		expect(onlyMovedRuns([{ family: 'task-plan', moved: true }])).toBe(false);
		expect(onlyMovedRuns([])).toBe(false);
	});
});

describe('planningHeldStart', () => {
	const run = (family: string) => ({ family });

	it.each<PlanningState>(['NEEDS_YOUR_ANSWER', 'PLAN_READY'])('holds a start of a task its %s request waits on you for', (state) => {
		expect(planningHeldStart('WAITING_ON_YOU', { state }, [])).toBe(true);
		expect(planningHeldStart('WAITING_ON_YOU', { state }, [run('task-plan'), run('pr-review')])).toBe(true);
	});

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'SUPERSEDED', 'FAILED'])('holds none for a %s request', (state) => {
		expect(planningHeldStart('WAITING_ON_YOU', { state }, [])).toBe(false);
	});

	it('holds none without a request', () => {
		expect(planningHeldStart('WAITING_ON_YOU', null, [])).toBe(false);
		expect(planningHeldStart('WAITING_ON_YOU', undefined, [])).toBe(false);
	});

	it.each(['task-implement', 'task-followup', 'task-wake', 'alert-triage'])('holds none once a %s run is recorded', (family) => {
		expect(planningHeldStart('WAITING_ON_YOU', { state: 'PLAN_READY' }, [run(family)])).toBe(false);
	});

	it('holds a start when the only run of its work is a moved run', () => {
		expect(planningHeldStart('WAITING_ON_YOU', { state: 'PLAN_READY' }, [{ family: 'task-implement', moved: true }])).toBe(true);
	});

	it('holds none when a moved run sits beside a run in the current project', () => {
		const runs = [{ family: 'task-implement', moved: true }, { family: 'task-implement' }];
		expect(planningHeldStart('WAITING_ON_YOU', { state: 'PLAN_READY' }, runs)).toBe(false);
	});

	it.each<TaskStatus>(['BACKLOG', 'QUEUED', 'RUNNING', 'REVIEW', 'READY_TO_MERGE', 'DONE'])('holds none in %s', (status) => {
		expect(planningHeldStart(status, { state: 'PLAN_READY' }, [])).toBe(false);
	});

	it('holds none on an archived task', () => {
		expect(planningHeldStart('WAITING_ON_YOU', { state: 'PLAN_READY' }, [], true)).toBe(false);
	});
});

describe('commandDecided', () => {
	it.each<[Outcome, boolean]>([
		[{ state: 'waiting' }, false],
		[{ state: 'unknown' }, false],
		[{ state: 'recorded' }, true],
		[{ state: 'refused', unchanged: false, reason: 'x' }, true],
		[{ state: 'failed', reason: 'x' }, true]
	])('decides %o: %s', (outcome, want) => {
		expect(commandDecided(outcome)).toBe(want);
	});
});

describe('resourcesChangeable', () => {
	it.each<TaskStatus>(['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'])(
		'offers the selects on a %s task',
		(status) => {
			expect(resourcesChangeable(status, false)).toBe(true);
		}
	);

	it.each<TaskStatus>(['DONE', 'WONT_DO'])('offers none on a %s task', (status) => {
		expect(resourcesChangeable(status, false)).toBe(false);
	});

	it('offers none on an archived task', () => {
		expect(resourcesChangeable('BACKLOG', true)).toBe(false);
	});
});

describe('resourcesLabel', () => {
	it('names each choice, none as default', () => {
		expect(resourcesLabel({ cores: 'cores-8', memory: '' })).toBe('Cores: cores-8 · memory: default');
		expect(resourcesLabel({ cores: '', memory: '16Gi' })).toBe('Cores: default · memory: 16Gi');
	});
});

describe('agentTargets', () => {
	const agents = ['claude-opus', 'claude-sonnet', 'gpt-sol'];

	it.each<TaskStatus>(['BACKLOG', 'QUEUED', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'])('offers a %s task every agent but its own', (status) => {
		expect(agentTargets(status, false, agents, 'claude-opus')).toEqual(['claude-sonnet', 'gpt-sol']);
	});

	it('offers every agent to a task with none', () => {
		expect(agentTargets('BACKLOG', false, agents, null)).toEqual(agents);
	});

	it.each<TaskStatus>(['RUNNING', 'DONE', 'WONT_DO'])('offers none to a %s task', (status) => {
		expect(agentTargets(status, false, agents, 'claude-opus')).toEqual([]);
	});

	it('offers none to an archived task', () => {
		expect(agentTargets('BACKLOG', true, agents, 'claude-opus')).toEqual([]);
	});
});

describe('moveTargets', () => {
	const projects = ['dummy', 'sillage'];
	const finished = [{ family: 'task-implement', state: 'finished' }];

	it.each<TaskStatus>(['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU'])('offers a %s task with no live run every project', (status) => {
		expect(moveTargets(status, false, projects, finished)).toEqual(projects);
	});

	it.each<TaskStatus>(['REVIEW', 'READY_TO_MERGE'])('offers none to a %s task, whose pull request is open', (status) => {
		expect(moveTargets(status, false, projects, [])).toEqual([]);
	});

	it.each<TaskStatus>(['DONE', 'WONT_DO'])('offers none to a %s task', (status) => {
		expect(moveTargets(status, false, projects, [])).toEqual([]);
	});

	it('offers none while an agent run is live, whatever other runs do', () => {
		expect(moveTargets('RUNNING', false, projects, [{ family: 'task-implement', state: 'active' }])).toEqual([]);
		expect(moveTargets('RUNNING', false, projects, [{ family: 'task-discuss', state: 'active' }])).toEqual(projects);
		expect(moveTargets('BACKLOG', false, projects, [{ family: 'pr-review', state: 'active' }])).toEqual(projects);
	});

	it('offers none to an archived task', () => {
		expect(moveTargets('BACKLOG', true, projects, [])).toEqual([]);
	});
});

describe('webOutcomeOf', () => {
	const at = (id: number, key: string) => entry(id, { source: 'gordon', kind: 'command', detail: 're-review', key });

	it('matches the entry ending in /web-<key> under command/task/<digits>', () => {
		expect(webOutcomeOf('k1', [at(1, 'command/task/1001734/web-k1')])).toEqual({ state: 'recorded' });
		expect(webOutcomeOf('k1', [at(1, 'command/task/7/web-k1')])).toEqual({ state: 'recorded' });
	});

	it('waits on a similar key', () => {
		for (const key of [
			'command/task/7/web-k10',
			'command/task/7/web-xk1',
			'command/task/7/xweb-k1',
			'command/task/web-k1',
			'command/task/a7/web-k1',
			'command/project/p/web-k1',
			'x/command/task/7/web-k1'
		]) {
			expect(webOutcomeOf('k1', [at(1, key)])).toEqual({ state: 'waiting' });
		}
	});

	it('reads the refusal of the same web key over the command', () => {
		const notice = (key: string) => entry(2, { source: 'gordon', kind: 'notice', detail: 'refused no-open-pull-request', key });
		const command = at(1, 'command/task/7/web-k1');
		expect(webOutcomeOf('k1', [command, notice('command/task/7/web-k1/refused')])).toEqual({
			state: 'refused',
			unchanged: false,
			reason: 'no-open-pull-request'
		});
		expect(webOutcomeOf('k1', [command, notice('command/task/7/web-k10/refused')])).toEqual({ state: 'recorded' });
	});
});

describe('outcomeOf', () => {
	it('waits until the transcript holds the command', () => {
		expect(outcomeOf(KEY, [entry(1)])).toEqual({ state: 'waiting' });
		expect(outcomeOf(KEY, [entry(1, { key: commandKey(1001, 'k10') })])).toEqual({ state: 'waiting' });
	});

	it('reads a recorded command, and its refusal over it', () => {
		const command = entry(1, { source: 'gordon', kind: 'command', detail: 're-review', key: KEY });
		expect(outcomeOf(KEY, [command])).toEqual({ state: 'recorded' });
		const refused = outcomeOf(KEY, [command, refusal(2, 'refused no-open-pull-request')]);
		expect(refused).toEqual({ state: 'refused', unchanged: false, reason: 'no-open-pull-request' });
		const unchanged = outcomeOf(KEY, [command, refusal(2, 'unchanged auto-merge-set')]);
		expect(unchanged).toEqual({ state: 'refused', unchanged: true, reason: 'auto-merge-set' });
		expect([refused, unchanged].map((o) => (o.state === 'refused' ? refusalText(o) : ''))).toEqual([
			'refused: no-open-pull-request',
			'changed nothing: auto-merge-set'
		]);
	});
});

describe('detailLabel', () => {
	it('shows the stored ask detail as chat, plan-now as planning, and any other as stored', () => {
		expect(detailLabel('ask')).toBe('chat');
		expect(detailLabel('plan-now')).toBe('planning');
		expect(detailLabel('do')).toBe('do');
		expect(detailLabel('fan-out')).toBe('fan-out');
	});
});

describe('progressOf', () => {
	it('reads nothing for a message not sent through Gordon', () => {
		expect(progressOf(entry(1), [])).toBeUndefined();
		expect(progressOf(entry(1, { source: 'gordon', kind: 'owner_message', detail: 'do' }), [])).toBeUndefined();
	});

	it('follows an ask to its reply', () => {
		const ask = sent(1, 'ask');
		expect(progressOf(ask, [ask])).toEqual({ label: 'chat · answering…', tone: 'info' });
		const other = entry(2, { source: 'gordon', kind: 'agent_reply', key: 'ask/ask-gordon/1001/web-k10' });
		expect(progressOf(ask, [ask, other])?.label).toBe('chat · answering…');
		const reply = entry(3, { source: 'gordon', kind: 'agent_reply', key: 'ask/ask-gordon/1001/web-k1' });
		expect(progressOf(ask, [ask, other, reply])).toEqual({ label: 'chat · answered', tone: 'success' });
	});

	it('says where a held ask stands until its reply', () => {
		const ask = sent(1, 'ask');
		const body = 'The ask is held: Session ask-gordon is resuming after its idle suspension.';
		const held = entry(2, { source: 'gordon', kind: 'notice', detail: 'ask-held', key: 'ask-held/ask-gordon/1001/web-k1/1', body });
		expect(progressOf(ask, [ask, held])).toEqual({ label: 'chat · answering… · relaunching session…', tone: 'info', title: body });
		const failedBody = 'The ask is held: Session ask-gordon failed.';
		const failed = entry(3, { source: 'gordon', kind: 'notice', detail: 'ask-held', key: 'ask-held/ask-gordon/1001/web-k1/2', body: failedBody });
		expect(progressOf(ask, [ask, held, failed])).toEqual({ label: 'chat · answering… · held: session failed', tone: 'danger', title: failedBody });
		const delivered = entry(4, { source: 'gordon', kind: 'notice', detail: 'ask-delivered', key: 'ask-held/ask-gordon/1001/web-k1/delivered' });
		expect(progressOf(ask, [ask, held, delivered])).toEqual({ label: 'chat · answering…', tone: 'info' });
		const reply = entry(5, { source: 'gordon', kind: 'agent_reply', key: 'ask/ask-gordon/1001/web-k1' });
		expect(progressOf(ask, [ask, held, reply])).toEqual({ label: 'chat · answered', tone: 'success' });
	});

	it("follows a do through its run's events, retractable while queued", () => {
		const run = 'vik-1001-gordon-followup-msg42';
		const message = sent(1, 'do', 'message/42');
		expect(progressOf(message, [message])).toEqual({ label: 'do · deciding…', tone: 'info' });
		const queued = runEvent(2, 'queued', run);
		expect(progressOf(message, [message, queued])).toEqual({ label: 'do · queued', tone: 'info', retract: '42' });
		const started = runEvent(3, 'started', run);
		expect(progressOf(message, [message, queued, started])).toEqual({ label: 'do → run started', tone: 'running' });
		expect(progressOf(message, [message, queued, started, runEvent(4, 'succeeded', run)])?.label).toBe('do · run finished');
		expect(progressOf(message, [message, queued, runEvent(5, 'stopped', run)])).toEqual({
			label: 'do · taken back or stopped',
			tone: 'neutral'
		});
		expect(progressOf(message, [message, queued, runEvent(6, 'failed', run)])?.tone).toBe('danger');
		expect(progressOf(message, [message, queued, runEvent(7, 'stopped', run), runEvent(8, 'delivered', run)])).toEqual({
			label: 'do → delivered to the running agent',
			tone: 'running'
		});
	});

	it("still follows a former plan of an old thread through its run's events under its own name, retractable while queued", () => {
		const run = 'vik-1001-gordon-followup-msg43';
		const message = sent(1, 'plan', 'message/43');
		expect(sentThroughGordon(message)).toBe(true);
		expect(sentThroughGordon(entry(9, { source: 'gordon', kind: 'owner_message', detail: 'note', body: 'noted', key: KEY }))).toBe(false);
		expect(progressOf(message, [message])).toEqual({ label: 'plan · deciding…', tone: 'info' });
		const queued = runEvent(2, 'queued', run);
		expect(progressOf(message, [message, queued])).toEqual({ label: 'plan · queued', tone: 'info', retract: '43' });
		expect(progressOf(message, [message, queued, runEvent(3, 'started', run)])).toEqual({
			label: 'plan → run started',
			tone: 'running'
		});
		expect(progressOf(message, [message, queued, runEvent(4, 'evicted', run)])).toEqual({
			label: 'plan · run evicted',
			tone: 'neutral'
		});
		expect(progressOf(message, [message, refusal(5, 'refused no-agent-label')])).toEqual({
			label: 'plan · refused: no-agent-label',
			tone: 'danger'
		});
	});

	it("follows a do an ask relayed for the owner by the message its ref names, retractable while queued", () => {
		const run = 'grdn-1001-gordon-followup-msg44';
		const message = sent(1, 'do', 'ask-for-owner/message/44');
		expect(progressOf(message, [message])).toEqual({ label: 'do · deciding…', tone: 'info' });
		expect(progressOf(message, [message, runEvent(2, 'queued', run)])).toEqual({ label: 'do · queued', tone: 'info', retract: '44' });
	});

	it('follows a do that started the task through the implementation run\'s events after it, without a retract', () => {
		const run = 'grdn-1001-gordon-impl-opus';
		const message = sent(1, 'do', 'message/45');
		const queued = runEvent(2, 'queued', run);
		expect(progressOf(message, [message, queued])).toEqual({ label: 'do · queued', tone: 'info' });
		const started = runEvent(3, 'started', run);
		expect(progressOf(message, [message, queued, started])).toEqual({ label: 'do → run started', tone: 'running' });
		expect(progressOf(message, [message, queued, started, runEvent(4, 'succeeded', run)])).toEqual({ label: 'do · run finished', tone: 'success' });
		expect(progressOf(message, [message, queued, runEvent(5, 'failed', run)])).toEqual({ label: 'do · run failed', tone: 'danger' });
		expect(progressOf(message, [message, queued, runEvent(6, 'evicted', run)])).toEqual({ label: 'do · run evicted', tone: 'neutral' });
		const retry = runEvent(7, 'queued', 'grdn-1001-gordon-impl-opus-retry1');
		expect(progressOf(message, [message, queued, runEvent(6, 'failed', run), retry])).toEqual({ label: 'do · queued', tone: 'info' });
	});

	it("does not count an implementation run event before the message, nor another family's run after it", () => {
		const message = sent(2, 'do', 'message/45');
		const before = runEvent(1, 'started', 'grdn-1001-gordon-impl-opus');
		expect(progressOf(message, [before, message])).toEqual({ label: 'do · deciding…', tone: 'info' });
		const review = runEvent(3, 'started', 'grdn-1001-gordon-review-opus');
		expect(progressOf(message, [before, message, review])).toEqual({ label: 'do · deciding…', tone: 'info' });
	});

	it("prefers the message's follow-up run to the implementation run's events after it", () => {
		const message = sent(1, 'do', 'message/45');
		const impl = runEvent(2, 'started', 'grdn-1001-gordon-impl-opus');
		const followUp = runEvent(3, 'queued', 'grdn-1001-gordon-followup-msg45');
		expect(progressOf(message, [message, impl, followUp])).toEqual({ label: 'do · queued', tone: 'info', retract: '45' });
	});

	it('reads the message id of a do ref, or a former plan\'s, only', () => {
		expect(messageIdOf('message/42')).toBe('42');
		expect(messageIdOf(sent(1, 'plan', 'message/43').ref)).toBe('43');
		expect(messageIdOf('ask-for-owner/message/44')).toBe('44');
		expect(messageIdOf('ask-for-owner')).toBeUndefined();
		expect(messageIdOf('ask-for-owner/other/1')).toBeUndefined();
		expect(messageIdOf('x/message/1')).toBeUndefined();
	});

	it("reads a retry of the message's run, and no other message's", () => {
		const message = sent(1, 'do', 'message/42');
		const others = [runEvent(2, 'started', 'vik-1001-gordon-followup-msg421'), runEvent(3, 'started', 'vik-1001-gordon-followup-cmt42')];
		expect(progressOf(message, [message, ...others])?.label).toBe('do · deciding…');
		const retry = runEvent(4, 'queued', 'vik-1001-gordon-followup-msg42-retry1');
		expect(progressOf(message, [message, ...others, retry])?.retract).toBe('42');
	});

	it('says why a message was refused', () => {
		const message = sent(1, 'do', 'message/42');
		expect(progressOf(message, [message, refusal(2, 'refused task-spec-task-template-invalid')])).toEqual({
			label: 'do · refused: task-spec-task-template-invalid',
			tone: 'danger'
		});
		const ask = sent(1, 'ask');
		expect(progressOf(ask, [ask, refusal(2, 'refused ask-off')])?.label).toBe('chat · refused: ask-off');
	});
});

describe('the reply box', () => {
	it('starts on ask where the task takes one, else on the first mode', () => {
		expect(defaultMode(['ASK', 'DO'])).toBe('ASK');
		expect(defaultMode(['DO', 'NOTE'])).toBe('DO');
		expect(defaultMode(['NOTE'])).toBe('NOTE');
		expect(defaultMode([])).toBeUndefined();
	});

	it('refuses a blank message and one over the bound', () => {
		expect(sendProblem(' \n')).toBe('Write a message first.');
		expect(sendProblem('go')).toBeUndefined();
		expect(sendProblem('a'.repeat(MAX_MESSAGE_BYTES))).toBeUndefined();
		expect(sendProblem('é'.repeat(MAX_MESSAGE_BYTES / 2 + 1))).toBe('The message is over 16 KiB.');
	});
});

describe('a command\'s stored outcome', () => {
	it('reads every state of the API, FAILED with its reason', () => {
		expect(outcomeFrom({ state: 'WAITING', unchanged: false, reason: null })).toEqual({ state: 'waiting' });
		expect(outcomeFrom({ state: 'RECORDED', unchanged: false, reason: null })).toEqual({ state: 'recorded' });
		expect(outcomeFrom({ state: 'RECORDED', unchanged: false, reason: null, task: null })).toEqual({ state: 'recorded' });
		expect(outcomeFrom({ state: 'RECORDED', unchanged: false, reason: null, task: '42' })).toEqual({ state: 'recorded', task: '42' });
		expect(outcomeFrom({ state: 'REFUSED', unchanged: true, reason: 'task-done' })).toEqual({
			state: 'refused',
			unchanged: true,
			reason: 'task-done'
		});
		expect(outcomeFrom({ state: 'FAILED', unchanged: false, reason: 'dead-lettered' })).toEqual({ state: 'failed', reason: 'dead-lettered' });
		expect(outcomeFrom({ state: 'FAILED', unchanged: false, reason: null })).toEqual({ state: 'failed', reason: '' });
	});

	it('says what a command that did nothing reads as', () => {
		expect(notDoneText({ state: 'failed', reason: 'store-unavailable: x' })).toBe('failed: store-unavailable: x');
		expect(notDoneText({ state: 'refused', unchanged: false, reason: 'task-done' })).toBe('refused: task-done');
		expect(notDoneText({ state: 'refused', unchanged: true, reason: 'auto-merge-set' })).toBe('changed nothing: auto-merge-set');
	});

	it('asks commandOutcome for the task and key', async () => {
		const bodies: unknown[] = [];
		const api = commandsApi(answering({ commandOutcome: { state: 'FAILED', unchanged: false, reason: 'dead-lettered' } }, bodies));
		expect(await api.outcome('1', 'k1')).toEqual({ state: 'failed', reason: 'dead-lettered' });
		expect(bodies).toEqual([{ query: OUTCOME_QUERY, variables: { id: '1', key: 'k1' } }]);
	});
});

describe('doHint', () => {
	it('says a do is a follow-up of the work on a task not archived', () => {
		expect(doHint(false)).toBe(DO_HINTS.work);
	});

	it('says Gordon refuses a do on an archived task', () => {
		expect(doHint(true)).toBe(DO_HINTS.archived);
	});

	it('names each outcome', () => {
		expect(DO_HINTS.work).toBe("Send to agent: the task's agent runs on this message, after the run answering the task.");
		expect(DO_HINTS.archived).toBe('Send to agent: the task is archived (read-only), so Gordon refuses a do on it.');
	});
});


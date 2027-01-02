// The run settings a start takes (RunSettingsPanel): the task's kind
// (a code change, or ops with its target), agent, effort, cores, memory,
// account, and its Local and Auto merge flags. The panel edits a whole
// RunSettings; its host sends what changed (changedFields), each field
// through the mutation it has. The task page uses it; the panel takes its
// options and the fields it cannot change, and why, as props
// (RunSettingsOptions.locked), so the new-task dialog can take it later.
import type { OpsTarget, TaskMode } from './inbox';
import { opsTargetLabel } from './inbox';
import type { AccountChoice, CoreChoice, MemoryChoice, TaskSummary } from './thread';

export interface RunSettings {
	/** A KindOption's value: DO, or OPS:<target>. */
	kind: string;
	/** The agent; '' for the project's default. */
	agent: string;
	/** The effort; '' for the agent's own. */
	effort: string;
	/** The cores and memory choices, by name; '' for the configured default. */
	cores: string;
	memory: string;
	/** The account choice, by name; '' for the runner's default account. */
	account: string;
	local: boolean;
	autoMerge: boolean;
}

export type RunSettingField = keyof RunSettings;

/** A kind the panel's segmented control offers. */
export interface KindOption {
	value: string;
	label: string;
	mode: 'DO' | 'OPS';
	opsTarget: OpsTarget | null;
}

/** The kind of a code change (a do task). */
export const KIND_DO = 'DO';

/** The kind of an ops task with target: OPS:<target>. */
export function opsKind(target: OpsTarget): string {
	return `OPS:${target}`;
}

/** The kinds a task may take: a code change, and ops with each target its project is covered by. */
export function kindOptions(opsTargets: readonly OpsTarget[]): KindOption[] {
	return [
		{ value: KIND_DO, label: 'code change', mode: 'DO', opsTarget: null },
		...opsTargets.map((t): KindOption => ({ value: opsKind(t), label: `ops · ${opsTargetLabel(t)}`, mode: 'OPS', opsTarget: t }))
	];
}

/** A task's kind, as KindOption.value: DO, OPS:<target>, or its mode for any other (an ask or label-mode task, no option of the panel's). */
export function kindOf(mode: TaskMode, opsTarget: OpsTarget | null | undefined): string {
	if (mode === 'OPS' && opsTarget) {
		return opsKind(opsTarget);
	}
	return mode;
}

/** What the panel offers. */
export interface RunSettingsOptions {
	kinds: KindOption[];
	agents: string[];
	/** The efforts an agent takes ('' for the project's default agent); empty when it takes none. */
	efforts: (agent: string) => string[];
	cores: CoreChoice[];
	memory: MemoryChoice[];
	accounts: AccountChoice[];
	/** The accounts the agent picked in the panel takes ('' for the project's default agent), when
	 * they follow the pick (a new task's); without it, accounts whatever the pick. */
	accountsFor?: (agent: string) => AccountChoice[];
	/** Why a field cannot change here: each field named is shown, read-only, with its reason. */
	locked: Partial<Record<RunSettingField, string>>;
}

/** The fields of after that differ from before, in the panel's order. */
export function changedFields(before: RunSettings, after: RunSettings): RunSettingField[] {
	return SETTING_FIELDS.filter((f) => before[f] !== after[f]);
}

/** The panel's fields, in its order. */
export const SETTING_FIELDS: RunSettingField[] = ['kind', 'agent', 'effort', 'cores', 'memory', 'account', 'local', 'autoMerge'];

/** A task's settings as its page shows them; autoMerge is the page's reading of it (a toggle sent shows before the sync). */
export function taskSettings(
	task: Pick<TaskSummary, 'mode' | 'opsTarget' | 'agent' | 'effort' | 'cores' | 'memory' | 'account' | 'local'>,
	autoMerge: boolean
): RunSettings {
	return {
		kind: kindOf(task.mode, task.opsTarget),
		agent: task.agent ?? '',
		effort: task.effort ?? '',
		cores: task.cores ?? '',
		memory: task.memory ?? '',
		account: task.account ?? '',
		local: task.local,
		autoMerge
	};
}

/** Why the task page's panel cannot change a field. */
export const TASK_LOCKS = {
	/** Effort and Local: Gordon has no command that changes them once a task exists. */
	created: 'Set when the task is created: Gordon has no command to change it afterwards.',
	/** Kind and agent while a run is live: the worker refuses the change then. */
	live: 'Fixed while a run is live: change it once the run ends.',
	/** An ask or label-mode task's kind: only do and ops are switched. */
	kind: "This task's mode is none the panel switches."
} as const;

/** The fields the task page's panel shows read-only, and why: effort and local always, kind and agent while a run is live, kind of a task neither do nor ops. */
export function taskLocks(mode: TaskMode, live: boolean): Partial<Record<RunSettingField, string>> {
	const locked: Partial<Record<RunSettingField, string>> = { effort: TASK_LOCKS.created, local: TASK_LOCKS.created };
	if (live) {
		locked.kind = TASK_LOCKS.live;
		locked.agent = TASK_LOCKS.live;
	}
	if (mode !== 'DO' && mode !== 'OPS') {
		locked.kind = TASK_LOCKS.kind;
	}
	return locked;
}

/** How a host sends each field the task page can change; each resolves true once its command is stored, false when it was not. */
export interface SettingSenders {
	kind: (choice: KindOption) => Promise<boolean>;
	agent: (agent: string) => Promise<boolean>;
	/** Cores and memory go together (setResources takes both). */
	resources: (cores: string, memory: string) => Promise<boolean>;
	account: (account: string) => Promise<boolean>;
	autoMerge: (on: boolean) => Promise<boolean>;
}

/**
 * Sends what changed from before to after, one command at a time, each
 * stored before the next is sent, so a start sent after them is decided
 * after them: the kind, the agent (never back to none: setAgent takes a
 * name), cores and memory in one command, the account and auto merge.
 * Effort and local have no command on an existing task (TASK_LOCKS):
 * they are not sent. A kind none of kinds names is not sent either.
 * Resolves true once every change is stored; at the first one not
 * stored it sends nothing more and resolves false, so no start follows.
 */
export async function sendSettings(
	before: RunSettings,
	after: RunSettings,
	kinds: readonly KindOption[],
	send: SettingSenders
): Promise<boolean> {
	const changed = new Set(changedFields(before, after));
	const kind = kinds.find((k) => k.value === after.kind);
	const steps: (() => Promise<boolean>)[] = [];
	if (changed.has('kind') && kind) {
		steps.push(() => send.kind(kind));
	}
	if (changed.has('agent') && after.agent !== '') {
		steps.push(() => send.agent(after.agent));
	}
	if (changed.has('cores') || changed.has('memory')) {
		steps.push(() => send.resources(after.cores, after.memory));
	}
	if (changed.has('account')) {
		steps.push(() => send.account(after.account));
	}
	if (changed.has('autoMerge')) {
		steps.push(() => send.autoMerge(after.autoMerge));
	}
	for (const step of steps) {
		if (!(await step())) {
			return false;
		}
	}
	return true;
}

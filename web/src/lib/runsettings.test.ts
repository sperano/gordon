import { describe, expect, it } from 'vitest';
import {
	changedFields,
	KIND_DO,
	kindOf,
	kindOptions,
	opsKind,
	sendSettings,
	SETTING_FIELDS,
	TASK_LOCKS,
	taskLocks,
	taskSettings,
	type RunSettings
} from './runsettings';

const BASE: RunSettings = {
	kind: 'DO',
	agent: 'claude-opus',
	effort: 'high',
	cores: '',
	memory: '',
	account: '',
	local: false,
	autoMerge: false
};

describe('kinds', () => {
	it('offers a code change, then ops with each target', () => {
		expect(kindOptions(['CLUSTER', 'AWS'])).toEqual([
			{ value: 'DO', label: 'code change', mode: 'DO', opsTarget: null },
			{ value: 'OPS:CLUSTER', label: 'ops · cluster', mode: 'OPS', opsTarget: 'CLUSTER' },
			{ value: 'OPS:AWS', label: 'ops · aws', mode: 'OPS', opsTarget: 'AWS' }
		]);
		expect(kindOptions([])).toEqual([{ value: KIND_DO, label: 'code change', mode: 'DO', opsTarget: null }]);
		expect(opsKind('ANSIBLE')).toBe('OPS:ANSIBLE');
	});

	it.each([
		['DO', null, 'DO'],
		['OPS', 'AWS', 'OPS:AWS'],
		['OPS', null, 'OPS'],
		['OPS', undefined, 'OPS'],
		['ASK', null, 'ASK'],
		['AWS_APPLY', null, 'AWS_APPLY']
	] as const)('reads mode %s with target %s as %s', (mode, target, kind) => {
		expect(kindOf(mode, target)).toBe(kind);
	});
});

describe('changedFields', () => {
	it('lists nothing for the same settings, every field in the panel order when all differ', () => {
		expect(changedFields(BASE, { ...BASE })).toEqual([]);
		const all: RunSettings = { kind: 'OPS:AWS', agent: 'x', effort: 'low', cores: 'c', memory: 'm', account: 'a', local: true, autoMerge: true };
		expect(changedFields(BASE, all)).toEqual(SETTING_FIELDS);
		expect(SETTING_FIELDS).toEqual(['kind', 'agent', 'effort', 'cores', 'memory', 'account', 'local', 'autoMerge']);
	});

	it('lists only what changed', () => {
		expect(changedFields(BASE, { ...BASE, memory: 'm16', local: true })).toEqual(['memory', 'local']);
	});
});

describe('taskSettings', () => {
	it('reads a task, nulls as none', () => {
		const task = { mode: 'DO' as const, opsTarget: null, agent: null, effort: null, cores: null, memory: null, account: null, local: true };
		expect(taskSettings(task, true)).toEqual({
			kind: 'DO',
			agent: '',
			effort: '',
			cores: '',
			memory: '',
			account: '',
			local: true,
			autoMerge: true
		});
	});

	it('reads an ops task with its choices', () => {
		const task = {
			mode: 'OPS' as const,
			opsTarget: 'CLUSTER' as const,
			agent: 'claude-opus',
			effort: 'high',
			cores: 'large',
			memory: 'm16',
			account: 'team',
			local: false
		};
		expect(taskSettings(task, false)).toEqual({
			kind: 'OPS:CLUSTER',
			agent: 'claude-opus',
			effort: 'high',
			cores: 'large',
			memory: 'm16',
			account: 'team',
			local: false,
			autoMerge: false
		});
	});
});

describe('taskLocks', () => {
	it('locks effort and local on a task, kind and agent too while a run is live', () => {
		expect(taskLocks('DO', false)).toEqual({ effort: TASK_LOCKS.created, local: TASK_LOCKS.created });
		expect(taskLocks('OPS', true)).toEqual({
			effort: TASK_LOCKS.created,
			local: TASK_LOCKS.created,
			kind: TASK_LOCKS.live,
			agent: TASK_LOCKS.live
		});
	});

	it('locks the kind of a task neither do nor ops, live or not', () => {
		expect(taskLocks('ASK', false)).toEqual({ effort: TASK_LOCKS.created, local: TASK_LOCKS.created, kind: TASK_LOCKS.kind });
		expect(taskLocks('AWS_APPLY', true).kind).toBe(TASK_LOCKS.kind);
		expect(taskLocks('AWS_APPLY', true).agent).toBe(TASK_LOCKS.live);
	});
});

describe('sendSettings', () => {
	function recorder() {
		const calls: string[] = [];
		const done = (name: string) => async () => {
			calls.push(`${name} stored`);
		};
		return {
			calls,
			send: {
				kind: (k: { value: string }) => (calls.push(`kind ${k.value}`), done('kind')()),
				agent: (a: string) => (calls.push(`agent ${a}`), done('agent')()),
				resources: (c: string, m: string) => (calls.push(`resources ${c}/${m}`), done('resources')()),
				account: (a: string) => (calls.push(`account ${a}`), done('account')()),
				autoMerge: (on: boolean) => (calls.push(`autoMerge ${on}`), done('autoMerge')())
			}
		};
	}
	const KINDS = kindOptions(['CLUSTER']);

	it('sends nothing when nothing changed', async () => {
		const r = recorder();
		await sendSettings(BASE, { ...BASE }, KINDS, r.send as never);
		expect(r.calls).toEqual([]);
	});

	it('sends each change in order, each stored before the next', async () => {
		const r = recorder();
		const after: RunSettings = { ...BASE, kind: 'OPS:CLUSTER', agent: 'claude-sonnet', cores: 'large', account: 'team', autoMerge: true };
		await sendSettings(BASE, after, KINDS, r.send as never);
		expect(r.calls).toEqual([
			'kind OPS:CLUSTER',
			'kind stored',
			'agent claude-sonnet',
			'agent stored',
			'resources large/',
			'resources stored',
			'account team',
			'account stored',
			'autoMerge true',
			'autoMerge stored'
		]);
	});

	it('sends cores and memory in one command, with the other unchanged', async () => {
		const r = recorder();
		await sendSettings({ ...BASE, cores: 'small' }, { ...BASE, cores: 'small', memory: 'm16' }, KINDS, r.send as never);
		expect(r.calls).toEqual(['resources small/m16', 'resources stored']);
		const both = recorder();
		await sendSettings(BASE, { ...BASE, cores: 'large', memory: 'm16' }, KINDS, both.send as never);
		expect(both.calls).toEqual(['resources large/m16', 'resources stored']);
	});

	it('sends an account back to none and auto merge off', async () => {
		const r = recorder();
		await sendSettings({ ...BASE, account: 'team', autoMerge: true }, BASE, KINDS, r.send as never);
		expect(r.calls).toEqual(['account ', 'account stored', 'autoMerge false', 'autoMerge stored']);
	});

	it('sends no agent back to none, no kind none of the kinds names, no effort or local', async () => {
		const r = recorder();
		const after: RunSettings = { ...BASE, agent: '', kind: 'OPS:AWS', effort: 'low', local: true };
		await sendSettings(BASE, after, KINDS, r.send as never);
		expect(r.calls).toEqual([]);
	});
});

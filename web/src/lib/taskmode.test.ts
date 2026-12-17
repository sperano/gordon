import { describe, expect, it } from 'vitest';
import { modeTargets } from './taskmode';

const IDLE: { family: string; state: string }[] = [];
const LIVE = [{ family: 'task-implement', state: 'running' }];

describe('modeTargets', () => {
	it('offers do and each covering target but the task\'s own', () => {
		expect(modeTargets('BACKLOG', false, 'DO', null, ['CLUSTER', 'AWS'], IDLE)).toEqual([
			{ value: 'OPS:CLUSTER', label: 'ops · cluster', mode: 'OPS', opsTarget: 'CLUSTER' },
			{ value: 'OPS:AWS', label: 'ops · aws', mode: 'OPS', opsTarget: 'AWS' }
		]);
		expect(modeTargets('WAITING_ON_YOU', false, 'OPS', 'AWS', ['CLUSTER', 'AWS'], IDLE)).toEqual([
			{ value: 'DO', label: 'do', mode: 'DO', opsTarget: null },
			{ value: 'OPS:CLUSTER', label: 'ops · cluster', mode: 'OPS', opsTarget: 'CLUSTER' }
		]);
	});

	it('offers nothing the worker would refuse', () => {
		const targets = ['CLUSTER' as const];
		expect(modeTargets('BACKLOG', true, 'DO', null, targets, IDLE)).toEqual([]);
		expect(modeTargets('DONE', false, 'DO', null, targets, IDLE)).toEqual([]);
		expect(modeTargets('RUNNING', false, 'DO', null, targets, IDLE)).toEqual([]);
		expect(modeTargets('BACKLOG', false, 'PLAN', null, targets, IDLE)).toEqual([]);
		expect(modeTargets('BACKLOG', false, 'ASK', null, targets, IDLE)).toEqual([]);
		expect(modeTargets('BACKLOG', false, 'DO', null, [], IDLE)).toEqual([]);
		expect(modeTargets('WAITING_ON_YOU', false, 'DO', null, targets, LIVE)).toEqual([]);
	});
});

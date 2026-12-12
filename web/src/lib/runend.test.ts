import { describe, expect, it } from 'vitest';
import { runEndText } from './runend';
import type { RunEnd } from './thread';

const end = (over: Partial<RunEnd>): RunEnd => ({
	phase: 'Succeeded',
	message: null,
	response: null,
	startedAt: null,
	completedAt: null,
	durationSeconds: null,
	headSha: null,
	exitCode: null,
	reason: null,
	...over
});

describe('runEndText', () => {
	it('joins the exit with its reason, the duration and the short head', () => {
		expect(runEndText(end({ exitCode: 1, reason: 'Error', durationSeconds: 90, headSha: '0123456789abcdef' }))).toBe(
			'exit 1 (Error) · 1 min 30 s · on 01234567'
		);
	});
	it('shows an exit without a reason, and a reason without an exit', () => {
		expect(runEndText(end({ exitCode: 0 }))).toBe('exit 0');
		expect(runEndText(end({ reason: 'OOMKilled' }))).toBe('OOMKilled');
	});
	it('is empty when nothing is known', () => {
		expect(runEndText(end({}))).toBe('');
	});
});

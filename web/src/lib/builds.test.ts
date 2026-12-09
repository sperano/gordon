import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	BUILDS_STATUS_QUERY,
	CANCEL_BUILD_MUTATION,
	cancelBuild,
	cancelText,
	cancelTone,
	loadBuildsStatus,
	type CancelOutcome
} from './builds';
import { cancelResult } from './builds.fixture';

/** A transport answering data, recording each request's body. */
function answering(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { fetchFn, bodies };
}

describe('loadBuildsStatus', () => {
	it.each(['OFF', 'UP', 'DOWN', 'CONNECTING'])('reads the status %s', async (status) => {
		const { fetchFn, bodies } = answering({ builds: { status } });
		expect(await loadBuildsStatus(fetchFn)).toBe(status);
		expect(bodies).toEqual([{ query: BUILDS_STATUS_QUERY, variables: {} }]);
	});
});

describe('cancelBuild', () => {
	it('sends the id and returns fonderie\'s outcome', async () => {
		const result = cancelResult({ outcome: 'NOT_CANCELLABLE', message: 'build finished', state: 'succeeded' });
		const { fetchFn, bodies } = answering({ cancelBuild: result });
		expect(await cancelBuild(fetchFn, 'b-1')).toEqual(result);
		expect(bodies).toEqual([{ query: CANCEL_BUILD_MUTATION, variables: { id: 'b-1' } }]);
	});

	it("throws the API's error", async () => {
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ errors: [{ message: 'fonderie unavailable' }], data: null }), { status: 200 });
		await expect(cancelBuild(fetchFn, 'b-1')).rejects.toThrow('fonderie unavailable');
	});
});

describe('cancelText', () => {
	it.each([
		[cancelResult(), 'Build b-1 cancelled.'],
		[cancelResult({ outcome: 'NOT_CANCELLABLE', state: 'failed' }), 'Build b-1 already finished (failed).'],
		[cancelResult({ outcome: 'NOT_CANCELLABLE' }), 'Build b-1 already finished.'],
		[cancelResult({ outcome: 'NOT_FOUND', message: 'no such build' }), 'Build b-1 not found.'],
		[cancelResult({ outcome: 'INVALID', problems: ['id: too long', 'id: bad'] }), 'fonderie refused to cancel build b-1: id: too long; id: bad.'],
		[cancelResult({ outcome: 'INVALID', message: 'bad request' }), 'fonderie refused to cancel build b-1: bad request.'],
		[cancelResult({ outcome: 'INVALID' }), 'fonderie refused to cancel build b-1.']
	])('says %o as %s', (result, text) => {
		expect(cancelText('b-1', result)).toBe(text);
	});
});

describe('cancelTone', () => {
	it.each<[CancelOutcome, string]>([
		['CANCELLED', 'success'],
		['NOT_CANCELLABLE', 'warning'],
		['NOT_FOUND', 'warning'],
		['INVALID', 'danger']
	])('gives %s the tone %s', (outcome, tone) => {
		expect(cancelTone({ outcome })).toBe(tone);
	});
});

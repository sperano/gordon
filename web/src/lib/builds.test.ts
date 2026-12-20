import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import {
	BUILDS_AVAILABLE_QUERY,
	BUILDS_SUBSCRIPTION,
	CANCEL_BUILD_MUTATION,
	CANCEL_OUTCOME_QUERY,
	cancelAndWatch,
	cancelBuild,
	cancelOutcome,
	cancelText,
	cancelTone,
	loadBuildsAvailable
} from './builds';
import type { Watched } from './newtaskoutcome';

type Body = { query: string; variables: Record<string, unknown> };

/** A transport answering data for every request, recording each request's body. */
function answering(data: unknown) {
	const bodies: Body[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { fetchFn, bodies };
}

const REFUSED = (reason: string): Watched => ({ state: 'refused', unchanged: false, reason });

describe('BUILDS_SUBSCRIPTION', () => {
	it("reads every build's node, running, pending and finished", () => {
		for (const place of ['running', 'pending', 'finished']) {
			expect(BUILDS_SUBSCRIPTION).toMatch(new RegExp(`${place} \\{[^}]*\\bnode\\b[^}]*\\}`));
		}
	});
});

describe('loadBuildsAvailable', () => {
	it('reads the snapshot time and says the builds are available', async () => {
		const { fetchFn, bodies } = answering({ builds: { snapshot: { generatedAt: '2026-12-09T12:00:00Z' } } });
		expect(await loadBuildsAvailable(fetchFn)).toBe(true);
		expect(bodies).toEqual([{ query: BUILDS_AVAILABLE_QUERY, variables: {} }]);
	});

	it("rejects with the API's error", async () => {
		const fetchFn: Fetch = async () => new Response(JSON.stringify({ errors: [{ message: 'database unavailable' }], data: null }), { status: 200 });
		await expect(loadBuildsAvailable(fetchFn)).rejects.toThrow('database unavailable');
	});
});

describe('cancelBuild', () => {
	it('sends the id and the key and returns the receipt', async () => {
		const { fetchFn, bodies } = answering({ cancelBuild: { build: 'b-1', duplicate: true } });
		expect(await cancelBuild(fetchFn, 'b-1', 'k-1')).toEqual({ build: 'b-1', duplicate: true });
		expect(bodies).toEqual([{ query: CANCEL_BUILD_MUTATION, variables: { id: 'b-1', key: 'k-1' } }]);
	});

	it("throws the API's error", async () => {
		const fetchFn: Fetch = async () => new Response(JSON.stringify({ errors: [{ message: 'unavailable' }], data: null }), { status: 200 });
		await expect(cancelBuild(fetchFn, 'b-1', 'k-1')).rejects.toThrow('unavailable');
	});
});

describe('cancelOutcome', () => {
	it.each<[string, unknown, Watched]>([
		['WAITING', { state: 'WAITING', unchanged: false, reason: null }, { state: 'waiting' }],
		['RECORDED', { state: 'RECORDED', unchanged: false, reason: null }, { state: 'recorded' }],
		['REFUSED', { state: 'REFUSED', unchanged: false, reason: 'build-finished' }, REFUSED('build-finished')],
		['FAILED', { state: 'FAILED', unchanged: false, reason: 'gave up' }, { state: 'failed', reason: 'gave up' }]
	])('reads %s', async (_state, answer, outcome) => {
		const { fetchFn, bodies } = answering({ cancelBuildOutcome: answer });
		expect(await cancelOutcome(fetchFn, 'k-1')).toEqual(outcome);
		expect(bodies).toEqual([{ query: CANCEL_OUTCOME_QUERY, variables: { key: 'k-1' } }]);
	});
});

describe('cancelAndWatch', () => {
	afterEach(() => vi.useRealTimers());

	/** A transport answering the cancel, then each outcome in turn (the last one repeats). */
	function sequence(outcomes: string[]) {
		const bodies: Body[] = [];
		let polls = 0;
		const fetchFn: Fetch = async (_input, init) => {
			const body = JSON.parse(init.body as string) as Body;
			bodies.push(body);
			const data =
				body.query === CANCEL_BUILD_MUTATION
					? { cancelBuild: { build: 'b-1', duplicate: false } }
					: { cancelBuildOutcome: { state: outcomes[Math.min(polls++, outcomes.length - 1)], unchanged: false, reason: null } };
			return new Response(JSON.stringify({ data }), { status: 200 });
		};
		return { fetchFn, bodies };
	}

	it('sends the key, then polls its outcome until it leaves waiting', async () => {
		vi.useFakeTimers();
		const { fetchFn, bodies } = sequence(['WAITING', 'RECORDED']);
		const result = cancelAndWatch(fetchFn, 'b-1', 'k-1', 1000, 10_000);
		await vi.advanceTimersByTimeAsync(0);
		expect(bodies).toEqual([{ query: CANCEL_BUILD_MUTATION, variables: { id: 'b-1', key: 'k-1' } }]);
		await vi.advanceTimersByTimeAsync(1000);
		expect(bodies).toHaveLength(2);
		await vi.advanceTimersByTimeAsync(1000);
		expect(await result).toEqual({ state: 'recorded' });
		expect(bodies.slice(1)).toEqual([
			{ query: CANCEL_OUTCOME_QUERY, variables: { key: 'k-1' } },
			{ query: CANCEL_OUTCOME_QUERY, variables: { key: 'k-1' } }
		]);
		await vi.advanceTimersByTimeAsync(10_000);
		expect(bodies).toHaveLength(3);
	});

	it('is unknown once the poll limit passes while still waiting', async () => {
		vi.useFakeTimers();
		const { fetchFn } = sequence(['WAITING']);
		const result = cancelAndWatch(fetchFn, 'b-1', 'k-1', 1000, 3000);
		await vi.advanceTimersByTimeAsync(3000);
		expect(await result).toEqual({ state: 'unknown' });
	});

	it('rejects, without polling, when the cancel cannot be sent', async () => {
		const bodies: Body[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ errors: [{ message: 'unavailable' }], data: null }), { status: 200 });
		};
		await expect(cancelAndWatch(fetchFn, 'b-1', 'k-1', 1000, 3000)).rejects.toThrow('unavailable');
		expect(bodies).toHaveLength(1);
	});
});

describe('cancelText and cancelTone', () => {
	it.each<[Watched, string, string]>([
		[{ state: 'recorded' }, 'Build b-1 cancelled.', 'success'],
		[REFUSED('build-finished'), 'Build b-1 already finished.', 'warning'],
		[REFUSED('build-not-found'), 'Build b-1 not found.', 'warning'],
		[REFUSED('image-builds-off'), 'Image builds are off: build b-1 was not cancelled.', 'warning'],
		[REFUSED('odd'), 'Cancel of build b-1 refused: odd.', 'danger'],
		[{ state: 'failed', reason: 'gave up' }, 'Could not cancel build b-1: gave up.', 'danger'],
		[{ state: 'unknown' }, 'The cancel of build b-1 is still pending: Gordon has not said yet what became of it.', 'warning'],
		[{ state: 'waiting' }, 'The cancel of build b-1 is still pending: Gordon has not said yet what became of it.', 'warning']
	])('says %o as %s in tone %s', (outcome, text, tone) => {
		expect(cancelText('b-1', outcome)).toBe(text);
		expect(cancelTone(outcome)).toBe(tone);
	});
});

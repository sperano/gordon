import { describe, expect, it } from 'vitest';
import { formatDuration } from '../run/lib/format';
import { eventLabel, historyHref, historyOf, laneOf, runOf, runSpan } from './history';
import { entry, stream } from './thread.fixture';

const T0 = Date.parse('2026-12-06T12:00:00Z');
const MINUTE = 60_000;

function runJSON(over: Record<string, unknown>): string {
	return JSON.stringify({ key: { cluster: 'c', namespace: 'n', taskUID: 'u' }, taskName: 'vik-1001-impl', ...over });
}

describe('laneOf', () => {
	it.each([
		[{ kind: 'agent_reply', source: 'vikunja' }, 'agents'],
		[{ kind: 'agent_reply', source: 'github' }, 'agents'],
		[{ kind: 'pr_event', source: 'github' }, 'github'],
		[{ kind: 'comment', source: 'github' }, 'github'],
		[{ kind: 'notice', source: 'gordon' }, 'gordon'],
		[{ kind: 'run_event', source: 'gordon' }, 'gordon'],
		[{ kind: 'subtask_event', source: 'gordon' }, 'gordon'],
		[{ kind: 'step', source: 'gordon' }, 'gordon'],
		[{ kind: 'owner_message', source: 'vikunja' }, 'people'],
		[{ kind: 'comment', source: 'vikunja' }, 'people'],
		[{ kind: 'task_created', source: 'vikunja' }, 'people'],
		[{ kind: 'command', source: 'gordon' }, 'people']
	])('puts %o on %s', (over, lane) => {
		expect(laneOf(entry(1, over))).toBe(lane);
	});
});

describe('eventLabel', () => {
	it.each([
		[{ kind: 'owner_message', author: 'eric', ref: 'c1' }, 'eric wrote'],
		[{ kind: 'comment', author: 'bob', ref: 'c2' }, 'bob commented'],
		[{ kind: 'run_event', author: '', source: 'gordon', detail: 'started', ref: 'vik-1-impl' }, 'gordon run started vik-1-impl'],
		[{ kind: 'pr_event', author: 'octo', detail: 'opened', ref: 'sperano/gordon#7' }, 'octo pull request opened sperano/gordon#7'],
		[{ kind: 'mystery', author: 'x' }, 'x mystery'],
		[{ kind: 'review_verdict', author: 'gordon-cole-ai[bot]', reviewer: 'review/pr-challenger', detail: 'approve' }, 'review/pr-challenger review approve']
	])('writes %o as %s', (over, label) => {
		expect(eventLabel(entry(1, over))).toBe(label);
	});
});

describe('runOf', () => {
	it('spans a run from its start to its completion, with its runner and phase', () => {
		const run = runOf(
			stream('aa', {
				run: runJSON({ phase: 'succeeded', created: '2026-12-06T11:59:00Z', started: '2026-12-06T12:00:00Z', completed: '2026-12-06T12:05:00Z' }),
				ended: 'run_finished'
			})
		);
		expect(run).toMatchObject({ key: 'raa', at: T0, start: 'started', end: T0 + 5 * MINUTE, open: undefined, phase: 'succeeded', runner: 'claude-code', label: 'run vik-1001-impl (claude-code)' });
		expect(runSpan(run, formatDuration)).toBe('5 min 00 s');
	});

	it('falls back to the creation, then to when Gordon stored it, and says so', () => {
		const created = runOf(stream('aa', { run: runJSON({ phase: 'pending', created: '2026-12-06T12:01:00Z' }) }));
		expect(created).toMatchObject({ at: T0 + MINUTE, start: 'created', open: 'running' });
		expect(runSpan(created, formatDuration)).toBe('still running');
		const stored = runOf(stream('aa', { run: null, attempts: [], ended: 'run_deleted' }));
		expect(stored).toMatchObject({ at: Date.parse('2026-12-06T12:01:00Z'), start: 'stored', open: 'unknown', runner: undefined, phase: undefined, label: 'run vik-1001-impl' });
		expect(runSpan(stored, formatDuration)).toBe('ended, end time not recorded');
	});

	it('gives no duration without a recorded start', () => {
		const run = runOf(stream('aa', { run: runJSON({ phase: 'failed', created: '2026-12-06T12:00:00Z', completed: '2026-12-06T12:02:00Z' }), ended: 'run_finished' }));
		expect(runSpan(run, formatDuration)).toBe('start not recorded');
	});
});

describe('historyOf', () => {
	it('orders entries and runs by time, entries first at a tie, and spans every time', () => {
		const entries = [
			entry(1, { at: '2026-12-06T12:00:00Z' }),
			entry(2, { at: '2026-12-06T12:10:00Z', kind: 'agent_reply', author: 'claude' }),
			entry(3, { at: 'not a time' })
		];
		const streams = [
			stream('aa', { run: runJSON({ phase: 'succeeded', started: '2026-12-06T12:00:00Z', completed: '2026-12-06T12:20:00Z' }), ended: 'run_finished' })
		];
		const h = historyOf(entries, streams, T0 + 60 * MINUTE);
		expect(h.items.map((i) => i.key)).toEqual(['e1', 'raa', 'e2']);
		expect(h.from).toBe(T0);
		expect(h.to).toBe(T0 + 20 * MINUTE);
	});

	it('lets a running run reach now', () => {
		const streams = [stream('aa', { run: runJSON({ phase: 'running', started: '2026-12-06T12:00:00Z' }) })];
		const h = historyOf([], streams, T0 + 7 * MINUTE);
		expect([h.from, h.to]).toEqual([T0, T0 + 7 * MINUTE]);
	});

	it('is empty with nothing', () => {
		expect(historyOf([], [], T0)).toEqual({ items: [], from: undefined, to: undefined });
	});
});

it('links the history tab', () => {
	expect(historyHref('12')).toBe('/tasks/12/history');
});

import { act, render, screen, within } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import HistoryPage from './HistoryPage.svelte';
import type { Thread } from './thread';
import { entry, stream, thread } from './thread.fixture';

const NOW = Date.parse('2026-12-06T13:00:00Z');

function loader(...answers: (Thread | null | Error)[]) {
	return vi.fn(async () => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function rows(): string[] {
	return within(screen.getByRole('list', { name: 'History' }))
		.getAllByRole('listitem')
		.map((li) => li.textContent?.replace(/\s+/g, ' ').trim() ?? '');
}

afterEach(() => {
	vi.useRealTimers();
	document.title = '';
});

const RUN = JSON.stringify({
	key: { cluster: 'c', namespace: 'n', taskUID: 'aa' },
	taskName: 'vik-1001-impl',
	phase: 'succeeded',
	started: '2026-12-06T12:02:00Z',
	completed: '2026-12-06T12:07:30Z'
});

function history(): Thread {
	return thread({
		entries: [
			entry(1, { at: '2026-12-06T12:00:00Z' }),
			entry(2, { at: '2026-12-06T12:08:00Z', source: 'github', kind: 'pr_event', author: 'octo', detail: 'opened', ref: 'sperano/gordon#7' })
		],
		runStreams: [stream('aa', { run: RUN, ended: 'run_finished' }), stream('bb', { run: null, attempts: [], ended: 'run_deleted' })]
	});
}

it('draws the timeline and lists every event and run by time, with the tabs', async () => {
	const onproject = vi.fn();
	render(HistoryPage, { id: '1', load: loader(history()), now: () => NOW, onproject });
	await settle();
	expect(onproject).toHaveBeenCalledWith('gordon');
	const tabs = screen.getByRole('navigation', { name: 'Task views' });
	expect(within(tabs).getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
		['Thread', '/tasks/1', null],
		['History', '/tasks/1/history', 'page'],
		['Cost', '/tasks/1/cost', null]
	]);
	expect(screen.getByRole('heading', { level: 2 }).textContent).toContain('Add retry');
	expect(rows()).toEqual([
		'Dec 6, 2026, 12:00 UTC People eric wrote',
		'Dec 6, 2026, 12:01 UTC (first stored) Agents run vik-1001-impl · phase unknown · ended, end time not recorded',
		'Dec 6, 2026, 12:02 UTC Agents run vik-1001-impl (claude-code) · succeeded · 5 min 30 s',
		'Dec 6, 2026, 12:08 UTC GitHub octo pull request opened sperano/gordon#7'
	]);
	const svg = screen.getByRole('img', { name: "Timeline of the task's history" });
	expect(svg.querySelectorAll('circle.dot')).toHaveLength(2);
	expect([...svg.querySelectorAll('rect.bar')].map((r) => r.getAttribute('class')?.replace(/\s*svelte-\S+/g, ''))).toEqual([
		'bar unknown dashed',
		'bar success'
	]);
	expect(document.title).toBe('Add retry · history · gordon');
});

it('reaches now with a running run', async () => {
	const running = JSON.stringify({ key: { cluster: 'c', namespace: 'n', taskUID: 'aa' }, taskName: 'x', phase: 'running', started: '2026-12-06T12:00:00Z' });
	render(HistoryPage, { id: '1', load: loader(thread({ entries: [], runStreams: [stream('aa', { run: running })] })), now: () => NOW });
	await settle();
	expect(rows()).toEqual(['Dec 6, 2026, 12:00 UTC Agents run vik-1001-impl (claude-code) · running · still running']);
	const svg = screen.getByRole('img');
	expect([...svg.querySelectorAll('text.axis')].map((t) => t.textContent)).toEqual(['Dec 6, 2026, 12:00 UTC', 'Dec 6, 2026, 13:00 UTC']);
	expect(svg.querySelector('rect.bar.running')).not.toBeNull();
});

it('says when nothing happened, the transcript is cut, or there is no task', async () => {
	render(HistoryPage, { id: '1', load: loader(thread({ entries: [], runStreams: [], truncated: true })), now: () => NOW });
	await settle();
	expect(screen.getByText('Nothing has happened on this task yet.')).toBeTruthy();
	expect(screen.getByRole('note').textContent).toContain('its oldest entries are shown');
	expect(screen.queryByRole('list', { name: 'History' })).toBeNull();
});

it('says no task has the id', async () => {
	render(HistoryPage, { id: '9', load: loader(null), now: () => NOW });
	await settle();
	expect(screen.getByText('No task has this id.')).toBeTruthy();
});

it('reads again every interval and keeps the last answer under an error', async () => {
	vi.useFakeTimers();
	const load = loader(history(), new Error('database unavailable'));
	render(HistoryPage, { id: '1', load, now: () => NOW, refreshMs: 1000 });
	await vi.advanceTimersByTimeAsync(0);
	expect(rows()).toHaveLength(4);
	await vi.advanceTimersByTimeAsync(1000);
	expect(load).toHaveBeenCalledTimes(2);
	expect(screen.getByRole('alert').textContent).toBe('Could not read the history: database unavailable');
	expect(rows()).toHaveLength(4);
});

it('draws a failed run in the failure tone, and dashes a run whose start is not recorded', async () => {
	const failed = JSON.stringify({
		key: { cluster: 'c', namespace: 'n', taskUID: 'aa' },
		taskName: 'x',
		phase: 'failed',
		started: '2026-12-06T12:00:00Z',
		completed: '2026-12-06T12:05:00Z'
	});
	const unstarted = JSON.stringify({
		key: { cluster: 'c', namespace: 'n', taskUID: 'bb' },
		taskName: 'y',
		phase: 'succeeded',
		created: '2026-12-06T12:10:00Z',
		completed: '2026-12-06T12:20:00Z'
	});
	const t = thread({ entries: [], runStreams: [stream('aa', { run: failed }), stream('bb', { run: unstarted })] });
	render(HistoryPage, { id: '1', load: loader(t), now: () => NOW });
	await settle();
	const svg = screen.getByRole('img');
	expect([...svg.querySelectorAll('rect.bar')].map((r) => r.getAttribute('class')?.replace(/\s*svelte-\S+/g, ''))).toEqual([
		'bar failure',
		'bar success dashed'
	]);
	expect(rows()[1]).toBe('Dec 6, 2026, 12:10 UTC (created) Agents run vik-1001-impl (claude-code) · succeeded · start not recorded');
});

it("dashes a running run whose start is only the stream's first store", async () => {
	render(HistoryPage, { id: '1', load: loader(thread({ entries: [], runStreams: [stream('aa')] })), now: () => NOW });
	await settle();
	const svg = screen.getByRole('img');
	expect([...svg.querySelectorAll('rect.bar')].map((r) => r.getAttribute('class')?.replace(/\s*svelte-\S+/g, ''))).toEqual([
		'bar running dashed'
	]);
	expect(rows()).toEqual(['Dec 6, 2026, 12:01 UTC (first stored) Agents run vik-1001-impl (claude-code) · running · still running']);
});

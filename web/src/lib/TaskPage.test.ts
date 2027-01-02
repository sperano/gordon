import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { commandsApi, type CommandsApi } from './commands';
import type { DescriptionsApi } from './description';
import TaskPage from './TaskPage.svelte';
import { CLOSED, RECONNECT_NOTICE_DELAY_MS, RETRY_MIN_MS } from './taskstream';
import { FakeSource } from './taskstream.fake';
import type { RunEventPage, Thread, ThreadSide } from './thread';
import { entry, related, runMessage, stream, thread } from './thread.fixture';

const started = (id: number, ref = 'vik-1001-impl') =>
	entry(id, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'started', ref, body: '' });

function sideOf(t: Thread): ThreadSide {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	return side;
}

interface Setup {
	thread?: Thread | null | Error;
	descriptions?: DescriptionsApi;
	side?: ThreadSide | null;
	pages?: RunEventPage[];
	now?: () => number;
	clockMs?: number;
	/** The status a refused stream's probe answers. */
	probe?: number;
	commands?: CommandsApi;
}

/** A live implementation run: the stepper offers Stop run. */
const liveRun = {
	name: 'vik-1001-impl',
	family: 'task-implement',
	agent: 'claude-opus',
	state: 'running',
	phase: 'Running',
	restartable: true,
	generation: 1,
	createdAt: '2026-12-06T12:01:00Z',
	updatedAt: '2026-12-06T12:01:00Z',
	pod: 'pod'
};

/** A refusal the page keeps retrying. */
const SLOTS_FULL = 503;
const UNAUTHORIZED = 401;

/** How often the clock is read in the test of the ages. */
const CLOCK_TEST_MS = 1000;

function setup({ thread: t = thread(), side, pages = [], now, clockMs, descriptions, probe = SLOTS_FULL, commands }: Setup = {}) {
	const sources: FakeSource[] = [];
	const load = vi.fn(async () => {
		if (t instanceof Error) {
			throw t;
		}
		return t;
	});
	const loadSide = vi.fn(async () => (side === undefined ? sideOf(t as Thread) : side));
	const loadEvents = vi.fn(async () => pages.shift() ?? { events: [], next: null });
	const { unmount } = render(TaskPage, {
		id: '1',
		load,
		loadSide,
		loadEvents,
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		probeStream: async () => probe,
		defer: (render: () => void) => render(),
		...(commands ? { commands } : {}),
		...(descriptions ? { descriptions } : {}),
		...(now ? { now } : {}),
		...(clockMs ? { clockMs } : {})
	});
	return { unmount, sources, load, loadSide, loadEvents, last: () => sources[sources.length - 1] };
}

/** The thread's own rows (a run's conversation is a list too). */
function threadItems(): HTMLElement[] {
	return [...screen.getByRole('list', { name: 'Thread' }).querySelectorAll<HTMLElement>(':scope > li')];
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

afterEach(() => {
	vi.useRealTimers();
	document.title = '';
});

describe('TaskPage', () => {
	it('shows the description, the attachments and, for an archived task, the read-only notice', async () => {
		const t = thread();
		setup({
			thread: thread({
				task: { ...t.task, archived: true },
				description: '<p>Imported <img src="/api/attachments/3" alt="shot"></p>',
				attachments: [
					{ id: '3', fileName: 'shot.png', contentType: 'image/png', size: 2048, createdAt: '2026-12-01T10:00:00Z', author: 'eric', url: '/api/attachments/3', missing: null },
					{ id: '4', fileName: 'big.zip', contentType: 'application/zip', size: 512, createdAt: '2026-12-01T10:00:00Z', author: 'eric', url: null, missing: 'too_large' }
				]
			})
		});
		await settle();
		expect(screen.getByRole('note').textContent).toContain('Archived: read-only');
		const description = screen.getByRole('region', { name: 'Idea' });
		expect(description.textContent).toContain('Imported');
		expect(description.querySelector('img')?.getAttribute('src')).toBe('/api/attachments/3');
		const files = screen.getByRole('region', { name: 'Attachments' });
		expect(within(files).getByRole('link', { name: 'shot.png' }).getAttribute('href')).toBe('/api/attachments/3');
		expect(within(files).queryByRole('link', { name: 'big.zip' })).toBeNull();
		expect(files.textContent).toContain('512 B · too large');
	});

	it('edits the description and shows what the API stored', async () => {
		const edit = vi.fn(async () => ({ description: 'Now *Markdown*', descriptionFormat: 'MARKDOWN' as const }));
		const t = thread({ description: '<p>From Vikunja</p>' });
		setup({ thread: { ...t, task: { ...t.task, status: 'BACKLOG' } }, descriptions: { edit } });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		const box = screen.getByRole('textbox', { name: 'Description (Markdown)' });
		expect((box as HTMLTextAreaElement).value).toBe('From Vikunja');
		await fireEvent.input(box, { target: { value: 'Now *Markdown*' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(edit).toHaveBeenCalledWith('1', 'Now *Markdown*');
		expect(screen.getByRole('region', { name: 'Idea' }).querySelector('em')?.textContent).toBe('Markdown');
	});

	it('offers no edit of an archived task', async () => {
		const t = thread({ description: '<p>old</p>' });
		setup({ thread: { ...t, task: { ...t.task, archived: true } }, descriptions: { edit: vi.fn() } });
		await settle();
		expect(screen.getByRole('region', { name: 'Idea' }).textContent).toContain('old');
		expect(screen.queryByRole('button', { name: 'Edit description' })).toBeNull();
	});

	it('keeps a saved description over a side read started before the save', async () => {
		const r = thread({ description: '<p>From Vikunja</p>' });
		const t = { ...r, task: { ...r.task, status: 'BACKLOG' as const } };
		const edit = vi.fn(async () => ({ description: 'Saved', descriptionFormat: 'MARKDOWN' as const }));
		const { last, loadSide } = setup({ thread: t, descriptions: { edit } });
		await settle();
		let release!: () => void;
		loadSide.mockImplementationOnce(() => new Promise((r) => (release = () => r(sideOf(t)))));
		await act(() => last().emit('entry', started(2)));
		expect(loadSide).toHaveBeenCalledTimes(1);
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(screen.getByRole('textbox', { name: 'Description (Markdown)' }), { target: { value: 'Saved' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		loadSide.mockImplementationOnce(() => new Promise(() => {}));
		await act(() => release());
		await settle();
		expect(screen.getByRole('region', { name: 'Idea' }).textContent).toContain('Saved');
		expect(loadSide).toHaveBeenCalledTimes(2);
	});

	it('renders a description written as Markdown', async () => {
		setup({ thread: thread({ description: '## Plan\n\n- render `it`' }) });
		await settle();
		const description = screen.getByRole('region', { name: 'Idea' });
		expect(description.querySelector('.md-heading')?.textContent).toBe('Plan');
		expect(description.querySelector('li code')?.textContent).toBe('it');
		expect(description.textContent).not.toContain('##');
	});

	it('shows the header: the typed fields, the pull requests and the related tasks', async () => {
		setup({
			thread: thread({
				pullRequests: [{ repository: 'sperano/gordon', number: 72, url: 'https://github.com/sperano/gordon/pull/72' }],
				relations: {
					parents: [related('2', 'M3 read side', 'RUNNING')],
					subtasks: [],
					blockedBy: [related('3', 'M3.3 API', 'DONE')],
					blocking: [],
					related: []
				}
			})
		});
		await settle();
		const header = screen.getByRole('banner');
		expect(within(header).getByRole('heading', { level: 2 }).textContent).toBe('Add retry');
		expect([...header.querySelectorAll('.fields > :not(.dates)')].map((c) => c.textContent)).toEqual([
			'do',
			'claude-opus',
			'effort high',
			'default cores',
			'memory default',
			'sperano/gordon#72'
		]);
		expect(within(header).getByRole('link', { name: 'sperano/gordon#72' }).getAttribute('href')).toBe(
			'https://github.com/sperano/gordon/pull/72'
		);
		expect(within(header).getByRole('link', { name: 'M3 read side' }).getAttribute('href')).toBe('/tasks/2');
		expect(within(header).getByText('blocked by').nextElementSibling?.textContent).toMatch(/M3.3 API\s*done/);
		expect(document.title).toBe('Add retry · gordon');
		const tabs = screen.getByRole('navigation', { name: 'Task views' });
		expect(within(tabs).getAllByRole('link').map((a) => [a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['/tasks/1', 'page'],
			['/tasks/1/history', null],
			['/tasks/1/cost', null]
		]);
	});

	it('shows the thread: messages with their bodies, events as lines', async () => {
		setup({
			thread: thread({
				entries: [
					entry(1, { body: '<p>wrap the <strong>call</strong></p><script>alert(1)</script>' }),
					entry(2, { source: 'github', kind: 'comment', author: 'pr-challenger', body: 'Blocking: **no test**' }),
					entry(3, { source: 'github', kind: 'pr_event', author: '', detail: 'opened', ref: 'https://github.com/sperano/gordon/pull/72', body: '' })
				]
			})
		});
		await settle();
		const items = threadItems();
		expect(items[0].querySelector('strong')?.textContent).toBe('eric');
		expect(items[0].querySelector('.body')?.textContent).toBe('wrap the call');
		expect(items[0].querySelector('.body p strong')?.textContent).toBe('call');
		expect(items[0].querySelector('script')).toBeNull();
		expect(items[1].querySelector('.body strong')?.textContent).toBe('no test');
		expect(items[2].querySelector('.event')?.textContent).toMatch(/pull request\s*opened/);
	});

	it('hides only the title-only creation ask from the rendered thread', async () => {
		const creationAsk = entry(1, {
			source: 'gordon',
			body: 'Add retry',
			ref: 'creation/title-only',
			key: 'command/task/1/gordon-new-task'
		});
		const later = entry(2, { body: 'Add retry', key: 'command/task/1/web-later' });
		const t = thread({
			entries: [creationAsk, later],
			task: { ...thread().task, title: 'Investigate the red build' }
		});
		setup({ thread: t });
		await settle();
		expect(threadItems().map((item) => item.querySelector('.body')?.textContent)).toEqual(['Add retry']);
		expect(t.entries).toEqual([creationAsk, later]);
	});

	it("hides the creation's Plan from the rendered thread", async () => {
		const creation = entry(1, {
			source: 'gordon',
			kind: 'owner_message',
			detail: 'plan-now',
			body: 'Describe the idea.',
			key: 'command/task/1/gordon-plan-now'
		});
		const later = entry(2, { body: 'Weigh the cost.', key: 'command/task/1/web-later' });
		setup({ thread: thread({ entries: [creation, later] }) });
		await settle();
		expect(threadItems().map((item) => item.querySelector('.body')?.textContent)).toEqual(['Weigh the cost.']);
	});

	it('leaves the subtasks-proposed notice out of the rendered thread', async () => {
		const proposed = entry(1, {
			source: 'gordon',
			kind: 'notice',
			author: 'gordon',
			detail: 'subtasks-proposed',
			body: 'SUBTASKS PROPOSED: AGENT claude PROPOSES 1 SUBTASK THAT WAITS FOR YOUR GO.'
		});
		const later = entry(2, { body: 'Approve it' });
		const t = thread({ entries: [proposed, later] });
		setup({ thread: t });
		await settle();
		expect(threadItems().map((item) => item.querySelector('.body')?.textContent)).toEqual(['Approve it']);
		expect(t.entries).toEqual([proposed, later]);
	});

	it('streams the live run inline in place of its start, and new entries after it', async () => {
		const { last } = setup({ thread: thread({ entries: [entry(1), started(2)], runStreams: [stream('aa')] }) });
		await settle();
		const source = last();
		expect(source.url).toBe('/api/tasks/1/events?after=2%2Caa%3A0');
		const run = screen.getByRole('region', { name: 'Run vik-1001-impl' });
		expect(within(run).getByText('live')).toBeTruthy();
		expect(within(run).getByRole('button', { name: 'Collapse' }).getAttribute('aria-expanded')).toBe('true');
		await act(() => {
			source.emit('run-event', { taskUid: 'aa', pos: '1', event: runMessage(1, 'Reading worker.go') });
			source.emit('entry', entry(3, { body: '<p>and Retry-After?</p>' }));
		});
		expect(within(run).getByText('Reading worker.go')).toBeTruthy();
		const items = threadItems();
		expect(items.map((i) => (i.querySelector('.run') ? 'run' : i.querySelector('.body')?.textContent))).toEqual([
			'message 1',
			'run',
			'and Retry-After?'
		]);
	});

	it('collapses a finished run and reads its events when opened', async () => {
		const { loadEvents } = setup({
			thread: thread({ entries: [started(1)], runStreams: [stream('aa', { ended: 'run_finished', events: 2 })] }),
			pages: [
				{ events: [{ pos: '4', event: JSON.stringify(runMessage(1, 'first')) }], next: '4' },
				{ events: [{ pos: '6', event: JSON.stringify(runMessage(2, 'second')) }], next: null }
			]
		});
		await settle();
		const run = screen.getByRole('region', { name: 'Run vik-1001-impl' });
		expect(within(run).getByText('finished')).toBeTruthy();
		expect(loadEvents).not.toHaveBeenCalled();
		await fireEvent.click(within(run).getByRole('button', { name: 'Expand' }));
		await settle();
		expect(loadEvents.mock.calls).toEqual([
			['aa', 0],
			['aa', 4]
		]);
		expect(within(run).getByText('first')).toBeTruthy();
		expect(within(run).getByText('second')).toBeTruthy();
		await fireEvent.click(within(run).getByRole('button', { name: 'Collapse' }));
		await fireEvent.click(within(run).getByRole('button', { name: 'Expand' }));
		await settle();
		expect(loadEvents).toHaveBeenCalledTimes(2);
	});

	it("says when a finished run's events cannot be read", async () => {
		const { loadEvents } = setup({
			thread: thread({ runStreams: [stream('aa', { ended: 'run_finished', events: 1 })] })
		});
		loadEvents.mockRejectedValueOnce(new Error('database unavailable'));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Expand' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe("Could not read the run's output: database unavailable");
	});

	it('reads what surrounds the thread again after a run event and a status change', async () => {
		const t = thread({ entries: [entry(1)] });
		const side: ThreadSide = { ...sideOf(t), runs: [{ name: 'vik-1001-impl', family: 'task-implement', agent: 'claude-opus', state: 'active', phase: null, restartable: true, generation: 1, createdAt: '2026-12-06T12:00:00Z', updatedAt: '2026-12-06T12:00:00Z' }] };
		const { last, loadSide } = setup({ thread: t, side });
		await settle();
		await act(() => last().emit('entry', entry(2)));
		expect(loadSide).not.toHaveBeenCalled();
		await act(() => last().emit('entry', started(3)));
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(1);
		expect(within(screen.getByRole('complementary')).getByText('vik-1001-impl')).toBeTruthy();
		await act(() => last().emit('task', { ...t.task, updatedAt: 'later' }));
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(1);
		side.task = { ...t.task, status: 'REVIEW' };
		await act(() => last().emit('task', side.task));
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(2);
		expect(document.querySelector('.title .status')?.textContent).toBe('review');
	});

	it('lists the runs, subtasks and siblings on the side', async () => {
		setup({
			thread: thread({
				relations: { parents: [], subtasks: [related('5', 'Child', 'QUEUED')], blockedBy: [], blocking: [], related: [] },
				siblings: [related('6', 'Sibling', 'WAITING_ON_YOU')]
			})
		});
		await settle();
		const side = screen.getByRole('complementary');
		expect(within(side).getByText('No run yet.')).toBeTruthy();
		const subtasks = within(within(side).getByRole('region', { name: 'Subtasks' }));
		expect(subtasks.getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')])).toEqual([
			['Child', '/tasks/5'],
			['Dependency graph', `/tasks/${thread().task.id}/graph`]
		]);
		const siblings = within(side).getByRole('region', { name: 'Siblings' });
		expect(within(siblings).getByRole('listitem').textContent).toMatch(/Sibling\s*waiting on you/);
	});

	it("shows each entry's and run's age, read again from the clock every clockMs", async () => {
		vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
		const run = { name: 'vik-1001-impl', family: 'task-implement', agent: 'claude-opus', state: 'active', phase: null, restartable: true, generation: 1, createdAt: '2026-12-06T11:00:00Z', updatedAt: '2026-12-06T11:00:00Z' };
		const clock = [Date.parse('2026-12-06T12:05:00Z'), Date.parse('2026-12-06T15:00:00Z')];
		const now = vi.fn(() => clock.shift()!);
		const { unmount } = setup({ thread: thread({ entries: [entry(1)], runs: [run] }), now, clockMs: CLOCK_TEST_MS });
		await settle();
		const entryTime = () => screen.getByRole('list', { name: 'Thread' }).querySelector('time')!;
		const runTime = () => screen.getByRole('complementary').querySelector('time')!;
		expect([entryTime().textContent, runTime().textContent]).toEqual(['5m ago', '1h ago']);
		expect([entryTime().getAttribute('title'), runTime().getAttribute('title')]).toEqual(['Dec 6, 2026, 12:00 UTC', 'Dec 6, 2026, 11:00 UTC']);
		await act(() => vi.advanceTimersByTime(CLOCK_TEST_MS));
		expect([entryTime().textContent, runTime().textContent]).toEqual(['3h ago', '4h ago']);
		const reads = now.mock.calls.length;
		unmount();
		await act(() => vi.advanceTimersByTime(CLOCK_TEST_MS));
		expect(now).toHaveBeenCalledTimes(reads);
	});

	it('explains that subtasks are not cancelled, only on a task that has them', async () => {
		const unused = vi.fn();
		const commands = commandsApi(unused);
		setup({
			thread: thread({ task: { ...thread().task, status: 'RUNNING' }, runs: [liveRun], relations: { parents: [], subtasks: [related('5', 'Child', 'QUEUED')], blockedBy: [], blocking: [], related: [] } }),
			commands
		});
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		expect(screen.getByRole('alert').textContent).toBe(
			"Cancel this task's run? Its work so far stays on the branch. Its subtasks are not cancelled with it: cancel a running or queued one from its own page."
		);
		expect(unused).not.toHaveBeenCalled();
	});

	it('warns only of cancelling the run on a task without subtasks', async () => {
		const commands = commandsApi(vi.fn());
		setup({ thread: thread({ task: { ...thread().task, status: 'RUNNING' }, runs: [liveRun] }), commands });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		expect(screen.getByRole('alert').textContent).toBe("Cancel this task's run? Its work so far stays on the branch.");
	});

	it('links no dependency graph from a task without subtasks', async () => {
		setup({ thread: thread() });
		await settle();
		const subtasks = within(screen.getByRole('region', { name: 'Subtasks' }));
		expect(subtasks.getByText('None.')).toBeTruthy();
		expect(subtasks.queryByRole('link')).toBeNull();
	});

	it('says a stream given up on is disconnected and opens another from where the page stands', async () => {
		const { sources, last } = setup({ thread: thread({ entries: [entry(4)] }) });
		await settle();
		vi.useFakeTimers();
		const first = last();
		await act(() => first.emit('entry', entry(5)));
		first.readyState = CLOSED;
		await act(() => first.onerror?.(new Event('error')));
		expect(first.closed).toBe(true);
		expect(screen.getByRole('status').textContent).toMatch('Live updates disconnected: retrying…');
		await act(() => vi.advanceTimersByTime(RETRY_MIN_MS));
		expect(sources).toHaveLength(2);
		expect(last().url).toBe('/api/tasks/1/events?after=5');
		expect(screen.getByRole('status').textContent).toMatch('Live updates disconnected: retrying…');
		await act(() => last().onopen?.(new Event('open')));
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('offers to reconnect a disconnected stream at once, from where the page stands', async () => {
		const { sources, last } = setup({ thread: thread({ entries: [entry(4)] }) });
		await settle();
		const first = last();
		first.readyState = CLOSED;
		await act(() => first.onerror?.(new Event('error')));
		await act(() => first.emit('entry', entry(5)));
		await fireEvent.click(screen.getByRole('button', { name: 'Reconnect now' }));
		expect(sources).toHaveLength(2);
		expect(last().url).toBe('/api/tasks/1/events?after=5');
	});

	it('says reconnecting once the browser has retried for the notice delay', async () => {
		const { last } = setup();
		await settle();
		vi.useFakeTimers();
		await act(() => last().onerror?.(new Event('error')));
		expect(screen.queryByRole('status')).toBeNull();
		await act(() => vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS));
		expect(screen.getByRole('status').textContent).toBe('Live updates interrupted: reconnecting…');
	});

	it('says there is no such task, read or gone', async () => {
		setup({ thread: null });
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('No such task');
	});

	it('says the task disappeared when the stream says gone', async () => {
		const { last } = setup();
		await settle();
		await act(() => last().emit('gone', { error: 'no such task' }));
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('No such task');
		expect(last().closed).toBe(true);
	});

	it('says the task disappeared when its refused stream answers 404', async () => {
		const { sources, last } = setup({ probe: 404 });
		await settle();
		const first = last();
		first.readyState = CLOSED;
		await act(() => first.onerror?.(new Event('error')));
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('No such task');
		expect(sources).toHaveLength(1);
	});

	it('says live updates stopped, and reconnects on demand, when its refused stream answers 401', async () => {
		const { sources, last } = setup({ probe: UNAUTHORIZED });
		await settle();
		const first = last();
		first.readyState = CLOSED;
		await act(() => first.onerror?.(new Event('error')));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('Live updates stopped. Reconnect');
		expect(screen.queryByRole('heading', { name: 'No such task' })).toBeNull();
		expect(sources).toHaveLength(1);
		await fireEvent.click(screen.getByRole('button', { name: 'Reconnect' }));
		expect(sources).toHaveLength(2);
	});

	it('says why the task could not be read', async () => {
		setup({ thread: new Error('database unavailable') });
		expect(screen.getByText('Reading the task…')).toBeTruthy();
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the task: database unavailable');
	});

	it('says the transcript is longer than the page reads', async () => {
		setup({ thread: thread({ truncated: true }) });
		await settle();
		expect(screen.getByRole('note').textContent).toBe(
			'The transcript is longer than this page reads: its oldest entries are shown.'
		);
	});

	it('collapses a run that ends, and reads the events the stream did not bring on Expand', async () => {
		const { last, loadEvents } = setup({
			thread: thread({ runStreams: [stream('aa')] }),
			pages: [{ events: [{ pos: '2', event: JSON.stringify(runMessage(2, 'last words')) }], next: null }]
		});
		await settle();
		await act(() => last().emit('run-event', { taskUid: 'aa', pos: '1', event: runMessage(1, 'working') }));
		expect(loadEvents).not.toHaveBeenCalled();
		await act(() => last().emit('run', stream('aa', { ended: 'run_deleted', events: 2 })));
		await settle();
		const run = screen.getByRole('region', { name: 'Run vik-1001-impl' });
		expect(within(run).getByText('Task deleted')).toBeTruthy();
		expect(within(run).queryByText('working')).toBeNull();
		expect(loadEvents).not.toHaveBeenCalled();
		await fireEvent.click(within(run).getByRole('button', { name: 'Expand' }));
		await settle();
		expect(within(run).getByRole('button', { name: 'Collapse' })).toBeTruthy();
		expect(loadEvents.mock.calls).toEqual([['aa', 1]]);
		expect(within(run).getByText('last words')).toBeTruthy();
	});

	it('stops reading a run at an empty page', async () => {
		const { loadEvents } = setup({
			thread: thread({ runStreams: [stream('aa', { ended: 'stream_closed', events: 5 })] }),
			pages: [{ events: [], next: '9' }]
		});
		await settle();
		expect(screen.getByText('stream closed')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Expand' }));
		await settle();
		expect(loadEvents).toHaveBeenCalledTimes(1);
	});

	it('says why what surrounds the thread could not be read again, or that the task is gone', async () => {
		const { last, loadSide } = setup();
		await settle();
		loadSide.mockRejectedValueOnce(new Error('database unavailable'));
		await act(() => last().emit('entry', started(2)));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the task: database unavailable');
		loadSide.mockResolvedValueOnce(null);
		await act(() => last().emit('entry', started(3)));
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('No such task');
	});

	it('reads what surrounds the thread once more when asked during a read', async () => {
		const { last, loadSide } = setup();
		await settle();
		let release!: () => void;
		const t = thread();
		loadSide.mockImplementationOnce(() => new Promise((r) => (release = () => r(sideOf(t)))));
		await act(() => {
			last().emit('entry', started(2));
			last().emit('entry', started(3));
			last().emit('entry', started(4));
		});
		expect(loadSide).toHaveBeenCalledTimes(1);
		await act(() => release());
		await settle();
		expect(loadSide).toHaveBeenCalledTimes(2);
	});
});


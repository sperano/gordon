import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { afterEach, expect, it, vi } from 'vitest';
import PodsPage from './PodsPage.svelte';
import type { Pods } from './pods';
import { pod, podsOf } from './pods.fixture';
import { IMAGE_PULLER, TRIAGE_WATCHER } from './podsfilter';

const MIB = 1024 ** 2;
/** An hour after the fixture's pods started. */
const NOW = Date.parse('2026-12-12T11:01:00Z');

function loader(...answers: (Pods | Error)[]) {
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

function rows(table: HTMLElement): string[][] {
	return [...table.querySelectorAll('tr')].map((r) =>
		[...r.querySelectorAll('th, td')].map((c) => c.textContent?.replace(/\s+/g, ' ').trim() ?? '')
	);
}

/** The stats, by their term. */
function stats(): Record<string, string> {
	const out: Record<string, string> = {};
	for (const div of document.querySelectorAll('.stats > div')) {
		out[div.querySelector('dt')!.textContent!] = div.querySelector('dd')!.textContent!.replace(/\s+/g, ' ').trim();
	}
	return out;
}

afterEach(() => {
	vi.useRealTimers();
	localStorage.clear();
	document.title = '';
});

const run = pod();
const session = pod({
	name: 'session-example-0',
	kind: 'SESSION',
	description: 'example ask chat bot with claude-opus',
	detail: null,
	taskId: null,
	node: 'node-b',
	restarts: 1,
	requests: { cpuMillis: 500, memoryBytes: 256 * MIB },
	limits: { cpuMillis: 0, memoryBytes: 0 },
	usage: { cpuMillis: 20, memoryBytes: 1024 * MIB }
});

it('lists the pods with their stats, nodes and agents, linking a run to its task titled on hover', async () => {
	render(PodsPage, { now: () => NOW, load: loader(podsOf([run, session])) });
	await settle();
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('2 pods in agents');
	expect(stats()).toEqual({
		Running: '2',
		Pending: '0',
		'CPU in use': '1.52 cores · 61% of 2.50 cores requested',
		'Memory in use': '1.5 GiB · pods with a limit at 6% of 8.0 GiB',
		'Memory requested': '2.3 GiB',
		Restarts: '1',
		Busiest: 'grdn-7-example-impl-opus-abcde at 1.50 cores',
		Hungriest: 'session-example-0 at 1.0 GiB',
		Oldest: 'grdn-7-example-impl-opus-abcde, started 1h ago'
	});
	expect([...document.querySelectorAll('.chips li')].map((li) => li.textContent)).toEqual(['claude-opus 1']);
	const [nodes, list] = screen.getAllByRole('table');
	expect(rows(nodes)).toEqual([
		['Node', 'Pods ▼', 'CPU', 'Memory'],
		['node-a', '1', '1.50 cores', '512 MiB'],
		['node-b', '1', '20m', '1.0 GiB']
	]);
	expect(rows(list)).toEqual([
		['Name ▲', 'Description', 'Phase', 'Node', 'Age', 'CPU', 'Memory', 'Ready', 'Restarts'],
		[
			'grdn-7-example-impl-opus-abcde',
			'implementation of example task 7 with claude-opus',
			'Running',
			'node-a',
			'1h ago',
			'1.50 cores req 2.00 cores',
			'512 MiB limit 8.0 GiB',
			'2/2',
			'0'
		],
		[
			'session-example-0',
			'example ask chat bot with claude-opus',
			'Running',
			'node-b',
			'1h ago',
			'20m req 500m',
			'1.0 GiB',
			'2/2',
			'1'
		]
	]);
	const link = within(list).getByRole('link', {
		name: 'implementation of example task 7 with claude-opus'
	});
	expect(link.getAttribute('href')).toBe('/tasks/7');
	expect(link.getAttribute('title')).toBe('implementation of example task "Fix the login" with claude-opus');
	expect(within(list).queryAllByRole('link')).toHaveLength(1);
	expect(screen.queryByRole('note')).toBeNull();
	// A pod's name is set like the other cells: no code font, and the class that drops the bold (next test).
	const names = within(list).getAllByRole('rowheader');
	expect(names.map((n) => n.textContent)).toEqual(['grdn-7-example-impl-opus-abcde', 'session-example-0']);
	expect(names.map((n) => n.className.split(/\s+/).includes('name'))).toEqual([true, true]);
	expect(list.querySelector('code')).toBeNull();
	expect(document.title).toBe('pods · gordon');
});

// jsdom does not apply a component's scoped styles, so the rule is read from the source.
it('sets the name class at normal weight, dropping the row header bold', () => {
	const page = readFileSync('src/lib/PodsPage.svelte', 'utf8');
	expect(page).toMatch(/\n\t\.name \{\n\t\tfont-weight: normal;\n\t\}/);
});

it('gives a run link no hover text when its task title is not known', async () => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([pod({ detail: null })]))
	});
	await settle();
	const link = screen.getByRole('link', {
		name: 'implementation of example task 7 with claude-opus'
	});
	expect(link.hasAttribute('title')).toBe(false);
});

it('says when metrics-server did not answer, and shows no usage', async () => {
	const p = pod({ usage: null });
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([p], { metrics: false }))
	});
	await settle();
	expect(screen.getByRole('note').textContent).toBe('metrics-server did not answer: no usage is shown.');
	expect(stats()['CPU in use']).toBe('–');
	expect(stats()['Memory in use']).toBe('–');
	expect(stats().Busiest).toBeUndefined();
	const [nodes, list] = screen.getAllByRole('table');
	expect(rows(nodes)[1]).toEqual(['node-a', '1', '–', '–']);
	expect(rows(list)[1].slice(5, 7)).toEqual(['– req 2.00 cores', '– limit 8.0 GiB']);
});

it('reads usage shares over the pods with a reading, and says an unstarted oldest pod was created', async () => {
	const limited = pod({ name: 'limited', startedAt: '2026-12-12T10:30:00Z' });
	const unread = pod({
		name: 'unread',
		phase: 'Pending',
		createdAt: '2026-12-12T10:00:00Z',
		startedAt: null,
		usage: null
	});
	render(PodsPage, { now: () => NOW, load: loader(podsOf([limited, unread])) });
	await settle();
	expect(stats()).toMatchObject({
		'CPU in use': '1.50 cores · 75% of 2.00 cores requested',
		'Memory in use': '512 MiB · 6% of 8.0 GiB limit',
		Oldest: 'unread, created 1h ago'
	});
});

it('says when the list is truncated', async () => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([run], { truncated: true }))
	});
	await settle();
	expect(screen.getByRole('note').textContent).toBe(
		'The namespace holds more pods than one read lists: the figures are a lower bound.'
	);
});

it("names an unscheduled pod's node and shows usage without requests alone", async () => {
	const p = pod({
		node: '',
		phase: 'Pending',
		requests: { cpuMillis: 0, memoryBytes: 0 },
		limits: { cpuMillis: 0, memoryBytes: 0 }
	});
	render(PodsPage, { now: () => NOW, load: loader(podsOf([p])) });
	await settle();
	expect(stats()['CPU in use']).toBe('1.50 cores');
	expect(stats()['Memory in use']).toBe('512 MiB');
	expect(rows(screen.getAllByRole('table')[0])[1][0]).toBe('unscheduled');
});

it('says when no pod runs', async () => {
	render(PodsPage, { now: () => NOW, load: loader(podsOf([])) });
	await settle();
	expect(screen.getByText('No pod is running.')).toBeTruthy();
	expect(screen.queryByRole('table')).toBeNull();
});

it.each<[Pods['status'], string]>([
	['OFF', 'The pods page is off: the deployment names no namespace.'],
	['DOWN', 'The pods are unavailable: Kubernetes or the database did not answer.']
])('says the pods are %s', async (status, text) => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([], { status, namespace: '' }))
	});
	await settle();
	expect(screen.getByText(text)).toBeTruthy();
	expect(screen.queryByRole('table')).toBeNull();
});

it('reads again every refreshMs and keeps the last answer under a failed read', async () => {
	vi.useFakeTimers();
	const load = loader(podsOf([run]), new Error('Gordon is unreachable'), podsOf([run, session]));
	render(PodsPage, { now: () => NOW, load, refreshMs: 1000 });
	await vi.advanceTimersByTimeAsync(0);
	expect(screen.queryByRole('alert')).toBeNull();
	await vi.advanceTimersByTimeAsync(1000);
	expect(load).toHaveBeenCalledTimes(2);
	expect(screen.getByRole('alert').textContent).toBe('Could not read the pods: Gordon is unreachable');
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('1 pod in agents');
	await vi.advanceTimersByTimeAsync(1000);
	expect(load).toHaveBeenCalledTimes(3);
	expect(screen.queryByRole('alert')).toBeNull();
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('2 pods in agents');
});

it('says it is reading before the first answer', () => {
	render(PodsPage, {
		now: () => NOW,
		load: vi.fn(() => new Promise<Pods>(() => {}))
	});
	expect(screen.getByText('Reading the pods…')).toBeTruthy();
});

const puller = pod({
	name: 'kelos-agent-image-puller-abcde',
	kind: 'OTHER',
	description: IMAGE_PULLER.app,
	taskId: null,
	agent: null,
	node: 'node-c',
	restarts: 3
});

/** The names in the pods table. */
function listed(): string[] {
	return rows(screen.getAllByRole('table').at(-1)!)
		.slice(1)
		.map((r) => r[0]);
}

it('hides the image puller until shown, and keeps the choice', async () => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([run, puller])),
		store: localStorage
	});
	await settle();
	const box = screen.getByRole('checkbox', {
		name: 'Show the image pullers'
	}) as HTMLInputElement;
	expect(box.checked).toBe(false);
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('1 pod in agents');
	expect(stats().Restarts).toBe('0');
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde']);
	expect(rows(screen.getAllByRole('table')[0]).map((r) => r[0])).toEqual(['Node', 'node-a']);
	await fireEvent.click(box);
	expect(localStorage.getItem(IMAGE_PULLER.storageKey)).toBe('true');
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('2 pods in agents');
	expect(stats().Restarts).toBe('3');
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde', 'kelos-agent-image-puller-abcde']);
	await fireEvent.click(box);
	expect(localStorage.getItem(IMAGE_PULLER.storageKey)).toBe('false');
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde']);
});

it('hides the amd64 image puller with the other image pullers', async () => {
	const amd64 = pod({
		name: 'kelos-agent-image-puller-amd64-fghij',
		kind: 'OTHER',
		description: 'kelos-agent-image-puller-amd64',
		taskId: null,
		agent: null,
		node: 'node-d'
	});
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([run, puller, amd64])),
		store: localStorage
	});
	await settle();
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde']);
	await fireEvent.click(screen.getByRole('checkbox', { name: 'Show the image pullers' }));
	expect(listed()).toEqual([
		'grdn-7-example-impl-opus-abcde',
		'kelos-agent-image-puller-abcde',
		'kelos-agent-image-puller-amd64-fghij'
	]);
});

it('shows the image puller when the owner chose it before', async () => {
	localStorage.setItem(IMAGE_PULLER.storageKey, 'true');
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([puller])),
		store: localStorage
	});
	await settle();
	expect(
		(
			screen.getByRole('checkbox', {
				name: 'Show the image pullers'
			}) as HTMLInputElement
		).checked
	).toBe(true);
	expect(listed()).toEqual(['kelos-agent-image-puller-abcde']);
});

it('says no pod runs when only the hidden image puller does', async () => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([puller])),
		store: localStorage
	});
	await settle();
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('0 pods in agents');
	expect(screen.getByText('No pod is running.')).toBeTruthy();
});

const watcher = pod({
	name: 'cluster-triage-watcher-6d4f-abcde',
	kind: 'OTHER',
	description: TRIAGE_WATCHER.app,
	taskId: null,
	agent: null
});

it('hides the cluster triage watcher until shown, apart from the image puller, and keeps the choice', async () => {
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([run, puller, watcher])),
		store: localStorage
	});
	await settle();
	const box = screen.getByRole('checkbox', {
		name: 'Show the cluster triage watcher'
	}) as HTMLInputElement;
	expect(box.checked).toBe(false);
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde']);
	await fireEvent.click(box);
	expect(localStorage.getItem(TRIAGE_WATCHER.storageKey)).toBe('true');
	expect(localStorage.getItem(IMAGE_PULLER.storageKey)).toBeNull();
	expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('2 pods in agents');
	expect(listed()).toEqual(['cluster-triage-watcher-6d4f-abcde', 'grdn-7-example-impl-opus-abcde']);
	await fireEvent.click(box);
	expect(localStorage.getItem(TRIAGE_WATCHER.storageKey)).toBe('false');
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde']);
});

it('shows the cluster triage watcher when the owner chose it before', async () => {
	localStorage.setItem(TRIAGE_WATCHER.storageKey, 'true');
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([puller, watcher])),
		store: localStorage
	});
	await settle();
	expect(
		(
			screen.getByRole('checkbox', {
				name: 'Show the cluster triage watcher'
			}) as HTMLInputElement
		).checked
	).toBe(true);
	expect(
		(
			screen.getByRole('checkbox', {
				name: 'Show the image pullers'
			}) as HTMLInputElement
		).checked
	).toBe(false);
	expect(listed()).toEqual(['cluster-triage-watcher-6d4f-abcde']);
});

it('keeps the image puller shown while the cluster triage watcher is toggled', async () => {
	localStorage.setItem(IMAGE_PULLER.storageKey, 'true');
	render(PodsPage, {
		now: () => NOW,
		load: loader(podsOf([run, puller, watcher])),
		store: localStorage
	});
	await settle();
	const box = screen.getByRole('checkbox', {
		name: 'Show the cluster triage watcher'
	}) as HTMLInputElement;
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde', 'kelos-agent-image-puller-abcde']);
	await fireEvent.click(box);
	expect(localStorage.getItem(IMAGE_PULLER.storageKey)).toBe('true');
	expect(listed()).toEqual([
		'cluster-triage-watcher-6d4f-abcde',
		'grdn-7-example-impl-opus-abcde',
		'kelos-agent-image-puller-abcde'
	]);
	await fireEvent.click(box);
	expect(localStorage.getItem(IMAGE_PULLER.storageKey)).toBe('true');
	expect(listed()).toEqual(['grdn-7-example-impl-opus-abcde', 'kelos-agent-image-puller-abcde']);
});

/** The pods table (the last one). */
function podsTable(): HTMLElement {
	return screen.getAllByRole('table').at(-1)!;
}

/** The pods table's names, in row order. */
function podNames(): string[] {
	return within(podsTable())
		.getAllByRole('rowheader')
		.map((n) => n.textContent!);
}

it('sorts the pods by a clicked header, reversing on a second click, and keeps the sort', async () => {
	render(PodsPage, { now: () => NOW, load: loader(podsOf([run, session])) });
	await settle();
	expect(podNames()).toEqual(['grdn-7-example-impl-opus-abcde', 'session-example-0']);
	expect(screen.getByRole('columnheader', { name: 'Name' }).getAttribute('aria-sort')).toBe('ascending');

	await fireEvent.click(screen.getByRole('button', { name: 'Restarts' }));
	expect(podNames()).toEqual(['session-example-0', 'grdn-7-example-impl-opus-abcde']);
	expect(screen.getByRole('columnheader', { name: 'Restarts' }).getAttribute('aria-sort')).toBe('descending');
	expect(screen.getByRole('columnheader', { name: 'Name' }).getAttribute('aria-sort')).toBeNull();
	expect(screen.getByRole('columnheader', { name: 'Restarts' }).textContent!.trim()).toBe('Restarts ▼');
	expect(localStorage.getItem('gordon.pods.sort')).toBe('{"column":"restarts","direction":"desc"}');

	await fireEvent.click(screen.getByRole('button', { name: 'Restarts' }));
	expect(podNames()).toEqual(['grdn-7-example-impl-opus-abcde', 'session-example-0']);
	expect(screen.getByRole('columnheader', { name: 'Restarts' }).getAttribute('aria-sort')).toBe('ascending');
	expect(localStorage.getItem('gordon.pods.sort')).toBe('{"column":"restarts","direction":"asc"}');
});

it('sorts by the sort the owner chose before', async () => {
	localStorage.setItem('gordon.pods.sort', '{"column":"cpu","direction":"asc"}');
	render(PodsPage, { now: () => NOW, load: loader(podsOf([run, session])) });
	await settle();
	expect(podNames()).toEqual(['session-example-0', 'grdn-7-example-impl-opus-abcde']);
	expect(within(podsTable()).getByRole('columnheader', { name: 'CPU' }).getAttribute('aria-sort')).toBe('ascending');
});

it('keeps the sort across a refresh', async () => {
	vi.useFakeTimers();
	const late = pod({ name: 'a-late', restarts: 5 });
	const load = loader(podsOf([run, session]), podsOf([run, session, late]));
	render(PodsPage, { now: () => NOW, load, refreshMs: 1000 });
	await act(() => vi.advanceTimersByTimeAsync(0));
	await fireEvent.click(screen.getByRole('button', { name: 'Restarts' }));
	await act(() => vi.advanceTimersByTimeAsync(1000));
	expect(podNames()).toEqual(['a-late', 'session-example-0', 'grdn-7-example-impl-opus-abcde']);
});

it('sets the header buttons like the plain headers', () => {
	const source = readFileSync('src/lib/SortButton.svelte', 'utf8');
	expect(source).toMatch(/button \{[^}]*background: none;[^}]*border: none;[^}]*cursor: pointer;/);
});

/** The nodes table (the first one). */
function nodesTable(): HTMLElement {
	return screen.getAllByRole('table')[0];
}

/** The nodes table's names, in row order. */
function nodeNames(): string[] {
	return within(nodesTable())
		.getAllByRole('rowheader')
		.map((n) => n.textContent!);
}

/** Two pods on node-b, one on node-a, one unscheduled; node-a uses the most CPU. */
const spread = [
	run,
	session,
	pod({
		name: 'session-example-1',
		node: 'node-b',
		usage: { cpuMillis: 10, memoryBytes: MIB }
	}),
	pod({ name: 'pending-0', node: '', phase: 'Pending', usage: null })
];

function nodeHeader(name: string): HTMLElement {
	return within(nodesTable()).getByRole('columnheader', { name });
}

it('sorts the nodes by a clicked header, reversing on a second click, and keeps the sort apart from the pods', async () => {
	render(PodsPage, { now: () => NOW, load: loader(podsOf(spread)) });
	await settle();
	// The most pods first, ties by the name shown.
	expect(nodeNames()).toEqual(['node-b', 'node-a', 'unscheduled']);
	expect(nodeHeader('Pods').getAttribute('aria-sort')).toBe('descending');

	await fireEvent.click(within(nodesTable()).getByRole('button', { name: 'CPU' }));
	expect(nodeNames()).toEqual(['node-a', 'node-b', 'unscheduled']);
	expect(nodeHeader('CPU').getAttribute('aria-sort')).toBe('descending');
	expect(nodeHeader('CPU').textContent!.trim()).toBe('CPU ▼');
	expect(nodeHeader('Pods').getAttribute('aria-sort')).toBeNull();
	expect(localStorage.getItem('gordon.pods.nodeSort')).toBe('{"column":"cpu","direction":"desc"}');
	// The pods keep their own sort.
	expect(localStorage.getItem('gordon.pods.sort')).toBeNull();
	expect(within(podsTable()).getByRole('columnheader', { name: 'Name' }).getAttribute('aria-sort')).toBe('ascending');
	expect(within(podsTable()).getByRole('columnheader', { name: 'CPU' }).getAttribute('aria-sort')).toBeNull();

	await fireEvent.click(within(nodesTable()).getByRole('button', { name: 'Node' }));
	expect(nodeNames()).toEqual(['node-a', 'node-b', 'unscheduled']);
	expect(nodeHeader('Node').getAttribute('aria-sort')).toBe('ascending');
	await fireEvent.click(within(nodesTable()).getByRole('button', { name: 'Node' }));
	expect(nodeNames()).toEqual(['unscheduled', 'node-b', 'node-a']);
	expect(localStorage.getItem('gordon.pods.nodeSort')).toBe('{"column":"node","direction":"desc"}');
});

it('sorts the nodes by the sort the owner chose before', async () => {
	localStorage.setItem('gordon.pods.nodeSort', '{"column":"memory","direction":"asc"}');
	render(PodsPage, { now: () => NOW, load: loader(podsOf(spread)) });
	await settle();
	// Unscheduled uses nothing, node-a 512 MiB, node-b 1 GiB and 1 MiB.
	expect(nodeNames()).toEqual(['unscheduled', 'node-a', 'node-b']);
	expect(nodeHeader('Memory').getAttribute('aria-sort')).toBe('ascending');
});

it('keeps the nodes sort across a refresh', async () => {
	vi.useFakeTimers();
	const late = pod({
		name: 'a-late',
		node: 'node-c',
		usage: { cpuMillis: 9000, memoryBytes: MIB }
	});
	const load = loader(podsOf(spread), podsOf([...spread, late]));
	render(PodsPage, { now: () => NOW, load, refreshMs: 1000 });
	await act(() => vi.advanceTimersByTimeAsync(0));
	await fireEvent.click(within(nodesTable()).getByRole('button', { name: 'CPU' }));
	await act(() => vi.advanceTimersByTimeAsync(1000));
	expect(nodeNames()).toEqual(['node-c', 'node-a', 'node-b', 'unscheduled']);
});

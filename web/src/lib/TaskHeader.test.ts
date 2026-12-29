import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import TaskHeader from './TaskHeader.svelte';
import { related, thread } from './thread.fixture';

describe('TaskHeader', () => {
	it('shows the flags and the default agent, and no relations when there are none', () => {
		const t = thread();
		const task = { ...t.task, agent: null, effort: null, local: true, manualSteps: true, fixSuggestions: true, status: 'WAITING_ON_YOU' as const, mode: 'AWS_APPLY' as const };
		const { container } = render(TaskHeader, { task, relations: t.relations, pullRequests: [] });
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.textContent)).toEqual([
			'aws-apply',
			'default agent',
			'default cores',
			'memory default',
			'local',
			'manual steps',
			'fix suggestions',
			'ball: you',
			expect.stringMatching(/^\s*created .* ago\s+· updated .* ago\s*$/)
		]);
		expect(container.querySelector('.title .status')?.textContent).toBe('waiting on you');
		expect(container.querySelector('.title .status')?.className).toContain('large');
		expect(container.querySelector('.title .status svg')?.getAttribute('aria-hidden')).toBe('true');
		expect([...container.querySelectorAll('.title > *')].map((c) => c.tagName)).toEqual(['SPAN', 'H2']);
		expect(container.querySelector('dl')).toBeNull();
		expect(screen.queryAllByRole('link')).toEqual([]);
	});

	it('names what filed a task after its flags, and nothing for none', () => {
		const t = thread();
		const triaged = render(TaskHeader, {
			task: { ...t.task, manualSteps: true, origin: 'CLUSTER_TRIAGE' as const },
			relations: t.relations,
			pullRequests: []
		});
		const chips = [...triaged.container.querySelectorAll('.fields > *')];
		expect(chips.map((c) => c.textContent).slice(5, 7)).toEqual(['manual steps', 'cluster triage']);
		expect(chips[6].getAttribute('title')).toBe('Filed by the cluster triage agent');
		expect(chips[6].className).toBe('chip info');
		triaged.unmount();
		const plain = render(TaskHeader, { task: { ...t.task, origin: null }, relations: t.relations, pullRequests: [] });
		expect(plain.queryByText('cluster triage')).toBeNull();
	});

	it('shows the task\'s cores and memory choices by their values, next to its agent and effort', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: 'cores:8', memory: 'memory:16' },
			relations: t.relations,
			pullRequests: [],
			coreChoices: [
				{ name: 'cores:2', cores: 2, default: true },
				{ name: 'cores:8', cores: 8, default: false }
			],
			memoryChoices: [
				{ name: 'memory:8', memory: '8Gi', default: true },
				{ name: 'memory:16', memory: '16Gi', default: false }
			]
		});
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.textContent).slice(1, 5)).toEqual([
			'claude-opus',
			'effort high',
			'8 cores',
			'memory 16Gi'
		]);
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.getAttribute('title')).slice(3, 5)).toEqual([
			'The cores its runs request',
			'The memory limit of its runs'
		]);
	});

	it('shows the configured default\'s value for a task without a choice', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: null, memory: null },
			relations: t.relations,
			pullRequests: [],
			coreChoices: [
				{ name: 'cores-1', cores: 1, default: true },
				{ name: 'cores-8', cores: 8, default: false }
			],
			memoryChoices: [{ name: 'memory-16', memory: '16Gi', default: true }]
		});
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.textContent).slice(3, 5)).toEqual([
			'1 core',
			'memory 16Gi'
		]);
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.getAttribute('title')).slice(3, 5)).toEqual([
			'The cores its runs request: without a choice, the default',
			'The memory limit of its runs: without a choice, the default'
		]);
	});

	it('shows by name, marked, a choice the configuration no longer lists', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: 'cores:64', memory: 'memory:1Ti' },
			relations: t.relations,
			pullRequests: [],
			coreChoices: [{ name: 'cores:2', cores: 2, default: true }],
			memoryChoices: [{ name: 'memory:8', memory: '8Gi', default: true }]
		});
		const chips = [...container.querySelectorAll('.fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores:64', 'memory memory:1Ti']);
		expect(chips.map((c) => c.getAttribute('title'))).toEqual([
			'A cores choice no longer configured: its runs are refused until it is changed',
			'A memory choice no longer configured: its runs are refused until it is changed'
		]);
	});

	it('leaves the project out because the shell masthead shows it', () => {
		const t = thread();
		render(TaskHeader, { task: { ...t.task, project: 'my proj' }, relations: t.relations, pullRequests: [] });
		expect(screen.queryByText('my proj')).toBeNull();
	});

	it('says an archived task is read-only, and says nothing of a live one', () => {
		const t = thread();
		const archived = render(TaskHeader, { task: { ...t.task, archived: true }, relations: t.relations, pullRequests: [] });
		expect(archived.getByRole('note').textContent).toBe("Archived: read-only. No command can be sent to this task but a go or no-go on its agent's subtasks.");
		archived.unmount();
		const live = render(TaskHeader, { task: t.task, relations: t.relations, pullRequests: [] });
		expect(live.queryByRole('note')).toBeNull();
	});

	it('says a deleted task is off the board, the list and the inbox', () => {
		const t = thread();
		render(TaskHeader, { task: { ...t.task, deleted: true }, relations: t.relations, pullRequests: [] });
		expect(screen.getByRole('note').textContent).toBe('Deleted: left out of the board, the list and the inbox.');
	});

	it('shows the snooze in force, and its control only with an API on an open task', () => {
		const t = thread();
		const api = { snooze: async () => ({ id: '1' }), unsnooze: async () => ({ id: '1' }) };
		const task = { ...t.task, snoozedUntilUnblocked: true };
		const shown = render(TaskHeader, { task, relations: t.relations, pullRequests: [] });
		expect(shown.container.querySelector('.fields')?.textContent).toContain('snoozed until unblocked');
		expect(shown.queryByRole('group', { name: 'Snooze' })).toBeNull();
		shown.unmount();
		const open = render(TaskHeader, { task, relations: t.relations, pullRequests: [], snooze: api });
		expect(open.getByRole('group', { name: 'Snooze' })).toBeTruthy();
		open.unmount();
		const done = render(TaskHeader, { task: { ...task, status: 'DONE' as const }, relations: t.relations, pullRequests: [], snooze: api });
		expect(done.queryByRole('group', { name: 'Snooze' })).toBeNull();
	});

	it('shows the priority in force next to the mode, and none when the read did not select it', () => {
		const t = thread();
		const shown = render(TaskHeader, { task: { ...t.task, priority: 'URGENT' as const }, relations: t.relations, pullRequests: [] });
		const chip = shown.container.querySelectorAll('.fields > *')[1];
		expect(chip.textContent).toBe('priority urgent');
		expect(chip.classList.contains('danger')).toBe(true);
		shown.unmount();
		const none = render(TaskHeader, { task: { ...t.task, priority: undefined }, relations: t.relations, pullRequests: [] });
		expect(none.container.querySelector('.fields')?.textContent).not.toContain('priority');
	});

	it('offers the priority control only with an API on a task that is not archived', () => {
		const t = thread();
		const api = { set: async () => ({ id: '1', priority: 'NORMAL' as const }) };
		const shown = render(TaskHeader, { task: t.task, relations: t.relations, pullRequests: [] });
		expect(shown.queryByRole('group', { name: 'Priority' })).toBeNull();
		shown.unmount();
		const done = render(TaskHeader, { task: { ...t.task, status: 'DONE' as const }, relations: t.relations, pullRequests: [], priority: api });
		expect(done.getByRole('group', { name: 'Priority' })).toBeTruthy();
		done.unmount();
		const archived = render(TaskHeader, { task: { ...t.task, archived: true }, relations: t.relations, pullRequests: [], priority: api });
		expect(archived.queryByRole('group', { name: 'Priority' })).toBeNull();
	});

	it("shows the task's tags, editable only with an API on a task that is not archived", () => {
		const t = thread();
		const task = { ...t.task, tags: [{ name: 'web', color: '#000001' }] };
		const api = { list: async () => [], set: async () => ({ id: '1', tags: [] }), update: vi.fn(), remove: vi.fn() };
		const shown = render(TaskHeader, { task, relations: t.relations, pullRequests: [] });
		expect(shown.getByTitle('Tag web').textContent).toBe('web');
		expect(shown.queryByRole('group', { name: 'Tags' })).toBeNull();
		shown.unmount();
		const editable = render(TaskHeader, { task, relations: t.relations, pullRequests: [], tags: api });
		expect(editable.getAllByTitle('Tag web')).toHaveLength(1);
		expect(editable.getByRole('group', { name: 'Tags' })).toBeTruthy();
		editable.unmount();
		const archived = render(TaskHeader, { task: { ...task, archived: true }, relations: t.relations, pullRequests: [], tags: api });
		expect(archived.getByTitle('Tag web').textContent).toBe('web');
		expect(archived.queryByRole('group', { name: 'Tags' })).toBeNull();
	});

	it('links each build of its merges on the builds page, with its state', () => {
		const t = thread();
		const builds = [
			{ id: 'push-0123456789ab-a1b2c3', image: 'gordon', environment: 'hollingsworth', state: 'running', result: null },
			{ id: 'push-0123456789ab-d4e5f6', image: 'gordon-web', environment: 'hollingsworth', state: 'failed', result: null },
			{ id: 'reconcile-0123456789ab-a1b2c3', image: 'puckdb', environment: 'hollingsworth', state: 'succeeded', result: '{"status":"already-pinned"}' }
		];
		render(TaskHeader, { task: t.task, relations: t.relations, pullRequests: [], builds });
		const links = screen.getAllByRole('link').filter((l) => l.textContent?.startsWith('build '));
		expect(links.map((l) => [l.textContent, l.getAttribute('href'), l.className.split(' ').filter((c) => c !== 'chip' && !c.startsWith('svelte-'))])).toEqual([
			['build gordon · running', '/builds#build-push-0123456789ab-a1b2c3', ['running']],
			['build gordon-web · failed', '/builds#build-push-0123456789ab-d4e5f6', ['danger']],
			['build puckdb · already-pinned', '/builds#build-reconcile-0123456789ab-a1b2c3', ['success']]
		]);
		expect(links[0].getAttribute('title')).toBe('Image build push-0123456789ab-a1b2c3 (hollingsworth) on the builds page');
	});
});

describe('TaskHeader ops mode', () => {
	it('names an ops task\'s target beside its mode', () => {
		const t = thread();
		const task = { ...t.task, mode: 'OPS' as const, opsTarget: 'ANSIBLE' as const };
		const { container } = render(TaskHeader, { task, relations: t.relations, pullRequests: [] });
		expect(container.querySelector('.fields > .chip.info')?.textContent).toBe('ops · ansible');
	});

	it('shows when the task was created and last updated, as ages with their times on hover', () => {
		const t = thread();
		const task = { ...t.task, createdAt: '2026-12-03T12:00:00Z', updatedAt: '2026-12-06T09:30:00Z' };
		const now = Date.parse('2026-12-06T12:00:00Z');
		const { container } = render(TaskHeader, { task, relations: t.relations, pullRequests: [], now });
		expect(container.querySelector('.fields > .dates:last-child')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('created 3d ago · updated 2h ago');
		const times = [...container.querySelectorAll('.dates time')];
		expect(times.map((e) => e.getAttribute('datetime'))).toEqual(['2026-12-03T12:00:00Z', '2026-12-06T09:30:00Z']);
		expect(times.map((e) => e.getAttribute('title'))).toEqual(['Dec 3, 2026, 12:00 UTC', 'Dec 6, 2026, 09:30 UTC']);
	});
});

describe('TaskHeader edit row', () => {
	it('puts the tag, priority, snooze and relate controls in one row, with the relation list under it', () => {
		const t = thread();
		const task = { ...t.task, status: 'WAITING_ON_YOU' as const };
		const relations = { ...t.relations, related: [related('6', 'Cousin task')] };
		const { container } = render(TaskHeader, {
			task,
			relations,
			pullRequests: [],
			tags: { list: async () => [], set: async () => ({ id: '1', tags: [] }), update: vi.fn(), remove: vi.fn() },
			priority: { set: async () => ({ id: '1', priority: 'NORMAL' as const }) },
			snooze: { snooze: async () => ({ id: '1' }), unsnooze: async () => ({ id: '1' }) },
			edits: { changes: [], search: async () => [], onset: vi.fn(), onretry: vi.fn(), ondismiss: vi.fn() }
		});
		const row = container.querySelector('.task-toolbar')!;
		const controls = [
			screen.getByRole('combobox', { name: 'Add a tag' }),
			screen.getByRole('combobox', { name: 'Priority' }),
			screen.getByRole('button', { name: 'Snooze 5 days' }),
			screen.getByRole('button', { name: 'Relate another task' })
		];
		expect(controls.map((c) => row.contains(c))).toEqual([true, true, true, true]);
		expect([...row.querySelectorAll('[role="group"], section')].map((g) => g.getAttribute('aria-label'))).toEqual([
			'Tags',
			'Priority',
			'Snooze',
			'Relations'
		]);
		const list = row.querySelector('dl')!;
		expect(list.textContent).toContain('Cousin task');
		// The opener comes before the list it adds to, as the row shows them.
		expect(controls[3].compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Snooze until' })).toBeNull();
	});
});

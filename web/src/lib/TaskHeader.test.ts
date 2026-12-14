import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import TaskHeader from './TaskHeader.svelte';
import { thread } from './thread.fixture';

describe('TaskHeader', () => {
	it('shows the flags and the default agent, and no relations when there are none', () => {
		const t = thread();
		const task = { ...t.task, agent: null, effort: null, local: true, manualSteps: true, fixSuggestions: true, status: 'WAITING_ON_YOU' as const, mode: 'AWS_APPLY' as const };
		const { container } = render(TaskHeader, { task, relations: t.relations, pullRequests: [] });
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.textContent)).toEqual([
			'aws-apply',
			'default agent',
			'cores default',
			'memory default',
			'local',
			'manual steps',
			'fix suggestions',
			'ball: you'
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

	it('shows the task\'s cores and memory choices by name, next to its agent and effort', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: 'cores-8', memory: '16Gi' },
			relations: t.relations,
			pullRequests: []
		});
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.textContent).slice(1, 5)).toEqual([
			'claude-opus',
			'effort high',
			'cores cores-8',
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
			'cores default (1 core)',
			'memory default (16Gi)'
		]);
		expect([...container.querySelectorAll('.fields > *')].map((c) => c.getAttribute('title')).slice(3, 5)).toEqual([
			"The cores its runs request: without a choice, its labels', else the default",
			"The memory limit of its runs: without a choice, its labels', else the default"
		]);
	});

	it('shows the choice its labels select, marked, for a task without a choice of its own', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: null, memory: null },
			labelChoices: { cores: 'cores-8', memory: 'memory-4', coresConflict: false, memoryConflict: false },
			relations: t.relations,
			pullRequests: [],
			coreChoices: [{ name: 'cores-1', cores: 1, default: true }],
			memoryChoices: [{ name: 'memory-16', memory: '16Gi', default: true }]
		});
		const chips = [...container.querySelectorAll('.fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores cores-8 (labels)', 'memory memory-4 (labels)']);
		expect(chips.map((c) => c.getAttribute('title'))).toEqual([
			'The cores its labels choose: its runs take them without a choice of their own',
			'The memory limit its labels choose: its runs take it without a choice of their own'
		]);
	});

	it('shows its labels\' conflict, not the default, for a task without a choice whose labels select different ones', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: null, memory: null },
			labelChoices: { cores: null, memory: null, coresConflict: true, memoryConflict: true },
			relations: t.relations,
			pullRequests: [],
			coreChoices: [{ name: 'cores-1', cores: 1, default: true }],
			memoryChoices: [{ name: 'memory-16', memory: '16Gi', default: true }]
		});
		const chips = [...container.querySelectorAll('.fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores labels conflict', 'memory labels conflict']);
		expect(chips.map((c) => c.getAttribute('title'))).toEqual([
			'Its labels select different cores: its runs are refused until it has a choice of its own',
			'Its labels select different memory limits: its runs are refused until it has a choice of its own'
		]);
	});

	it('shows its own choice over its labels\' conflict', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: 'cores-2', memory: null },
			labelChoices: { cores: null, memory: 'memory-4', coresConflict: true, memoryConflict: false },
			relations: t.relations,
			pullRequests: []
		});
		const chips = [...container.querySelectorAll('.fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores cores-2', 'memory memory-4 (labels)']);
		expect(chips.map((c) => c.getAttribute('title'))).toEqual([
			'The cores its runs request',
			'The memory limit its labels choose: its runs take it without a choice of their own'
		]);
	});

	it('shows its own choice before its labels\', and the default where the labels select none', () => {
		const t = thread();
		const { container } = render(TaskHeader, {
			task: { ...t.task, cores: 'cores-2', memory: null },
			labelChoices: { cores: 'cores-8', memory: null, coresConflict: false, memoryConflict: false },
			relations: t.relations,
			pullRequests: [],
			memoryChoices: [{ name: 'memory-16', memory: '16Gi', default: true }]
		});
		const chips = [...container.querySelectorAll('.fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores cores-2', 'memory default (16Gi)']);
		expect(chips.map((c) => c.getAttribute('title'))).toEqual([
			'The cores its runs request',
			"The memory limit of its runs: without a choice, its labels', else the default"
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
		expect(archived.getByRole('note').textContent).toContain('Archived from Vikunja: read-only');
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

	it('shows the priority in force next to the mode, and none without one', () => {
		const t = thread();
		const shown = render(TaskHeader, { task: { ...t.task, priority: 'URGENT' as const }, relations: t.relations, pullRequests: [] });
		const chip = shown.container.querySelectorAll('.fields > *')[1];
		expect(chip.textContent).toBe('priority urgent');
		expect(chip.classList.contains('danger')).toBe(true);
		shown.unmount();
		const none = render(TaskHeader, { task: { ...t.task, priority: null }, relations: t.relations, pullRequests: [] });
		expect(none.container.querySelector('.fields')?.textContent).not.toContain('priority');
	});

	it('offers the priority control only with an API on a task that is not archived', () => {
		const t = thread();
		const api = { set: async () => ({ id: '1', priority: null }) };
		const shown = render(TaskHeader, { task: t.task, relations: t.relations, pullRequests: [] });
		expect(shown.queryByRole('group', { name: 'Priority' })).toBeNull();
		shown.unmount();
		const done = render(TaskHeader, { task: { ...t.task, status: 'DONE' as const }, relations: t.relations, pullRequests: [], priority: api });
		expect(done.getByRole('group', { name: 'Priority' })).toBeTruthy();
		done.unmount();
		const archived = render(TaskHeader, { task: { ...t.task, archived: true }, relations: t.relations, pullRequests: [], priority: api });
		expect(archived.queryByRole('group', { name: 'Priority' })).toBeNull();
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

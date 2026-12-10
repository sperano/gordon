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
			'gordon',
			'aws-apply',
			'default agent',
			'local',
			'manual steps',
			'fix suggestions',
			'ball: you'
		]);
		expect(container.querySelector('.title .status')?.textContent).toBe('waiting on you');
		expect(container.querySelector('dl')).toBeNull();
		expect(screen.getAllByRole('link').map((l) => l.textContent)).toEqual(['gordon']);
	});

	it('names what filed a task after its flags, and nothing for none', () => {
		const t = thread();
		const triaged = render(TaskHeader, {
			task: { ...t.task, manualSteps: true, origin: 'CLUSTER_TRIAGE' as const },
			relations: t.relations,
			pullRequests: []
		});
		const chips = [...triaged.container.querySelectorAll('.fields > *')];
		expect(chips.map((c) => c.textContent).slice(4, 6)).toEqual(['manual steps', 'cluster triage']);
		expect(chips[5].getAttribute('title')).toBe('Filed by the cluster triage agent');
		expect(chips[5].className).toBe('chip info');
		triaged.unmount();
		const plain = render(TaskHeader, { task: { ...t.task, origin: null }, relations: t.relations, pullRequests: [] });
		expect(plain.queryByText('cluster triage')).toBeNull();
	});

	it('links the project chip to that project\'s board', () => {
		const t = thread();
		render(TaskHeader, { task: { ...t.task, project: 'my proj' }, relations: t.relations, pullRequests: [] });
		const link = screen.getByRole('link', { name: 'my proj' });
		expect(link.getAttribute('href')).toBe('/board/my%20proj');
		expect(link.getAttribute('title')).toBe('Back to the my proj board');
	});

	it('says an archived task is read-only, and says nothing of a live one', () => {
		const t = thread();
		const archived = render(TaskHeader, { task: { ...t.task, archived: true }, relations: t.relations, pullRequests: [] });
		expect(archived.getByRole('note').textContent).toContain('Archived from Vikunja: read-only');
		archived.unmount();
		const live = render(TaskHeader, { task: t.task, relations: t.relations, pullRequests: [] });
		expect(live.queryByRole('note')).toBeNull();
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
});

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
		expect(screen.queryByRole('link')).toBeNull();
	});
});

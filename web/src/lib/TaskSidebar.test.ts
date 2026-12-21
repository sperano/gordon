import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import TaskSidebar from './TaskSidebar.svelte';
import type { RunSummary } from './thread';

const NOW = Date.parse('2026-12-06T13:00:00Z');

const base: RunSummary = {
	name: 'grdn-7-review',
	family: 'pr-review',
	agent: 'claude-opus',
	state: 'finished',
	phase: 'Succeeded',
	restartable: true,
	generation: 1,
	createdAt: '2026-12-06T12:00:00Z',
	updatedAt: '2026-12-06T12:30:00Z'
};

function show(runs: RunSummary[]) {
	render(TaskSidebar, { id: '7', attachments: [], runs, now: NOW, subtasks: [], siblings: [] });
}

describe('TaskSidebar runs', () => {
	it('shows the account a run ran on after its agent, and nothing for none', () => {
		show([{ ...base, account: 'secondary' }, { ...base, name: 'grdn-7-plain', account: null }]);
		const metas = [...document.querySelectorAll('li span.meta')].map((m) => m.textContent?.replace(/\s+/g, ' ').trim());
		expect(metas).toEqual(['claude-opus · secondary · finished (Succeeded)', 'claude-opus · finished (Succeeded)']);
	});

	it('shows how an ended run ended: exit, duration, head, message and final answer', () => {
		show([
			{
				...base,
				end: {
					phase: 'Succeeded',
					message: 'Task completed',
					response: 'verified 0 of 4 batches',
					startedAt: '2026-12-06T12:00:00Z',
					completedAt: '2026-12-06T12:30:00Z',
					durationSeconds: 1800,
					headSha: '0123456789abcdef',
					exitCode: 0,
					reason: 'Completed'
				}
			}
		]);
		expect(screen.getByText('exit 0 (Completed) · 30 min 00 s · on 01234567')).toBeTruthy();
		expect(screen.getByText('Task completed')).toBeTruthy();
		expect(screen.getByText('Final message')).toBeTruthy();
		expect(screen.getByText('verified 0 of 4 batches')).toBeTruthy();
	});

	it('shows no end for a run without one, nor an empty summary or answer', () => {
		show([
			base,
			{
				...base,
				name: 'grdn-7-bare',
				end: {
					phase: 'Failed',
					message: null,
					response: null,
					startedAt: null,
					completedAt: null,
					durationSeconds: null,
					headSha: null,
					exitCode: null,
					reason: null
				}
			}
		]);
		expect(screen.queryByText('Final message')).toBeNull();
		const items = screen.getAllByRole('listitem');
		expect(items[1].querySelectorAll('.meta').length).toBe(items[0].querySelectorAll('.meta').length);
	});
});

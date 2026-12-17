import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import { summary } from './board.fixture';
import DependencyGraph from './DependencyGraph.svelte';

describe('DependencyGraph', () => {
	it('numbers a task by its Gordon id', () => {
		const blocker = summary({ id: '208900', title: 'Gordon only' });
		const held = summary({ id: '2', title: 'Held' });
		render(DependencyGraph, {
			subtasks: [blocker, held],
			edges: [{ task: '2', blockedBy: '208900' }],
			onrelate: () => {}
		});
		const nodes = screen.getAllByRole('listitem');
		expect(nodes.map((n) => n.querySelector('.id')?.textContent)).toEqual(['#208900', '#2']);
		expect(nodes.map((n) => n.querySelector('.meta')?.textContent)).toEqual(['starts by itself', 'blocked by #208900']);
		expect(screen.getByRole('button', { name: 'Relate #208900 Gordon only to another subtask' })).toBeTruthy();
	});
});

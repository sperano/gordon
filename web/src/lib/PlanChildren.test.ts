import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import PlanChildren from './PlanChildren.svelte';
import type { PlanChild } from './plan';
import type { CoreChoice, MemoryChoice } from './thread';

const CORES: CoreChoice[] = [
	{ name: 'cores-2', cores: 2, default: true },
	{ name: 'cores-4', cores: 4, default: false }
];
const MEMORY: MemoryChoice[] = [
	{ name: 'mem-8', memory: '8Gi', default: true },
	{ name: '16Gi', memory: '16Gi', default: false }
];

function child(position: number, blockedBy: number[], over: Partial<PlanChild> = {}): PlanChild {
	return {
		position,
		title: `Task ${position}`,
		brief: 'What it does.\nMore detail.',
		choices: { agent: null, effort: null, cores: null, memory: null },
		blockedBy,
		...over
	};
}

describe('PlanChildren', () => {
	it('shows the summary line, the dependency chart in layers, and each row’s dependency text', () => {
		const children = [child(0, []), child(1, [0]), child(2, [1])];
		render(PlanChildren, { children, coreChoices: CORES, memoryChoices: MEMORY });
		expect(screen.getByText('3 tasks · sequential · A starts first.')).toBeTruthy();
		expect(screen.getAllByText('A · Task 0')).toHaveLength(2);
		const rows = screen.getAllByRole('listitem');
		expect(rows).toHaveLength(3);
		expect(rows[0].textContent).toContain('Starts first');
		expect(rows[1].textContent).toContain('After “Task 0” completes');
		expect(rows[2].textContent).toContain('After “Task 1” completes');
	});

	it('resolves cores and memory to the configured default, not the bare word "Default"', () => {
		render(PlanChildren, { children: [child(0, [])], coreChoices: CORES, memoryChoices: MEMORY });
		expect(screen.getByText('2 cores')).toBeTruthy();
		expect(screen.getByText('8Gi')).toBeTruthy();
	});

	it('shows the row’s first non-blank brief line', () => {
		render(PlanChildren, { children: [child(0, [], { brief: '\nCatalog and choice.\nMore.' })], coreChoices: CORES, memoryChoices: MEMORY });
		expect(screen.getByText(/Catalog and choice\./)).toBeTruthy();
	});

	it('reads an explicit child choice over the configured default', () => {
		render(PlanChildren, {
			children: [child(0, [], { choices: { agent: 'claude-opus', effort: 'high', cores: 'cores-4', memory: '16Gi' } })],
			coreChoices: CORES,
			memoryChoices: MEMORY
		});
		expect(screen.getByText('claude-opus · high')).toBeTruthy();
		expect(screen.getByText('4 cores')).toBeTruthy();
		expect(screen.getByText('16Gi')).toBeTruthy();
	});
});

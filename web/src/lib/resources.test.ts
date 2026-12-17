import { describe, expect, it } from 'vitest';
import { coresLabel, coresTitle, memoryLabel, memoryTitle, noCoresLabel, noMemoryLabel } from './resources';

const cores = [
	{ name: 'cores:1', cores: 1, default: false },
	{ name: 'cores:2', cores: 2, default: true }
];
const memory = [
	{ name: 'memory:8', memory: '8Gi', default: true },
	{ name: 'memory:16', memory: '16Gi', default: false }
];

describe('resources', () => {
	it('reads a choice by its value, never its name', () => {
		expect(coresLabel(cores, 'cores:1')).toBe('1 core');
		expect(coresLabel(cores, 'cores:2')).toBe('2 cores');
		expect(memoryLabel(memory, 'memory:16')).toBe('16Gi');
	});

	it('reads no choice as the default with its value', () => {
		expect(coresLabel(cores, null)).toBe('default (2 cores)');
		expect(coresLabel(cores, '')).toBe('default (2 cores)');
		expect(memoryLabel(memory, null)).toBe('default (8Gi)');
		expect(noCoresLabel(cores, 'Default')).toBe('Default (2 cores)');
		expect(noMemoryLabel(memory, 'Default')).toBe('Default (8Gi)');
	});

	it('reads no choice without a configured default plainly', () => {
		const plain = cores.map((c) => ({ ...c, default: false }));
		expect(coresLabel(plain, null)).toBe('default cores');
		expect(memoryLabel([], null)).toBe('default');
		expect(noCoresLabel(plain)).toBe('default');
	});

	it('reads a choice no longer configured by its name, its title saying its runs are refused', () => {
		expect(coresLabel(cores, 'cores:64')).toBe('cores:64');
		expect(memoryLabel(memory, 'memory:1Ti')).toBe('memory:1Ti');
		expect(coresTitle(cores, 'cores:64')).toBe('A cores choice no longer configured: its runs are refused until it is changed');
		expect(memoryTitle(memory, 'memory:1Ti')).toBe('A memory choice no longer configured: its runs are refused until it is changed');
	});

	it('titles a choice and no choice', () => {
		expect(coresTitle(cores, 'cores:2')).toBe('The cores its runs request');
		expect(coresTitle(cores, null)).toBe('The cores its runs request: without a choice, the default');
		expect(memoryTitle(memory, 'memory:8')).toBe('The memory limit of its runs');
		expect(memoryTitle(memory, null)).toBe('The memory limit of its runs: without a choice, the default');
	});
});

import { describe, expect, it } from 'vitest';
import {
	accountChoiceLabel,
	asChoice,
	choiceOptions,
	coresLabel,
	coresTitle,
	memoryLabel,
	memoryTitle,
	noAccountLabel,
	noCoresLabel,
	noMemoryLabel
} from './resources';

const cores = [
	{ name: 'cores:1', cores: 1, default: false },
	{ name: 'cores:2', cores: 2, default: true }
];
const memory = [
	{ name: 'memory:8', memory: '8Gi', default: true },
	{ name: 'memory:16', memory: '16Gi', default: false }
];
const accounts = [
	{ name: 'primary', default: true },
	{ name: 'secondary', default: false }
];

describe('resources', () => {
	it('reads a choice by its value, never its name', () => {
		expect(coresLabel(cores, 'cores:1')).toBe('1 core');
		expect(coresLabel(cores, 'cores:2')).toBe('2 cores');
		expect(memoryLabel(memory, 'memory:16')).toBe('16Gi');
	});

	it('reads no choice as the configured default\'s value, plain', () => {
		expect(coresLabel(cores, null)).toBe('2 cores');
		expect(coresLabel(cores, '')).toBe('2 cores');
		expect(memoryLabel(memory, null)).toBe('8Gi');
		expect(noCoresLabel(cores)).toBe('2 cores');
		expect(noCoresLabel(cores, 'Default')).toBe('2 cores');
		expect(noMemoryLabel(memory)).toBe('8Gi');
	});

	it('reads no choice without a configured default plainly', () => {
		const plain = cores.map((c) => ({ ...c, default: false }));
		expect(coresLabel(plain, null)).toBe('default cores');
		expect(memoryLabel([], null)).toBe('default');
		expect(noCoresLabel(plain)).toBe('default');
		expect(noCoresLabel(plain, 'Default')).toBe('Default');
		expect(noMemoryLabel([], 'Default')).toBe('Default');
		expect(noAccountLabel([], 'Default')).toBe('Default');
	});

	it('offers none first by its label, then every choice but the default, which none stands for', () => {
		expect(choiceOptions(cores, '2 cores', (c) => `${c.cores}`)).toEqual([
			{ value: '', label: '2 cores' },
			{ value: 'cores:1', label: '1' }
		]);
		const plain = accounts.map((a) => ({ ...a, default: false }));
		expect(choiceOptions(plain, 'default', (a) => a.name)).toEqual([
			{ value: '', label: 'default' },
			{ value: 'primary', label: 'primary' },
			{ value: 'secondary', label: 'secondary' }
		]);
	});

	it('holds the default named explicitly as none, any other name as itself', () => {
		expect(asChoice(cores, 'cores:2')).toBe('');
		expect(asChoice(cores, 'cores:1')).toBe('cores:1');
		expect(asChoice(cores, '')).toBe('');
		expect(asChoice(cores, 'cores:64')).toBe('cores:64');
		expect(asChoice(cores.map((c) => ({ ...c, default: false })), 'cores:2')).toBe('cores:2');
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

	it('reads an account choice by its name', () => {
		expect(accountChoiceLabel(accounts, 'secondary')).toBe('secondary');
		expect(accountChoiceLabel(accounts, 'primary')).toBe('primary');
	});

	it('reads no account choice as the default account\'s name, plain', () => {
		expect(accountChoiceLabel(accounts, null)).toBe('primary');
		expect(accountChoiceLabel(accounts, '')).toBe('primary');
		expect(noAccountLabel(accounts, 'Default')).toBe('primary');
	});

	it('says a stored account the global settings turned off, and the default its runs take instead', () => {
		const offered = accounts.filter((a) => a.name !== 'secondary');
		expect(accountChoiceLabel(offered, 'secondary')).toBe('secondary (off: runs on primary)');
	});

	it('says a stored account turned off without a default to fall back on', () => {
		expect(accountChoiceLabel([], 'secondary')).toBe('secondary (off)');
	});
});

// How the cores and memory choices read: a choice by its value ("2
// cores", "8Gi"), never its name, and the configured default among them
// (the one a task's runs take without a choice of their own), shown by
// its value rather than left unnamed.
import type { AccountChoice, CoreChoice, MemoryChoice } from './thread';

// How a task without a cores choice reads where nothing else says cores.
export const NO_DEFAULT_CORES = 'default cores';
export const CORES_TITLE = 'The cores its runs request';
export const MEMORY_TITLE = 'The memory limit of its runs';
// A task without a choice: its runs take the configured default.
export const NO_CORES_TITLE = 'The cores its runs request: without a choice, the default';
export const NO_MEMORY_TITLE = 'The memory limit of its runs: without a choice, the default';
// A task whose choice the configuration no longer lists: dispatch refuses
// its runs rather than taking the default.
export const UNKNOWN_CORES_TITLE = 'A cores choice no longer configured: its runs are refused until it is changed';
export const UNKNOWN_MEMORY_TITLE = 'A memory choice no longer configured: its runs are refused until it is changed';

/** The value of a cores choice: "1 core", "8 cores". */
export function coresValue(c: Pick<CoreChoice, 'cores'>): string {
	return `${c.cores} ${c.cores === 1 ? 'core' : 'cores'}`;
}

/** The configured default among choices; undefined when none is. */
export function defaultChoice<T extends { default: boolean }>(choices: readonly T[]): T | undefined {
	return choices.find((c) => c.default);
}

/** How a select's no-choice option reads where nothing is configured as the default. */
export const NO_DEFAULT_CHOICE = 'default';

/** An option of a choice select: its value ('' for none) and how it reads. */
export interface ChoiceOption {
	value: string;
	label: string;
}

/** The options of a choice select: none first, read as noneLabel (the
 * default's value), then every choice by label but the configured
 * default, which none already stands for. */
export function choiceOptions<T extends { name: string; default: boolean }>(
	choices: readonly T[],
	noneLabel: string,
	label: (c: T) => string
): ChoiceOption[] {
	return [
		{ value: '', label: noneLabel },
		...choices.filter((c) => !c.default).map((c) => ({ value: c.name, label: label(c) }))
	];
}

/** The choice name as its select holds it: '' (none) for the configured
 * default's name, which reads the same and has no option of its own. */
export function asChoice<T extends { name: string; default: boolean }>(choices: readonly T[], name: string): string {
	return name !== '' && defaultChoice(choices)?.name === name ? '' : name;
}

/** How no cores choice reads: the configured default's value, "2 cores", or fallback without one. */
export function noCoresLabel(choices: readonly CoreChoice[], fallback = NO_DEFAULT_CHOICE): string {
	const d = defaultChoice(choices);
	return d ? coresValue(d) : fallback;
}

/** How no memory choice reads: the configured default's value, "8Gi", or fallback without one. */
export function noMemoryLabel(choices: readonly MemoryChoice[], fallback = NO_DEFAULT_CHOICE): string {
	const d = defaultChoice(choices);
	return d ? d.memory : fallback;
}

/** How a task's cores choice reads: its value, "8 cores"; without one, the configured default's value, or "default cores" without a configured default; its name when no choice is called so. */
export function coresLabel(choices: readonly CoreChoice[], name: string | null | undefined): string {
	if (!name) {
		const d = defaultChoice(choices);
		return d ? coresValue(d) : NO_DEFAULT_CORES;
	}
	const c = choices.find((c) => c.name === name);
	return c ? coresValue(c) : name;
}

/** How a task's memory choice reads: its value, "16Gi"; without one, the configured default's value, or "default" without one; its name when no choice is called so. */
export function memoryLabel(choices: readonly MemoryChoice[], name: string | null | undefined): string {
	if (!name) {
		const d = defaultChoice(choices);
		return d ? d.memory : NO_DEFAULT_CHOICE;
	}
	return choices.find((c) => c.name === name)?.memory ?? name;
}

/** The title of a task's cores chip: its choice, none (the default), or one no longer configured. */
export function coresTitle(choices: readonly CoreChoice[], name: string | null | undefined): string {
	if (!name) return NO_CORES_TITLE;
	return choices.some((c) => c.name === name) ? CORES_TITLE : UNKNOWN_CORES_TITLE;
}

/** The title of a task's memory chip: its choice, none (the default), or one no longer configured. */
export function memoryTitle(choices: readonly MemoryChoice[], name: string | null | undefined): string {
	if (!name) return NO_MEMORY_TITLE;
	return choices.some((c) => c.name === name) ? MEMORY_TITLE : UNKNOWN_MEMORY_TITLE;
}

/** How no account choice reads: the default account's name, "primary", or fallback without one. */
export function noAccountLabel(choices: readonly AccountChoice[], fallback = NO_DEFAULT_CHOICE): string {
	const d = defaultChoice(choices);
	return d ? d.name : fallback;
}

/** How a task's account choice reads: its name; without one, as
 * noAccountLabel. A name the global settings turned off (so choices,
 * already filtered, no longer lists it) says so and names the default
 * its runs take instead. */
export function accountChoiceLabel(choices: readonly AccountChoice[], name: string | null | undefined): string {
	if (!name) {
		return noAccountLabel(choices);
	}
	if (choices.some((c) => c.name === name)) {
		return name;
	}
	const d = defaultChoice(choices);
	return d ? `${name} (off: runs on ${d.name})` : `${name} (off)`;
}

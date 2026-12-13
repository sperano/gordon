// How the cores and memory choices read: a choice by its value, and the
// configured default among them (the one a task's runs take without a
// choice of their own), shown by its value rather than left unnamed.
import type { CoreChoice, MemoryChoice } from './thread';

// The web reads no task labels, and a task's labels choose before the
// default: a task without a choice says so where its default is shown.
export const NO_CORES_TITLE = "The cores its runs request: without a choice, its labels', else the default";
export const NO_MEMORY_TITLE = "The memory limit of its runs: without a choice, its labels', else the default";

/** The value of a cores choice: "1 core", "8 cores". */
export function coresValue(c: Pick<CoreChoice, 'cores'>): string {
	return `${c.cores} ${c.cores === 1 ? 'core' : 'cores'}`;
}

/** The configured default among choices; undefined when none is. */
export function defaultChoice<T extends { default: boolean }>(choices: readonly T[]): T | undefined {
	return choices.find((c) => c.default);
}

/** How no cores choice reads: "default (2 cores)", or "default" without a configured default. */
export function noCoresLabel(choices: readonly CoreChoice[], word = 'default'): string {
	const d = defaultChoice(choices);
	return d ? `${word} (${coresValue(d)})` : word;
}

/** How no memory choice reads: "default (8Gi)", or "default" without a configured default. */
export function noMemoryLabel(choices: readonly MemoryChoice[], word = 'default'): string {
	const d = defaultChoice(choices);
	return d ? `${word} (${d.memory})` : word;
}

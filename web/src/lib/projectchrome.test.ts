import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { projectRailColor } from './projectchrome';

describe('projectRailColor', () => {
	it.each([
		['violet', 'var(--color-parent-1)'],
		['teal', 'var(--color-parent-2)'],
		['orange', 'var(--color-parent-3)'],
		['pink', 'var(--color-parent-4)'],
		['blue', 'var(--color-parent-5)'],
		['green', 'var(--color-parent-6)'],
		['#123abc', '#123abc'],
		['', ''],
		['unknown', '']
	])('maps %s to the page rail color', (color, want) => {
		expect(projectRailColor(color)).toBe(want);
	});
});

it('moves the project rail to the top on a narrow screen', () => {
	const app = readFileSync('src/App.svelte', 'utf8');
	expect(app).toMatch(/@media \(max-width: 48rem\)[\s\S]*border-top: var\(--project-rail-width\) solid var\(--project-color\);[\s\S]*border-left: 0;/);
});

import { afterEach, describe, expect, it, vi } from 'vitest';
import { githubLabel, githubSummary, githubTitle, githubTone, leftPercent } from './githubLimits';
import { githubLimit } from './limits.fixture';

describe('githubLabel', () => {
	it.each([
		['core', 'GitHub'],
		['graphql', 'GitHub GraphQL'],
		['search', 'GitHub search']
	])('names %s %s', (resource, want) => {
		expect(githubLabel(resource)).toBe(want);
	});
});

describe('githubSummary', () => {
	afterEach(() => {
		vi.unstubAllEnvs();
	});

	it("writes the share of the limit left and the reset in the reader's time zone", () => {
		// Not UTC (the suite's zone): 15:00 UTC is 10:00 in Toronto.
		vi.stubEnv('TZ', 'America/Toronto');
		expect(githubSummary(githubLimit())).toBe('GitHub: 86% left (resets Fri 10:00 EST)');
	});
});

describe('leftPercent', () => {
	it.each([
		[9300, 9300, 100],
		[9299, 9300, 99],
		[8000, 9300, 86],
		[5769, 9300, 62],
		[1, 9300, 0],
		[0, 9300, 0],
		[-5, 9300, 0],
		[0, 0, 0]
	])('%i left of %i is %i%%', (remaining, limit, want) => {
		expect(leftPercent(githubLimit({ remaining, limit }))).toBe(want);
	});
});

describe('githubTone', () => {
	it.each([
		[9300, 'success'],
		[931, 'success'],
		[930, 'warning'],
		[1, 'warning'],
		[0, 'danger']
	])('tones %i left of 9300 %s', (remaining, want) => {
		expect(githubTone(githubLimit({ remaining }))).toBe(want);
	});
});

describe('githubTitle', () => {
	it('gives the exact counts and when they were read', () => {
		expect(githubTitle(githubLimit())).toBe('8000/9300 left, 1300 used; read Fri 14:00 UTC');
	});
});

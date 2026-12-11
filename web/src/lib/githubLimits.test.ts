import { describe, expect, it } from 'vitest';
import { githubLabel, githubSummary, githubTitle, githubTone } from './githubLimits';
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
	it("writes what is left of the limit and the reset in the reader's time zone", () => {
		expect(githubSummary(githubLimit())).toBe('GitHub: 8000/9300 left (resets Fri 15:00 UTC)');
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
	it('says what is used and when it was read', () => {
		expect(githubTitle(githubLimit())).toBe('1300 used; read Fri 14:00 UTC');
	});
});

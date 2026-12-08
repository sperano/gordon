import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { dateOf, daysProblem, MINT_MUTATION, nameProblem, REVOKE_MUTATION, tokensApi, tokenState } from './apitokens';
import { SECRET, token, tokens } from './apitokens.fixture';

const NOW = Date.parse('2026-12-07T13:00:00Z');

function answering(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('API tokens data', () => {
	it('reads the section', async () => {
		const { bodies, fetchFn } = answering({ apiTokens: tokens() });
		expect((await tokensApi(fetchFn).load()).tokens.map((t) => t.name)).toEqual(['laptop', 'old phone']);
		expect(bodies[0].query).toContain('apiTokens');
	});

	it('mints with the trimmed name and the days', async () => {
		const { bodies, fetchFn } = answering({ mintApiToken: { secret: SECRET, token: token({ id: '3' }) } });
		expect((await tokensApi(fetchFn).mint('  tui ', 30)).secret).toBe(SECRET);
		expect(bodies[0]).toEqual({ query: MINT_MUTATION, variables: { name: 'tui', expiresInDays: 30 } });
	});

	it('revokes by id', async () => {
		const { bodies, fetchFn } = answering({ revokeApiToken: token({ revokedAt: '2026-12-07T12:30:00Z' }) });
		expect((await tokensApi(fetchFn).revoke('1')).revokedAt).toBe('2026-12-07T12:30:00Z');
		expect(bodies[0]).toEqual({ query: REVOKE_MUTATION, variables: { id: '1' } });
	});

	it('tells a token\'s state', () => {
		expect(tokenState(token(), NOW)).toBe('active');
		expect(tokenState(token({ expiresAt: '2026-12-07T13:00:00Z' }), NOW)).toBe('expired');
		expect(tokenState(token({ revokedAt: '2026-12-06T00:00:00Z', expiresAt: '2026-01-01T00:00:00Z' }), NOW)).toBe('revoked');
	});

	it.each([
		['', 'Name the device or client this token is for.'],
		['   ', 'Name the device or client this token is for.'],
		['a'.repeat(101), 'Keep the name to 100 bytes.'],
		['é'.repeat(51), 'Keep the name to 100 bytes.'],
		['a'.repeat(100), null],
		[' laptop ', null]
	])('checks the name %j', (name, want) => {
		expect(nameProblem(name)).toBe(want);
	});

	it.each([
		[null, 'Give a whole number of days from 1 to 365.'],
		[0, 'Give a whole number of days from 1 to 365.'],
		[366, 'Give a whole number of days from 1 to 365.'],
		[1.5, 'Give a whole number of days from 1 to 365.'],
		[1, null],
		[365, null]
	])('checks %j days', (days, want) => {
		expect(daysProblem(days, 365)).toBe(want);
	});

	it.each([
		[31, 'Give a whole number of days from 1 to 30.'],
		[30, null]
	])('checks %j days against a maximum of 30', (days, want) => {
		expect(daysProblem(days, 30)).toBe(want);
	});

	it('shows a time as its UTC date', () => {
		expect(dateOf('2027-03-05T23:30:00-05:00')).toBe('2027-03-06');
	});
});

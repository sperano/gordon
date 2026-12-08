// The API tokens section for the tests: two tokens and an API whose calls
// are recorded.
import { vi } from 'vitest';
import type { ApiToken, ApiTokens, MintedToken, TokensApi } from './apitokens';

const DAY_MS = 86_400_000;

export const SECRET = 'gordon_pat_' + 'A'.repeat(43);

export function token(over: Partial<ApiToken> = {}): ApiToken {
	return {
		id: '1',
		name: 'laptop',
		createdAt: '2026-12-05T13:00:00Z',
		expiresAt: '2027-03-05T13:00:00Z',
		lastUsedAt: '2026-12-07T12:00:00Z',
		revokedAt: null,
		...over
	};
}

export function tokens(over: Partial<ApiTokens> = {}): ApiTokens {
	return {
		enabled: true,
		disabledReason: null,
		defaultExpiryDays: 90,
		maxExpiryDays: 365,
		prefix: 'gordon_pat_',
		tokens: [token(), token({ id: '2', name: 'old phone', lastUsedAt: null, expiresAt: '2026-12-01T00:00:00Z' })],
		...over
	};
}

/** An API answering first; a mint answers SECRET with token 3, a revoke
 * the token revoked. */
export function fakeTokensApi(first: ApiTokens = tokens()) {
	const api: TokensApi = {
		load: vi.fn(async () => first),
		mint: vi.fn(
			async (name: string, days: number): Promise<MintedToken> => ({
				secret: SECRET,
				token: token({ id: '3', name: name.trim(), lastUsedAt: null, expiresAt: new Date(Date.parse('2026-12-07T13:00:00Z') + days * DAY_MS).toISOString() })
			})
		),
		revoke: vi.fn(async (id: string) => ({ ...(first.tokens.find((t) => t.id === id) ?? token({ id })), revokedAt: '2026-12-07T12:30:00Z' }))
	};
	return { api };
}

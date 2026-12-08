// The API tokens section of the settings page: the owner's tokens for
// native clients (the macOS app, the TUI), minted and revoked here only.
// Gordon refuses these calls to a token, so a leaked token cannot mint its
// successors.
import { graphql, refusedForSure, type Fetch } from './api';
import { failure } from './newtask';

const TOKEN_FIELDS = 'id name createdAt expiresAt lastUsedAt revokedAt';

export const TOKENS_QUERY = `query ApiTokens {
  apiTokens { enabled disabledReason defaultExpiryDays maxExpiryDays prefix tokens { ${TOKEN_FIELDS} } }
}`;

export const MINT_MUTATION = `mutation MintApiToken($name: String!, $expiresInDays: Int) {
  mintApiToken(name: $name, expiresInDays: $expiresInDays) { secret token { ${TOKEN_FIELDS} } }
}`;

export const REVOKE_MUTATION = `mutation RevokeApiToken($id: ID!) {
  revokeApiToken(id: $id) { ${TOKEN_FIELDS} }
}`;

export interface ApiToken {
	id: string;
	name: string;
	createdAt: string;
	expiresAt: string;
	/** Null when no request used it yet; recorded to within minutes. */
	lastUsedAt: string | null;
	/** Null while it holds. */
	revokedAt: string | null;
}

export interface ApiTokens {
	/** Whether the deployment serves the token listener. */
	enabled: boolean;
	/** Why minting is refused while enabled is false. */
	disabledReason: string | null;
	defaultExpiryDays: number;
	maxExpiryDays: number;
	/** What every token starts with. */
	prefix: string;
	/** Newest first. */
	tokens: ApiToken[];
}

export interface MintedToken {
	/** Shown this once: Gordon keeps only its digest. */
	secret: string;
	token: ApiToken;
}

/** The longest name Gordon takes, in bytes. */
export const MAX_NAME_BYTES = 100;

export type TokenState = 'active' | 'expired' | 'revoked';

/** Whether token still authenticates at now. */
export function tokenState(token: ApiToken, now: number): TokenState {
	if (token.revokedAt !== null) {
		return 'revoked';
	}
	return Date.parse(token.expiresAt) <= now ? 'expired' : 'active';
}

/** What is wrong with a name before it is sent; null when nothing. */
export function nameProblem(name: string): string | null {
	const trimmed = name.trim();
	if (trimmed === '') {
		return 'Name the device or client this token is for.';
	}
	if (new TextEncoder().encode(trimmed).length > MAX_NAME_BYTES) {
		return `Keep the name to ${MAX_NAME_BYTES} bytes.`;
	}
	return null;
}

/** What is wrong with an expiry in days; null when nothing. */
export function daysProblem(days: number | null, max: number): string | null {
	if (days === null || !Number.isInteger(days) || days < 1 || days > max) {
		return `Give a whole number of days from 1 to ${max}.`;
	}
	return null;
}

/**
 * What the form says of a failed mint of name: Gordon's refusal as it is,
 * or, when the mint may have been stored all the same (no answer, a
 * timeout, the database), that the list is read again and a token of
 * that name found there must be revoked before minting again: its
 * secret cannot be shown, and its name refuses a new mint.
 */
export function mintFailure(e: unknown, name: string): string {
	const message = `Could not mint the token: ${failure(e)}`;
	if (refusedForSure(e)) {
		return message;
	}
	return `${message}. It may have been minted all the same: if “${name}” shows in the list, revoke it and mint again, since its token cannot be shown.`;
}

/** A time as its UTC date, YYYY-MM-DD. */
export function dateOf(at: string): string {
	return new Date(Date.parse(at)).toISOString().slice(0, 10);
}

/** What the tokens section reads and sends. */
export interface TokensApi {
	load(): Promise<ApiTokens>;
	mint(name: string, expiresInDays: number): Promise<MintedToken>;
	revoke(id: string): Promise<ApiToken>;
}

export function tokensApi(fetchFn: Fetch): TokensApi {
	return {
		load: async () => (await graphql<{ apiTokens: ApiTokens }>(fetchFn, TOKENS_QUERY)).apiTokens,
		mint: async (name, expiresInDays) =>
			(await graphql<{ mintApiToken: MintedToken }>(fetchFn, MINT_MUTATION, { name: name.trim(), expiresInDays }))
				.mintApiToken,
		revoke: async (id) => (await graphql<{ revokeApiToken: ApiToken }>(fetchFn, REVOKE_MUTATION, { id })).revokeApiToken
	};
}

// The web API's GraphQL client: POST /api/graphql on the app's own origin
// (the CSP allows no other), behind the same forward auth as the app.

export const GRAPHQL_PATH = '/api/graphql';

/** A failed read: the API's own message (`database unavailable`, `API not
 * configured`, a GraphQL error) or the HTTP status when it gave none. */
export class ApiError extends Error {
	/** The API answered and refused the request: its GraphQL errors name
	 * no database failure, so a mutation stored nothing. False whenever
	 * that is not certain (no answer, an HTTP error, the database). */
	readonly refused: boolean;

	constructor(message: string, refused = false) {
		super(message);
		this.name = 'ApiError';
		this.refused = refused;
	}
}

/** The API's message for a database failure, which may follow a write. */
export const DATABASE_UNAVAILABLE = 'database unavailable';

/** Whether e is a refusal the API answered: nothing was stored. */
export function refusedForSure(e: unknown): boolean {
	return e instanceof ApiError && e.refused;
}

/** How long a read may take, the answer's body included, before it is
 * abandoned: a stalled connection (a proxy, the forward auth) must not
 * leave the caller waiting forever. */
export const READ_TIMEOUT_MS = 15_000;

/** The message of a read abandoned after READ_TIMEOUT_MS. */
export const TIMEOUT_MESSAGE = 'Gordon did not answer in time';

export type Fetch = (input: string, init: RequestInit) => Promise<Response>;

interface GraphQLAnswer<T> {
	data?: T | null;
	errors?: { message: string }[];
	error?: string;
}

/** Runs query and returns its data; throws ApiError on an HTTP error, a
 * GraphQL error, an answer without data, or a read (the request or its
 * body) that takes longer than READ_TIMEOUT_MS. */
export async function graphql<T>(fetchFn: Fetch, query: string, variables: Record<string, unknown> = {}): Promise<T> {
	const abort = new AbortController();
	const timer = setTimeout(() => abort.abort(), READ_TIMEOUT_MS);
	try {
		return await read<T>(fetchFn, query, variables, abort.signal);
	} finally {
		clearTimeout(timer);
	}
}

async function read<T>(fetchFn: Fetch, query: string, variables: Record<string, unknown>, signal: AbortSignal): Promise<T> {
	let res: Response;
	try {
		res = await fetchFn(GRAPHQL_PATH, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
			body: JSON.stringify({ query, variables }),
			signal
		});
	} catch {
		throw new ApiError(signal.aborted ? TIMEOUT_MESSAGE : 'Gordon is unreachable');
	}
	let answer: GraphQLAnswer<T> | undefined;
	try {
		answer = (await res.json()) as GraphQLAnswer<T>;
	} catch {
		if (signal.aborted) {
			throw new ApiError(TIMEOUT_MESSAGE);
		}
		answer = undefined;
	}
	if (answer?.errors?.length) {
		// An HTTP error never proves nothing was stored: only a 2xx answer's errors can.
		const refused = res.ok && answer.errors.every((e) => e.message !== DATABASE_UNAVAILABLE);
		throw new ApiError(answer.errors.map((e) => e.message).join('; '), refused);
	}
	if (!res.ok) {
		throw new ApiError(answer?.error || `HTTP ${res.status}`);
	}
	if (answer?.data == null) {
		throw new ApiError('the answer has no data');
	}
	return answer.data;
}

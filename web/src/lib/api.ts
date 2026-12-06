// The web API's GraphQL client: POST /api/graphql on the app's own origin
// (the CSP allows no other), behind the same forward auth as the app.

export const GRAPHQL_PATH = '/api/graphql';

/** A failed read: the API's own message (`database unavailable`, `API not
 * configured`, a GraphQL error) or the HTTP status when it gave none. */
export class ApiError extends Error {
	constructor(message: string) {
		super(message);
		this.name = 'ApiError';
	}
}

export type Fetch = (input: string, init: RequestInit) => Promise<Response>;

interface GraphQLAnswer<T> {
	data?: T | null;
	errors?: { message: string }[];
	error?: string;
}

/** Runs query and returns its data; throws ApiError on an HTTP error, a
 * GraphQL error or an answer without data. */
export async function graphql<T>(fetchFn: Fetch, query: string, variables: Record<string, unknown> = {}): Promise<T> {
	let res: Response;
	try {
		res = await fetchFn(GRAPHQL_PATH, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
			body: JSON.stringify({ query, variables })
		});
	} catch {
		throw new ApiError('Gordon is unreachable');
	}
	let answer: GraphQLAnswer<T> | undefined;
	try {
		answer = (await res.json()) as GraphQLAnswer<T>;
	} catch {
		answer = undefined;
	}
	if (answer?.errors?.length) {
		throw new ApiError(answer.errors.map((e) => e.message).join('; '));
	}
	if (!res.ok) {
		throw new ApiError(answer?.error || `HTTP ${res.status}`);
	}
	if (answer?.data == null) {
		throw new ApiError('the answer has no data');
	}
	return answer.data;
}

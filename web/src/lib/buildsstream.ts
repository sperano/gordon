// The builds subscription over server-sent events: POST /api/graphql with
// Accept: text/event-stream, read with fetch. It reconnects when the
// stream ends (its lifetime, a deploy), fails or goes silent, and stops
// for good once the web API says the builds are off.
import { GRAPHQL_PATH, type Fetch } from './api';
import { BUILDS_SUBSCRIPTION, type Builds } from './builds';
import { SseParser } from './sse';

/** The first wait before a reconnect; it doubles up to RETRY_MAX_MS. */
export const RETRY_MIN_MS = 1_000;
export const RETRY_MAX_MS = 30_000;
/** A stream silent this long is dropped: the web API pings every 14 s. */
export const SILENCE_MS = 45_000;

/** Where the page's link to Gordon stands. */
export type Connection =
	| { state: 'connecting' }
	| { state: 'open' }
	| { state: 'retrying'; error: string; retryInMs: number }
	/** The builds are off: nothing more will come. */
	| { state: 'closed' };

export interface BuildsStreamHandlers {
	onbuilds: (builds: Builds) => void;
	onconnection: (c: Connection) => void;
}

/** Runs fn after ms; returns its cancel. */
export type Timer = (fn: () => void, ms: number) => () => void;

export const defaultTimer: Timer = (fn, ms) => {
	const id = setTimeout(fn, ms);
	return () => clearTimeout(id);
};

/** Opens the builds stream and keeps it open; returns the stop. */
export type OpenBuildsStream = (handlers: BuildsStreamHandlers) => () => void;

interface Answer {
	data?: { builds?: Builds } | null;
	errors?: { message: string }[];
}

/** Why one connection ended. */
type End = { kind: 'off' } | { kind: 'ended' } | { kind: 'failed'; error: string };

class Ended extends Error {
	constructor(readonly end: End) {
		super('stream ended');
	}
}

/** The web API's message of a refused stream, else its status. */
async function refusal(res: Response): Promise<string> {
	try {
		const body = (await res.json()) as { error?: string; errors?: { message: string }[] };
		const message = body.errors?.map((e) => e.message).join('; ') || body.error;
		if (message) {
			return message;
		}
	} catch {
		// Not JSON: the status says enough.
	}
	return `HTTP ${res.status}`;
}

/** Hands one `next` event's builds to the page; throws Ended for an error answer. */
function deliver(data: string, handlers: BuildsStreamHandlers): Builds {
	let answer: Answer | null;
	try {
		answer = JSON.parse(data) as Answer | null;
	} catch {
		throw new Ended({ kind: 'failed', error: 'the stream sent an unreadable answer' });
	}
	if (answer === null || typeof answer !== 'object') {
		throw new Ended({ kind: 'failed', error: 'the answer has no data' });
	}
	if (answer.errors?.length) {
		throw new Ended({ kind: 'failed', error: answer.errors.map((e) => e.message).join('; ') });
	}
	const builds = answer.data?.builds;
	if (!builds) {
		throw new Ended({ kind: 'failed', error: 'the answer has no data' });
	}
	handlers.onbuilds(builds);
	return builds;
}

/** Follows the builds subscription through fetchFn until the stop. */
export function openBuildsStream(fetchFn: Fetch, handlers: BuildsStreamHandlers, timer: Timer = defaultTimer): () => void {
	let stopped = false;
	let abort: AbortController | undefined;
	let cancelRetry: (() => void) | undefined;
	let wait = RETRY_MIN_MS;

	async function connect(): Promise<void> {
		const controller = new AbortController();
		abort = controller;
		const signal = controller.signal;
		let cancelSilence: (() => void) | undefined;
		const watch = () => {
			cancelSilence?.();
			cancelSilence = timer(() => controller.abort(), SILENCE_MS);
		};
		let end: End;
		try {
			watch();
			end = await follow(signal, watch);
		} catch (e) {
			end = e instanceof Ended ? e.end : { kind: 'failed', error: signal.aborted ? 'the stream went silent' : 'Gordon is unreachable' };
		} finally {
			cancelSilence?.();
			// Closes the connection whatever ended it (an error answer leaves it open).
			controller.abort();
		}
		if (stopped) {
			return;
		}
		settle(end);
	}

	async function follow(signal: AbortSignal, watch: () => void): Promise<End> {
		const res = await fetchFn(GRAPHQL_PATH, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
			body: JSON.stringify({ query: BUILDS_SUBSCRIPTION }),
			signal
		});
		if (!res.ok || !res.body) {
			return { kind: 'failed', error: await refusal(res) };
		}
		handlers.onconnection({ state: 'open' });
		const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
		const parser = new SseParser();
		let off = false;
		for (;;) {
			const { done, value } = await reader.read();
			if (done) {
				return off ? { kind: 'off' } : { kind: 'ended' };
			}
			watch();
			for (const ev of parser.feed(value)) {
				if (ev.event === 'next') {
					off = deliver(ev.data, handlers).status === 'OFF';
					wait = RETRY_MIN_MS;
				} else if (ev.event === 'complete') {
					reader.cancel().catch(() => {});
					return off ? { kind: 'off' } : { kind: 'ended' };
				}
			}
		}
	}

	function settle(end: End): void {
		if (end.kind === 'off') {
			handlers.onconnection({ state: 'closed' });
			return;
		}
		// wait is back to its minimum after each answer, so a stream that ran
		// (its lifetime ended) comes back at once, and one that keeps failing
		// or ending without an answer waits longer each time.
		const delay = wait;
		wait = Math.min(wait * 2, RETRY_MAX_MS);
		handlers.onconnection({ state: 'retrying', error: end.kind === 'failed' ? end.error : 'the stream ended', retryInMs: delay });
		cancelRetry = timer(() => {
			cancelRetry = undefined;
			start();
		}, delay);
	}

	function start(): void {
		handlers.onconnection({ state: 'connecting' });
		void connect();
	}

	start();
	return () => {
		stopped = true;
		cancelRetry?.();
		abort?.abort();
	};
}

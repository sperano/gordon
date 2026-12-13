// The task's event stream (GET /api/tasks/{id}/events): the task's fields,
// its new transcript entries and its live runs' stored output as they
// come. The browser's EventSource reconnects by itself with the last
// cursor it received; an interruption is reported only once the retries
// have not reopened it for RECONNECT_NOTICE_DELAY_MS, so a blip or a
// deploy goes unnoticed. A stream the browser gives up on (the server or
// the gateway refused it) is reported disconnected and opened again from
// the page's cursor after a backoff; only a task gone closes it for good.
import type { RunStreamData } from '../run/lib/stored';
import type { Entry, TaskSummary } from './thread';

/** The stream events the page listens to, as the server names them. */
export const STREAM_EVENTS = {
	task: 'task',
	entry: 'entry',
	run: 'run',
	runEvent: 'run-event',
	reconnect: 'reconnect',
	gone: 'gone'
} as const;

/** A stored run event as the stream sends it: the event is Lucarne's, as JSON. */
export interface RunEventMessage {
	taskUid: string;
	pos: string;
	event: unknown;
}

/**
 * Where the stream stands: reconnecting while the browser's own retries
 * have not reopened it for RECONNECT_NOTICE_DELAY_MS, disconnected once
 * the browser gave it up (another is opened after a backoff), closed for
 * good (the task is gone).
 */
export type StreamStatus = 'connecting' | 'open' | 'reconnecting' | 'disconnected' | 'closed';

export interface StreamHandlers {
	task: (task: TaskSummary) => void;
	entry: (entry: Entry) => void;
	run: (header: RunStreamData) => void;
	runEvent: (message: RunEventMessage) => void;
	/** The task no longer exists: the stream is closed. */
	gone: () => void;
	status: (status: StreamStatus) => void;
}

/** What the page needs of an EventSource. */
export interface EventSourceLike {
	readonly readyState: number;
	onopen: ((e: Event) => void) | null;
	onerror: ((e: Event) => void) | null;
	addEventListener(type: string, listener: (e: MessageEvent<string>) => void): void;
	close(): void;
}

export type OpenSource = (url: string) => EventSourceLike;

/**
 * How long an unplanned interruption lasts before it is reported
 * reconnecting: a few of the server's 3 s retries, enough to ride out a
 * dropped connection or a rolling deploy.
 */
export const RECONNECT_NOTICE_DELAY_MS = 10_000;

/** EventSource's readyState once it gave up. */
export const CLOSED = 2;

/** The stream's address for task id, resuming after cursor ('' from the start). */
export function streamURL(id: string, cursor: string): string {
	const base = `/api/tasks/${encodeURIComponent(id)}/events`;
	return cursor === '' ? base : `${base}?after=${encodeURIComponent(cursor)}`;
}

/**
 * The stream cursor of a page that holds the transcript up to entry
 * lastEntry (0: none) and each followed run's events up to its position:
 * the format the server sends as event ids ('' when there is nothing).
 */
export function cursorOf(lastEntry: number, runs: ReadonlyMap<string, number>): string {
	if (runs.size === 0) {
		return lastEntry > 0 ? String(lastEntry) : '';
	}
	const parts = [...runs.entries()].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
	return [String(lastEntry), ...parts.map(([uid, pos]) => `${uid}:${pos}`)].join(',');
}

/**
 * The first wait before the page opens a new stream once the browser gave
 * one up (the server's own retry); it doubles up to RETRY_MAX_MS, and is
 * back to RETRY_MIN_MS once a stream opens.
 */
export const RETRY_MIN_MS = 3_000;
export const RETRY_MAX_MS = 30_000;

/**
 * Opens task id's stream from cursor() and calls handlers until the
 * returned close. A stream the browser gives up on (a refusal such as a
 * 503 when the server's stream slots are full, or a gateway's error page)
 * is reported disconnected, and another is opened from cursor() after a
 * backoff, until one opens: the page is never left neither updating nor
 * saying so.
 */
export function openTaskStream(
	id: string,
	cursor: () => string,
	handlers: StreamHandlers,
	open: OpenSource = (url) => new EventSource(url)
): () => void {
	let source: EventSourceLike | undefined;
	let closed = false;
	let plannedReconnect = false;
	let wait = RETRY_MIN_MS;
	let notice: ReturnType<typeof setTimeout> | undefined;
	let retry: ReturnType<typeof setTimeout> | undefined;
	const cancelNotice = () => {
		clearTimeout(notice);
		notice = undefined;
	};
	const close = () => {
		closed = true;
		cancelNotice();
		clearTimeout(retry);
		source?.close();
	};
	const giveUp = (s: EventSourceLike) => {
		cancelNotice();
		s.close();
		const delay = wait;
		wait = Math.min(wait * 2, RETRY_MAX_MS);
		handlers.status('disconnected');
		retry = setTimeout(connect, delay);
	};
	const interrupted = () => {
		if (plannedReconnect) {
			plannedReconnect = false;
		} else if (notice === undefined) {
			notice = setTimeout(() => {
				notice = undefined;
				handlers.status('reconnecting');
			}, RECONNECT_NOTICE_DELAY_MS);
		}
	};
	function connect() {
		retry = undefined;
		plannedReconnect = false;
		if (source === undefined) {
			// A retry stays disconnected until its stream opens.
			handlers.status('connecting');
		}
		const s = open(streamURL(id, cursor()));
		source = s;
		const live = () => !closed && s === source;
		s.onopen = () => {
			if (!live()) {
				return;
			}
			plannedReconnect = false;
			wait = RETRY_MIN_MS;
			cancelNotice();
			handlers.status('open');
		};
		s.onerror = () => {
			if (!live()) {
				return;
			}
			if (s.readyState === CLOSED) {
				giveUp(s);
			} else {
				interrupted();
			}
		};
		const listen = <T>(name: string, handle: (data: T) => void) => {
			s.addEventListener(name, (e) => {
				let data: T;
				try {
					data = JSON.parse(e.data) as T;
				} catch {
					return;
				}
				if (live()) {
					handle(data);
				}
			});
		};
		listen<TaskSummary>(STREAM_EVENTS.task, handlers.task);
		listen<Entry>(STREAM_EVENTS.entry, handlers.entry);
		listen<RunStreamData>(STREAM_EVENTS.run, handlers.run);
		listen<RunEventMessage>(STREAM_EVENTS.runEvent, handlers.runEvent);
		listen<unknown>(STREAM_EVENTS.reconnect, () => (plannedReconnect = true));
		listen<unknown>(STREAM_EVENTS.gone, () => {
			close();
			handlers.gone();
			handlers.status('closed');
		});
	}
	connect();
	return close;
}

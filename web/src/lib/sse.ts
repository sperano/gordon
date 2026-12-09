// A server-sent events parser for a stream read with fetch (a browser
// EventSource cannot POST, and a GraphQL subscription is a POST): text in,
// whole events out.

export interface SseEvent {
	/** The event's type: `next`, `complete`; `message` when unnamed. */
	event: string;
	/** Its data lines joined by newlines; '' when it had none. */
	data: string;
}

const DEFAULT_EVENT = 'message';
const LINE_END = /\r\n|\r|\n/;

/** Collects chunks of an event stream and returns each event once its blank line arrived. */
export class SseParser {
	private buffer = '';
	private event = '';
	private data: string[] = [];

	/** Adds a chunk; returns the events it completed. Comments (`: ping`) are skipped. */
	feed(chunk: string): SseEvent[] {
		let text = this.buffer + chunk;
		// A trailing \r may be the first half of \r\n: hold it for the next chunk.
		const held = text.endsWith('\r') ? '\r' : '';
		text = text.slice(0, text.length - held.length);
		const lines = text.split(LINE_END);
		// The last piece has no line end yet.
		this.buffer = (lines.pop() ?? '') + held;
		const out: SseEvent[] = [];
		for (const line of lines) {
			const done = this.line(line);
			if (done) {
				out.push(done);
			}
		}
		return out;
	}

	private line(line: string): SseEvent | undefined {
		if (line === '') {
			if (this.event === '' && this.data.length === 0) {
				return undefined;
			}
			const done = { event: this.event || DEFAULT_EVENT, data: this.data.join('\n') };
			this.event = '';
			this.data = [];
			return done;
		}
		if (line.startsWith(':')) {
			return undefined;
		}
		const colon = line.indexOf(':');
		const field = colon < 0 ? line : line.slice(0, colon);
		let value = colon < 0 ? '' : line.slice(colon + 1);
		if (value.startsWith(' ')) {
			value = value.slice(1);
		}
		if (field === 'event') {
			this.event = value;
		} else if (field === 'data') {
			this.data.push(value);
		}
		return undefined;
	}
}

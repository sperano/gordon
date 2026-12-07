// An EventSource the tests drive.
import type { EventSourceLike } from './taskstream';

export class FakeSource implements EventSourceLike {
	readyState = 0;
	onopen: ((e: Event) => void) | null = null;
	onerror: ((e: Event) => void) | null = null;
	closed = false;
	private listeners = new Map<string, ((e: MessageEvent<string>) => void)[]>();
	constructor(readonly url: string) {}
	addEventListener(type: string, listener: (e: MessageEvent<string>) => void): void {
		this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
	}
	close(): void {
		this.closed = true;
	}
	/** Dispatches a stream event whose data is value as JSON. */
	emit(type: string, value: unknown): void {
		const data = typeof value === 'string' ? value : JSON.stringify(value);
		for (const l of this.listeners.get(type) ?? []) {
			l(new MessageEvent(type, { data }));
		}
	}
}

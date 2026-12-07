import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { poll } from './poll';

let visibility: DocumentVisibilityState = 'visible';

beforeEach(() => {
	vi.useFakeTimers();
	visibility = 'visible';
	vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
});

afterEach(() => {
	vi.useRealTimers();
	vi.restoreAllMocks();
});

it('reads at once, then every interval while visible, at once when shown again, and not after the stop', () => {
	const read = vi.fn();
	const stop = poll(read, 1000);
	expect(read).toHaveBeenCalledTimes(1);
	vi.advanceTimersByTime(1000);
	expect(read).toHaveBeenCalledTimes(2);
	visibility = 'hidden';
	vi.advanceTimersByTime(3000);
	document.dispatchEvent(new Event('visibilitychange'));
	expect(read).toHaveBeenCalledTimes(2);
	visibility = 'visible';
	document.dispatchEvent(new Event('visibilitychange'));
	expect(read).toHaveBeenCalledTimes(3);
	stop();
	vi.advanceTimersByTime(5000);
	document.dispatchEvent(new Event('visibilitychange'));
	expect(read).toHaveBeenCalledTimes(3);
});

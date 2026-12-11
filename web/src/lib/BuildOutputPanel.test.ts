import { act, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import BuildOutputPanel from './BuildOutputPanel.svelte';
import type { OutputReaders } from './buildoutput';
import { runMessage, stream } from './thread.fixture';
import type { RunStreamData } from '../run/lib/stored';

const NAME = 'img-puckdb-b-1-0a1b2c3d';
const POLL_MS = 1000;
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

/** Readers answering the headers in turn (the last one again), one event per header read. */
function readers(headers: (RunStreamData | null | Error)[]) {
	let h = 0;
	let pos = 0;
	const read: OutputReaders = {
		stream: vi.fn(async () => {
			const next = headers[Math.min(h++, headers.length - 1)];
			if (next instanceof Error) throw next;
			return next;
		}),
		events: vi.fn(async () => {
			pos++;
			return { events: [{ pos: String(pos), event: JSON.stringify(runMessage(pos, `step ${pos}`)) }], next: null };
		})
	};
	return read;
}

afterEach(() => {
	vi.useRealTimers();
});

describe('BuildOutputPanel', () => {
	it('says Gordon stored nothing yet', async () => {
		render(BuildOutputPanel, { taskName: NAME, read: readers([null]), pollMs: POLL_MS });
		await settle();
		expect(screen.getByText(/Gordon has stored no output of this Task yet/)).toBeTruthy();
	});

	it('shows the stored output, read again while the Task runs and no more once it ended', async () => {
		vi.useFakeTimers();
		const read = readers([stream('aa'), stream('aa', { ended: 'run_finished' })]);
		render(BuildOutputPanel, { taskName: NAME, read, pollMs: POLL_MS });
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(screen.getByText('step 1')).toBeTruthy();
		expect(read.stream).toHaveBeenCalledTimes(1);
		await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
		expect(screen.getByText('step 2')).toBeTruthy();
		expect(read.stream).toHaveBeenCalledTimes(2);
		await act(() => vi.advanceTimersByTimeAsync(3 * POLL_MS));
		expect(read.stream).toHaveBeenCalledTimes(2);
	});

	it('says why the output could not be read', async () => {
		render(BuildOutputPanel, { taskName: NAME, read: readers([new Error('database unavailable')]), pollMs: POLL_MS });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the output: database unavailable');
	});
});

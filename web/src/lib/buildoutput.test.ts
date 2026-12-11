import { describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import { BUILD_OUTPUT_QUERY, BuildOutput, loadBuildOutput, type OutputReaders } from './buildoutput';
import type { RunEventPage } from './thread';
import { runMessage, stream } from './thread.fixture';
import type { RunStreamData } from '../run/lib/stored';

const NAME = 'img-puckdb-b-1-0a1b2c3d';

function page(from: number, to: number, next: string | null): RunEventPage {
	const events = [];
	for (let n = from; n <= to; n++) events.push({ pos: String(n), event: JSON.stringify(runMessage(n, `line ${n}`)) });
	return { events, next };
}

/** Readers answering the headers in turn (the last one again) and the event pages in turn. */
function readers(headers: (RunStreamData | null)[], pages: RunEventPage[]) {
	let h = 0;
	const read: OutputReaders = {
		stream: vi.fn(async () => headers[Math.min(h++, headers.length - 1)]),
		events: vi.fn(async () => pages.shift() ?? { events: [], next: null })
	};
	return read;
}

describe('loadBuildOutput', () => {
	it.each([[stream('aa')], [null]])('sends the Task name and returns the stream %#', async (answer) => {
		const bodies: unknown[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { buildOutput: answer } }), { status: 200 });
		};
		expect(await loadBuildOutput(fetchFn, NAME)).toEqual(answer);
		expect(bodies).toEqual([{ query: BUILD_OUTPUT_QUERY, variables: { name: NAME } }]);
	});
});

describe('BuildOutput', () => {
	it('says none while Gordon holds no stream', async () => {
		const read = readers([null], []);
		expect(await new BuildOutput(NAME, read).refresh()).toEqual({ kind: 'none' });
		expect(read.stream).toHaveBeenCalledWith(NAME);
		expect(read.events).not.toHaveBeenCalled();
	});

	it('reads every page of events, then only the ones after the last held', async () => {
		const read = readers(
			[stream('aa', { events: 3 }), stream('aa', { events: 4, ended: 'run_finished' })],
			[page(1, 2, '2'), page(3, 3, null), page(4, 4, null)]
		);
		const output = new BuildOutput(NAME, read);
		const first = await output.refresh();
		expect(first.kind === 'run' && first.done).toBe(false);
		expect(vi.mocked(read.events).mock.calls).toEqual([
			['aa', 0],
			['aa', 2]
		]);
		const second = await output.refresh();
		expect(second.kind === 'run' && second.done).toBe(true);
		expect(vi.mocked(read.events).mock.calls.at(-1)).toEqual(['aa', 3]);
		expect(second.kind === 'run' && second.view.held).toBe(4);
	});

	it('starts over when the Task of that name has another UID', async () => {
		const read = readers([stream('aa'), stream('bb')], [page(1, 2, null), page(1, 1, null)]);
		const output = new BuildOutput(NAME, read);
		await output.refresh();
		const again = await output.refresh();
		expect(vi.mocked(read.events).mock.calls.at(-1)).toEqual(['bb', 0]);
		expect(again.kind === 'run' && again.view.header.taskUid).toBe('bb');
		expect(again.kind === 'run' && again.view.held).toBe(1);
	});

	it('stops paging on an empty page that names a next one', async () => {
		const read = readers([stream('aa')], [{ events: [], next: '9' }]);
		await new BuildOutput(NAME, read).refresh();
		expect(read.events).toHaveBeenCalledTimes(1);
	});
});

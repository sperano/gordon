import { describe, expect, it } from 'vitest';
import { entry } from './thread.fixture';
import { liveRuns, placeRuns, type ThreadItem } from './placeruns';

/** An item's id in the assertions: an entry's id, a stream's Task UID, or "waiting:<run>[@<pod>]". */
function itemId(i: ThreadItem): string {
	switch (i.kind) {
		case 'entry':
			return i.entry.id;
		case 'run':
			return i.uid;
		default:
			return `waiting:${i.run}${i.pod === null ? '' : `@${i.pod}`}`;
	}
}

describe('placeRuns', () => {
	const started = (id: number, ref: string) => entry(id, { source: 'gordon', kind: 'run_event', detail: 'started', ref });

	it('puts each run after its start, the n-th stream of a name after its n-th start', () => {
		const entries = [entry(1), started(2, 'impl'), entry(3, { kind: 'run_event', detail: 'queued', ref: 'impl' }), started(4, 'impl'), entry(5)];
		const items = placeRuns(entries, [
			{ taskUid: 'a', runName: 'impl' },
			{ taskUid: 'b', runName: 'impl' }
		]);
		expect(items.map(itemId)).toEqual(['1', 'a', 'b', '5']);
	});

	it('leaves out the run and command events, which the history shows', () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'command', detail: 'start claude-opus' }),
			entry(2, { kind: 'run_event', detail: 'queued', ref: 'impl' }),
			entry(3, { kind: 'run_event', detail: 'failed', ref: 'impl' }),
			entry(4, { kind: 'pr_event', detail: 'opened' }),
			entry(5, { kind: 'subtask_event', detail: 'created' }),
			entry(6, { kind: 'step', detail: 'done' }),
			entry(7, { kind: 'notice', detail: 'started' })
		];
		expect(placeRuns(entries, []).map(itemId)).toEqual(['4', '5', '6', '7']);
	});

	it("leaves out Gordon's start notices and keeps its other notices", () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: '`grdn-1-gordon-impl-opus`' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'failed' }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'pr-open' }),
			entry(4, { kind: 'agent_reply', detail: 'start' }),
			entry(5, { source: 'gordon', kind: 'notice', detail: 'start', body: '[grdn-1-gordon-impl-opus](https://gordon.example/tasks/1)\n' })
		];
		expect(placeRuns(entries, []).map(itemId)).toEqual(['2', '3', '4']);
	});

	it("leaves out Gordon's ask hold and delivered notices and keeps its stalled ask notice", () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'ask-held', body: 'The ask is held: Session s is busy with another turn.' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'ask-delivered', body: 'The ask reached Session s: it is no longer held.' }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'ask-stalled' }),
			entry(4, { kind: 'agent_reply', detail: 'ask-held' })
		];
		expect(placeRuns(entries, []).map(itemId)).toEqual(['3', '4']);
	});

	it("leaves out Gordon's refusal of a start on a task assigned to no agent and keeps its other refusals, a refused do message's included (a former plan's too)", () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'refused no-agent-assignee', body: 'start was refused: no-agent-assignee' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'refused no-agent-label', body: 'start was refused: no-agent-label' }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'unchanged run-active', body: 'start changed nothing: run-active' }),
			entry(4, { kind: 'agent_reply', detail: 'refused no-agent-assignee' }),
			entry(5, { source: 'gordon', kind: 'notice', detail: 'refused no-agent-assignee', body: 'do was refused: no-agent-assignee' }),
			entry(6, { source: 'gordon', kind: 'notice', detail: 'refused no-agent-assignee', body: 'plan was refused: no-agent-assignee' })
		];
		expect(placeRuns(entries, []).map(itemId)).toEqual(['2', '3', '4', '5', '6']);
	});

	it('leaves out verbose, HTML, empty and blank start notices too, with or without a stream', () => {
		const verbose = 'TASK STARTED.\n\n| | |\n|---|---|\n| MODEL | `opus` |\n| EFFORT | `high` |\n| KELOS TASK | `grdn-1-gordon-impl-opus` |';
		const html =
			'<p>THIS IS A JOB FOR A REAL AGENT.</p><table><tbody><tr><td>MODEL</td><td><code>opus</code></td></tr></tbody></table><p><a href="https://gordon.example/tasks/41">grdn-1</a></p>';
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: verbose }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'start', body: html }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'start', body: '<p>GOT IT!</p><p>DISCUSS MODE.</p>' }),
			entry(4, { source: 'gordon', kind: 'notice', detail: 'start', body: '' }),
			entry(5, { source: 'gordon', kind: 'notice', detail: 'start', body: '   ' }),
			entry(6)
		];
		const ids = (items: ReturnType<typeof placeRuns>) => items.map(itemId);
		expect(ids(placeRuns(entries, []))).toEqual(['6']);
		const withStart = [...entries, started(7, 'grdn-1-gordon-impl-opus'), entry(8)];
		expect(ids(placeRuns(withStart, [{ taskUid: 'a', runName: 'grdn-1-gordon-impl-opus' }]))).toEqual(['6', 'a', '8']);
	});

	describe("Gordon's start notice on a pull request", () => {
		const notice = (id: number, run: string, kind = 'agent_reply') =>
			entry(id, {
				source: 'github',
				kind,
				author: 'gordon-cole-ai[bot]',
				body: `MAIN MOVED ON US. TIME TO CATCH UP!\n\n| | |\n|---|---|\n| KELOS TASK | \`${run}\` |\n\nCOFFEE TIME! REPORT TO FOLLOW.`
			});
		const ids = (items: ReturnType<typeof placeRuns>) => items.map(itemId);

		it("shows the run's output in its place when it comes before the run's start", () => {
			const entries = [entry(1), notice(2, 'conflict'), entry(3), started(4, 'conflict'), entry(5)];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'conflict' }]))).toEqual(['1', 'a', '3', '5']);
		});

		it("leaves it out after the run's start, which already shows the output", () => {
			const entries = [entry(1), started(2, 'conflict'), entry(3), notice(4, 'conflict'), entry(5)];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'conflict' }]))).toEqual(['1', 'a', '3', '5']);
		});

		it('pairs the n-th notice of a name with its n-th start', () => {
			const entries = [started(1, 'fix'), entry(2), notice(3, 'fix'), entry(4), started(5, 'fix')];
			const streams = ['a', 'b'].map((taskUid) => ({ taskUid, runName: 'fix' }));
			expect(ids(placeRuns(entries, streams))).toEqual(['a', '2', '4', 'b']);
		});

		it('leaves out a notice of a start past the last stream of its run', () => {
			const entries = [notice(1, 'fix'), started(2, 'fix'), entry(3), notice(4, 'fix'), started(5, 'fix')];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'fix' }]))).toEqual(['a', '3']);
		});

		it("replaces a notice posted with the owner's token, and leaves out another run's", () => {
			const entries = [notice(1, 'fix', 'owner_message'), notice(2, 'other'), entry(3)];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'fix' }]))).toEqual(['a', '3']);
		});

		it('leaves out a notice whose run has no stream on the task', () => {
			expect(ids(placeRuns([notice(1, 'conflict'), started(2, 'conflict'), entry(3)], []))).toEqual(['3']);
		});

		it('keeps a GitHub comment that only looks like a notice without naming a run', () => {
			const lookalike = entry(1, { source: 'github', kind: 'agent_reply', body: 'Done.\n\nCOFFEE TIME! REPORT TO FOLLOW.' });
			expect(ids(placeRuns([lookalike], []))).toEqual(['1']);
		});
	});

	it('leaves out blank messages and reviews, keeps blank notices and task creations', () => {
		const entries = [
			entry(1, { source: 'github', kind: 'review_verdict', author: 'gordon-cole-ai[bot]', detail: 'approve', body: '' }),
			entry(2, { source: 'github', kind: 'agent_reply', author: 'gordon-cole-ai[bot]', body: '\n ' }),
			entry(3, { source: 'github', kind: 'comment', body: '' }),
			entry(4, { kind: 'owner_message', body: ' ' }),
			entry(5, { source: 'github', kind: 'review_verdict', detail: 'approve', body: 'Looks good.' }),
			entry(6, { source: 'gordon', kind: 'notice', detail: 'failed', body: '' }),
			entry(7, { kind: 'task_created', body: '' })
		];
		expect(placeRuns(entries, []).map(itemId)).toEqual(['5', '6', '7']);
	});

	it('puts the runs whose start is not in the transcript and with no creation time after every entry, in order', () => {
		const items = placeRuns([entry(1), started(2, 'other')], [
			{ taskUid: 'a', runName: 'impl' },
			{ taskUid: 'b', runName: 'review' }
		]);
		expect(items.map(itemId)).toEqual(['1', 'a', 'b']);
	});

	describe('a run whose start is not in the transcript, with its creation time', () => {
		const at = (id: number, minute: number, over = {}) =>
			entry(id, { at: `2026-12-06T12:${String(minute).padStart(2, '0')}:00Z`, ...over });
		const created = (taskUid: string, minute: number, runName = 'review') => ({
			taskUid,
			runName,
			createdAt: `2026-12-06T12:${String(minute).padStart(2, '0')}:30Z`
		});

		it('goes before the first entry after it, oldest first', () => {
			const entries = [at(1, 0), at(2, 10), at(3, 20)];
			const items = placeRuns(entries, [created('late', 15), created('early', 5), created('first', 0)]);
			expect(items.map(itemId)).toEqual(['1', 'first', 'early', '2', 'late', '3']);
		});

		it('goes after a run placed at its start before it', () => {
			const entries = [at(1, 0), at(2, 1, { source: 'gordon', kind: 'run_event', detail: 'started', ref: 'impl' }), at(3, 10)];
			const items = placeRuns(entries, [created('review', 5), { taskUid: 'impl', runName: 'impl' }]);
			expect(items.map(itemId)).toEqual(['1', 'impl', 'review', '3']);
		});

		it('follows every entry when created after the last', () => {
			expect(placeRuns([at(1, 0), at(2, 10)], [created('a', 30)]).map(itemId)).toEqual(['1', '2', 'a']);
		});

		it('follows every entry, after the dated ones, when its creation time is unreadable', () => {
			const streams = [{ taskUid: 'bad', runName: 'x', createdAt: 'not a time' }, created('a', 5)];
			expect(placeRuns([at(1, 0), at(2, 10)], streams).map(itemId)).toEqual(['1', 'a', '2', 'bad']);
		});

		it('goes after an entry at the same time as its creation', () => {
			const streams = [{ taskUid: 'a', runName: 'review', createdAt: '2026-12-06T12:05:00Z' }];
			expect(placeRuns([at(1, 0), at(2, 5), at(3, 10)], streams).map(itemId)).toEqual(['1', '2', 'a', '3']);
		});

		it('skips an entry whose time is unreadable', () => {
			const entries = [at(1, 0), entry(2, { at: '' }), at(3, 10)];
			expect(placeRuns(entries, [created('a', 5)]).map(itemId)).toEqual(['1', '2', 'a', '3']);
		});
	});

	it('does not place a run after another kind or detail naming it', () => {
		const items = placeRuns([entry(1, { kind: 'notice', detail: 'started', ref: 'impl' })], [{ taskUid: 'a', runName: 'impl' }]);
		expect(items.map(itemId)).toEqual(['1', 'a']);
	});

	describe('a live run with no stored output yet', () => {
		const live = new Map<string, string | null>([['impl', 'impl-x2k9p']]);

		it('waits at its start, with its pod, in place of its output', () => {
			const entries = [entry(1), started(2, 'impl'), entry(3)];
			expect(placeRuns(entries, [], live).map(itemId)).toEqual(['1', 'waiting:impl@impl-x2k9p', '3']);
			expect(placeRuns(entries, [], new Map([['impl', null]])).map(itemId)).toEqual(['1', 'waiting:impl', '3']);
		});

		it('shows its output once it is stored', () => {
			const entries = [entry(1), started(2, 'impl'), entry(3)];
			expect(placeRuns(entries, [{ taskUid: 'a', runName: 'impl' }], live).map(itemId)).toEqual(['1', 'a', '3']);
		});

		it('places nothing for a run that is not live', () => {
			const entries = [entry(1), started(2, 'review'), entry(3)];
			expect(placeRuns(entries, [], live).map(itemId)).toEqual(['1', '3']);
		});

		it('waits at its last start only, after the output of its earlier ones', () => {
			const entries = [started(1, 'impl'), entry(2), started(3, 'impl'), entry(4), started(5, 'impl')];
			expect(placeRuns(entries, [{ taskUid: 'a', runName: 'impl' }], live).map(itemId)).toEqual([
				'a',
				'2',
				'4',
				'waiting:impl@impl-x2k9p'
			]);
		});

		it('does not wait while a stream of the run is still followed, after an earlier start with none', () => {
			const entries = [started(1, 'impl'), entry(2), started(3, 'impl')];
			expect(placeRuns(entries, [{ taskUid: 'a', runName: 'impl', ended: '' }], live).map(itemId)).toEqual([
				'a',
				'2'
			]);
			expect(placeRuns(entries, [{ taskUid: 'a', runName: 'impl', ended: 'run_finished' }], live).map(itemId)).toEqual(
				['a', '2', 'waiting:impl@impl-x2k9p']
			);
		});

		it("waits in place of Gordon's start notice on a pull request", () => {
			const notice = entry(2, {
				source: 'github',
				kind: 'agent_reply',
				author: 'gordon-cole-ai[bot]',
				body: 'ON IT.\n\n| | |\n|---|---|\n| KELOS TASK | `fix` |\n\nCOFFEE TIME! REPORT TO FOLLOW.'
			});
			const fix = new Map<string, string | null>([['fix', 'fix-abcde']]);
			expect(placeRuns([entry(1), notice, started(3, 'fix'), entry(4)], [], fix).map(itemId)).toEqual([
				'1',
				'waiting:fix@fix-abcde',
				'4'
			]);
		});
	});
});

describe('liveRuns', () => {
	it('names the runs not finished, each with its pod or null', () => {
		const runs = [
			{ name: 'impl', state: 'active', pod: 'impl-x2k9p' },
			{ name: 'fix', state: 'submitting', pod: null },
			{ name: 'old', state: 'finished', pod: 'old-zzzzz' },
			{ name: 'bare', state: 'active' }
		];
		expect([...liveRuns(runs)]).toEqual([
			['impl', 'impl-x2k9p'],
			['fix', null],
			['bare', null]
		]);
	});
});

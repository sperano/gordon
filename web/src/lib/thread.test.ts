import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { entry, stream, thread } from './thread.fixture';
import {
	ballOf,
	loadRunEvents,
	loadSide,
	loadThread,
	MAX_ENTRIES,
	PAGE_LIMIT,
	placeRuns,
	RUN_EVENTS_QUERY,
	SIDE_QUERY,
	statusLabel,
	statusTone,
	TASK_QUERY,
	TRANSCRIPT_QUERY,
	type TaskStatus,
	type TaskSummary
} from './thread';

/** A fetch answering each request with the next of answers (GraphQL data), recording the requests. */
function api(...answers: unknown[]): { fetchFn: Fetch; requests: { query: string; variables: Record<string, unknown> }[] } {
	const requests: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		requests.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data: answers.shift() }), { status: 200 });
	};
	return { fetchFn, requests };
}

/** A build a task's merge started. */
const TASK_BUILD = { id: 'push-0123456789ab-a1b2c3', image: 'gordon', environment: 'hollingsworth', state: 'succeeded', result: null };

function page(from: number, count: number, next: string | null) {
	return { entries: Array.from({ length: count }, (_, i) => entry(from + i)), next };
}

describe('task field list', () => {
	// Every TaskSummary field, named on the first line of the task's
	// selection in both queries the page reads, so a dropped or misspelt
	// one (origin's chip) fails here rather than rendering blank. Keyed by
	// TaskSummary, so a field added to the type and left out of this list
	// fails svelte-check.
	const SUMMARY_FIELDS: Record<keyof TaskSummary, true> = {
		id: true,
		vikunjaId: true,
		project: true,
		title: true,
		status: true,
		mode: true,
		agent: true,
		effort: true,
		local: true,
		manualSteps: true,
		fixSuggestions: true,
		origin: true,
		archived: true,
		createdAt: true,
		updatedAt: true,
		snoozedUntil: true,
		snoozedUntilUnblocked: true,
		openBlockers: true,
		cores: true,
		memory: true,
		autoMerge: true,
		deleted: true,
		priority: true
	};

	it.each([
		['TASK_QUERY', TASK_QUERY],
		['SIDE_QUERY', SIDE_QUERY]
	])('%s selects every summary field', (_name, query) => {
		const line = /task\(id: \$id\) \{\n\s*([^\n]*)\n/.exec(query);
		expect(line).not.toBeNull();
		const fields = line![1].trim().split(/\s+/).sort();
		expect(fields).toEqual(Object.keys(SUMMARY_FIELDS).sort());
	});
});

describe('loadThread', () => {
	it('reads the task with its first transcript page', async () => {
		const t = thread({
			task: { ...thread().task, cores: 'cores-8', memory: null },
			coreChoices: [{ name: 'cores-8', cores: 8 }],
			memoryChoices: [{ name: '16Gi', memory: '16Gi' }],
			runStreams: [stream('aa')],
			builds: [TASK_BUILD],
			ownProposal: { id: '8', state: 'PROPOSED', parent: { id: '3', title: 'Epic' } },
			agentSubtasks: {
				proposals: [{ id: '5', title: 'P5', mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null }],
				wake: { id: '6', members: ['5'] }
			}
		});
		const { entries, truncated, ...side } = t;
		void entries;
		void truncated;
		const { task, ...rest } = side;
		const { fetchFn, requests } = api({ task: { ...task, ...rest, transcript: page(1, 2, null) } });
		expect(await loadThread(fetchFn, '1')).toEqual({ ...t, entries: [entry(1), entry(2)], truncated: false });
		expect(requests).toEqual([{ query: TASK_QUERY, variables: { id: '1' } }]);
	});

	it("asks for each entry's key and the responders the task takes", async () => {
		for (const q of [TASK_QUERY, SIDE_QUERY]) {
			expect(q).toContain('messageModes');
			expect(q).toContain('snoozedUntil snoozedUntilUnblocked openBlockers priority');
			expect(q).toContain('ownProposal { id state parent { id title } }');
			expect(q).toContain('proposals { id title mode state task blockedBy outcome failure }');
			expect(q).toContain('builds { id image environment state result }');
			expect(q).toContain('effort cores memory local');
			expect(q).toContain('coreChoices { name cores }');
			expect(q).toContain('memoryChoices { name memory }');
		}
		for (const q of [TASK_QUERY, TRANSCRIPT_QUERY]) {
			expect(q).toContain('entries { id at source kind author reviewer detail ref body key }');
		}
		const base = thread({ messageModes: ['DO'] });
		const { task, ...rest } = { ...base, task: { ...base.task, priority: 'HIGH' as const } };
		const { entries, truncated, ...side } = rest;
		void entries;
		void truncated;
		const keyed = entry(1, { key: 'command/task/1001/web-k' });
		const got = await loadThread(api({ task: { ...task, ...side, transcript: { entries: [keyed], next: null } } }).fetchFn, '1');
		expect(got?.messageModes).toEqual(['DO']);
		expect(got?.entries[0].key).toBe('command/task/1001/web-k');
		expect(got?.task).toEqual(task);
		expect(got?.task.priority).toBe('HIGH');
	});

	it('reads every further page after the last', async () => {
		const { task, relations, siblings, pullRequests, runs, runStreams } = thread();
		const first = { ...task, relations, siblings, pullRequests, runs, runStreams, transcript: page(1, 2, '2') };
		const { fetchFn, requests } = api(
			{ task: first },
			{ task: { transcript: page(3, 1, '3') } },
			{ task: { transcript: page(4, 1, null) } }
		);
		const got = await loadThread(fetchFn, '1');
		expect(got?.entries.map((e) => e.id)).toEqual(['1', '2', '3', '4']);
		expect(got?.truncated).toBe(false);
		expect(requests.slice(1)).toEqual([
			{ query: TRANSCRIPT_QUERY, variables: { id: '1', after: '2' } },
			{ query: TRANSCRIPT_QUERY, variables: { id: '1', after: '3' } }
		]);
	});

	it('stops at MAX_ENTRIES and says the transcript is longer', async () => {
		const { task, relations, siblings, pullRequests, runs, runStreams } = thread();
		const answers: unknown[] = [
			{ task: { ...task, relations, siblings, pullRequests, runs, runStreams, transcript: page(1, PAGE_LIMIT, 'n') } }
		];
		for (let i = 1; i < MAX_ENTRIES / PAGE_LIMIT; i++) {
			answers.push({ task: { transcript: page(1 + i * PAGE_LIMIT, PAGE_LIMIT, 'n') } });
		}
		const { fetchFn, requests } = api(...answers);
		const got = await loadThread(fetchFn, '1');
		expect(got?.entries).toHaveLength(MAX_ENTRIES);
		expect(got?.truncated).toBe(true);
		expect(requests).toHaveLength(MAX_ENTRIES / PAGE_LIMIT);
	});

	it('answers null for no such task, at first or while paging', async () => {
		expect(await loadThread(api({ task: null }).fetchFn, '9')).toBeNull();
		const { task, relations, siblings, pullRequests, runs, runStreams } = thread();
		const first = { ...task, relations, siblings, pullRequests, runs, runStreams, transcript: page(1, 1, '1') };
		expect(await loadThread(api({ task: first }, { task: null }).fetchFn, '1')).toBeNull();
	});
});

describe('loadSide', () => {
	it('reads what surrounds the thread', async () => {
		const ownProposal = { id: '8', state: 'PROPOSED' as const, parent: { id: '3', title: 'Epic' } };
		const agentSubtasks = { proposals: [], wake: null };
		const { task, relations, siblings, pullRequests, runs, runStreams } = thread({ runStreams: [stream('aa')] });
		const builds = [TASK_BUILD];
		const description = 'Edited *here*';
		const descriptionFormat = 'MARKDOWN' as const;
		const coreChoices = [{ name: 'cores-2', cores: 2 }];
		const memoryChoices = [{ name: '8Gi', memory: '8Gi' }];
		const side = { description, descriptionFormat, relations, siblings, pullRequests, builds, runs, runStreams, agentSubtasks, ownProposal, coreChoices, memoryChoices };
		const { fetchFn, requests } = api({ task: { ...task, ...side } });
		expect(await loadSide(fetchFn, '1')).toEqual({ task, ...side });
		expect(requests).toEqual([{ query: SIDE_QUERY, variables: { id: '1' } }]);
		expect(await loadSide(api({ task: null }).fetchFn, '1')).toBeNull();
	});
});

describe('loadRunEvents', () => {
	it('reads a page after a position, from the first for 0', async () => {
		const answer = { runEvents: { events: [{ pos: '5', event: '{}' }], next: null } };
		const { fetchFn, requests } = api(answer, answer);
		expect(await loadRunEvents(fetchFn, 'aa', 0)).toEqual(answer.runEvents);
		await loadRunEvents(fetchFn, 'aa', 4);
		expect(requests).toEqual([
			{ query: RUN_EVENTS_QUERY, variables: { uid: 'aa', after: null } },
			{ query: RUN_EVENTS_QUERY, variables: { uid: 'aa', after: '4' } }
		]);
	});
});

describe('ballOf', () => {
	it.each([
		['RUNNING', 'agent', 'ball: agent'],
		['QUEUED', 'gordon', 'ball: Gordon (queued)'],
		['WAITING_ON_YOU', 'you', 'ball: you'],
		['REVIEW', 'you', 'ball: you (review)'],
		['READY_TO_MERGE', 'you', 'ball: you (merge)'],
		['BACKLOG', 'nobody', 'ball: nobody (not started)'],
		['DONE', 'nobody', 'ball: nobody (closed)'],
		['WONT_DO', 'nobody', 'ball: nobody (closed)']
	] as [TaskStatus, string, string][])('gives %s to %s', (status, holder, label) => {
		expect(ballOf(status)).toEqual({ holder, label });
	});
});

describe('status names', () => {
	it('writes a status in words and as a tone', () => {
		expect(statusLabel('WAITING_ON_YOU')).toBe('waiting on you');
		expect(statusLabel('WONT_DO')).toBe("won't do");
		expect(statusTone('WAITING_ON_YOU')).toBe('waiting-on-you');
		expect(statusTone('WONT_DO')).toBe('wont-do');
		expect(statusLabel('READY_TO_MERGE')).toBe('ready to merge');
		expect(statusTone('READY_TO_MERGE')).toBe('ready-to-merge');
	});
});

describe('placeRuns', () => {
	const started = (id: number, ref: string) => entry(id, { source: 'gordon', kind: 'run_event', detail: 'started', ref });

	it('puts each run after its start, the n-th stream of a name after its n-th start', () => {
		const entries = [entry(1), started(2, 'impl'), entry(3, { kind: 'run_event', detail: 'queued', ref: 'impl' }), started(4, 'impl'), entry(5)];
		const items = placeRuns(entries, [
			{ taskUid: 'a', runName: 'impl' },
			{ taskUid: 'b', runName: 'impl' }
		]);
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', 'a', 'b', '5']);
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
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['4', '5', '6', '7']);
	});

	it("leaves out Gordon's terse start notices and keeps its other notices", () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: '`grdn-1-gordon-impl-opus`' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'failed' }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'pr-open' }),
			entry(4, { kind: 'agent_reply', detail: 'start' }),
			entry(5, { source: 'gordon', kind: 'notice', detail: 'start', body: '[grdn-1-gordon-impl-opus](https://gordon.example/tasks/1)\n' })
		];
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['2', '3', '4']);
	});

	it('keeps a verbose start notice, whose model and effort the run output does not show', () => {
		const verbose = 'TASK STARTED.\n\n| | |\n|---|---|\n| MODEL | `opus` |\n| EFFORT | `high` |\n| KELOS TASK | `grdn-1-gordon-impl-opus` |';
		const entries = [entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: verbose })];
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1']);
	});

	it('leaves out a terse start notice recorded as HTML and keeps a verbose one', () => {
		const verbose =
			'<p>THIS IS A JOB FOR A REAL AGENT.</p><table><tbody><tr><td>MODEL</td><td><code>opus</code></td></tr></tbody></table><p><a href="https://gordon.example/tasks/41">grdn-1</a></p>';
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: '<p><a href="https://gordon.example/tasks/41">grdn-1</a></p>' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'start', body: '<p><code>grdn-1</code></p>' }),
			entry(3, { source: 'gordon', kind: 'notice', detail: 'start', body: verbose }),
			entry(4, { source: 'gordon', kind: 'notice', detail: 'start', body: '<p>GOT IT!</p><p>DISCUSS MODE.</p>' })
		];
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['3', '4']);
	});

	it('keeps an empty or blank start notice', () => {
		const entries = [
			entry(1, { source: 'gordon', kind: 'notice', detail: 'start', body: '' }),
			entry(2, { source: 'gordon', kind: 'notice', detail: 'start', body: '   ' })
		];
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', '2']);
	});

	describe("Gordon's start notice on a pull request", () => {
		const notice = (id: number, run: string, kind = 'agent_reply') =>
			entry(id, {
				source: 'github',
				kind,
				author: 'gordon-cole-ai[bot]',
				body: `MAIN MOVED ON US. TIME TO CATCH UP!\n\n| | |\n|---|---|\n| KELOS TASK | \`${run}\` |\n\nCOFFEE TIME! REPORT TO FOLLOW.`
			});
		const ids = (items: ReturnType<typeof placeRuns>) => items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid));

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

		it('keeps a notice of a start past the last stream of its run', () => {
			const entries = [notice(1, 'fix'), started(2, 'fix'), entry(3), notice(4, 'fix'), started(5, 'fix')];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'fix' }]))).toEqual(['a', '3', '4']);
		});

		it("replaces a notice posted with the owner's token, and keeps another run's", () => {
			const entries = [notice(1, 'fix', 'owner_message'), notice(2, 'other')];
			expect(ids(placeRuns(entries, [{ taskUid: 'a', runName: 'fix' }]))).toEqual(['a', '2']);
		});

		it('keeps a notice whose run has no stream on the task', () => {
			expect(ids(placeRuns([notice(1, 'conflict'), started(2, 'conflict')], []))).toEqual(['1']);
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
		expect(placeRuns(entries, []).map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['5', '6', '7']);
	});

	it('puts the runs whose start is not in the transcript after every entry, in order', () => {
		const items = placeRuns([entry(1), started(2, 'other')], [
			{ taskUid: 'a', runName: 'impl' },
			{ taskUid: 'b', runName: 'review' }
		]);
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', 'a', 'b']);
	});

	it('does not place a run after another kind or detail naming it', () => {
		const items = placeRuns([entry(1, { kind: 'notice', detail: 'started', ref: 'impl' })], [{ taskUid: 'a', runName: 'impl' }]);
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', 'a']);
	});
});

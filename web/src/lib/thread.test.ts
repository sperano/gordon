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
		openBlockers: true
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
		const t = thread({ runStreams: [stream('aa')] });
		const { entries, truncated, ...side } = t;
		void entries;
		void truncated;
		const { task, ...rest } = side;
		const { fetchFn, requests } = api({ task: { ...task, ...rest, transcript: page(1, 2, null) } });
		expect(await loadThread(fetchFn, '1')).toEqual({ ...t, entries: [entry(1), entry(2)], truncated: false });
		expect(requests).toEqual([{ query: TASK_QUERY, variables: { id: '1' } }]);
	});

	it("asks for each entry's key and the responders the task takes", async () => {
		expect(TASK_QUERY).toContain('messageModes');
		expect(SIDE_QUERY).toContain('messageModes');
		expect(TASK_QUERY).toContain('snoozedUntil snoozedUntilUnblocked openBlockers');
		expect(SIDE_QUERY).toContain('snoozedUntil snoozedUntilUnblocked openBlockers');
		for (const q of [TASK_QUERY, TRANSCRIPT_QUERY]) {
			expect(q).toContain('entries { id at source kind author reviewer detail ref body key }');
		}
		const { task, ...rest } = thread({ messageModes: ['DO'] });
		const { entries, truncated, ...side } = rest;
		void entries;
		void truncated;
		const keyed = entry(1, { key: 'command/task/1001/web-k' });
		const got = await loadThread(api({ task: { ...task, ...side, transcript: { entries: [keyed], next: null } } }).fetchFn, '1');
		expect(got?.messageModes).toEqual(['DO']);
		expect(got?.entries[0].key).toBe('command/task/1001/web-k');
		expect(got?.task).toEqual(task);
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
		const { task, relations, siblings, pullRequests, runs, runStreams } = thread({ runStreams: [stream('aa')] });
		const { fetchFn, requests } = api({ task: { ...task, relations, siblings, pullRequests, runs, runStreams } });
		expect(await loadSide(fetchFn, '1')).toEqual({ task, relations, siblings, pullRequests, runs, runStreams });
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
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', '2', 'a', '3', '4', 'b', '5']);
	});

	it('puts the runs whose start is not in the transcript after every entry, in order', () => {
		const items = placeRuns([entry(1), started(2, 'other')], [
			{ taskUid: 'a', runName: 'impl' },
			{ taskUid: 'b', runName: 'review' }
		]);
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', '2', 'a', 'b']);
	});

	it('does not place a run after another kind or detail naming it', () => {
		const items = placeRuns([entry(1, { kind: 'notice', detail: 'started', ref: 'impl' })], [{ taskUid: 'a', runName: 'impl' }]);
		expect(items.map((i) => (i.kind === 'entry' ? i.entry.id : i.uid))).toEqual(['1', 'a']);
	});
});

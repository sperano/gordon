import { describe, expect, it } from 'vitest';
import { ATTEMPT, entry, runMessage, stream, thread } from './thread.fixture';
import { cursorOf } from './taskstream';
import { ThreadState } from './threadstate.svelte';

/** A defer the test runs by hand. */
function manual() {
	const queued: (() => void)[] = [];
	return { defer: (render: () => void) => queued.push(render), flush: () => queued.splice(0).forEach((r) => r()), queued };
}

describe('ThreadState', () => {
	it('adds new entries only, and says when what surrounds the thread may have changed', () => {
		const s = new ThreadState(thread({ entries: [entry(4)] }));
		expect(s.addEntry(entry(4))).toBe(false);
		expect(s.addEntry(entry(5))).toBe(false);
		expect(s.addEntry(entry(6, { kind: 'run_event' }))).toBe(true);
		expect(s.addEntry(entry(7, { kind: 'pr_event' }))).toBe(true);
		expect(s.addEntry(entry(8, { kind: 'subtask_event' }))).toBe(true);
		expect(s.entries.map((e) => e.id)).toEqual(['4', '5', '6', '7', '8']);
	});

	it('appends a new entry with a lower id than the last held, and makes it the cursor', () => {
		const s = new ThreadState(thread({ entries: [entry(4), entry(9)] }));
		s.addEntry(entry(3));
		expect(s.entries.map((e) => e.id)).toEqual(['4', '9', '3']);
		expect(s.cursor()).toBe(cursorOf(3, new Map()));
	});

	it('ignores a duplicate of any held entry, the initial ones included', () => {
		const s = new ThreadState(thread({ entries: [entry(4), entry(2)] }));
		expect(s.addEntry(entry(4))).toBe(false);
		expect(s.addEntry(entry(2))).toBe(false);
		s.addEntry(entry(6));
		expect(s.addEntry(entry(6))).toBe(false);
		expect(s.entries.map((e) => e.id)).toEqual(['4', '2', '6']);
	});

	it('stops saying the transcript is truncated once the stream brings a later entry', () => {
		const s = new ThreadState(thread({ entries: [entry(4)], truncated: true }));
		s.addEntry(entry(4));
		expect(s.truncated).toBe(true);
		s.addEntry(entry(5));
		expect(s.truncated).toBe(false);
	});

	it('keeps each ask\'s latest draft until its reply entry comes, and ignores one already answered', () => {
		const draft = (key: string, body: string) => ({ key, author: 'claude-opus', body, at: '2026-12-06T12:00:00Z' });
		const s = new ThreadState(thread({ entries: [entry(4, { key: 'ask/s/1' })] }));
		s.setDraft(draft('ask/s/1', 'late'));
		expect(s.drafts).toEqual([]);
		s.setDraft(draft('ask/s/2', 'Fir'));
		s.setDraft(draft('ask/s/3', 'Oth'));
		s.setDraft(draft('ask/s/2', 'First'));
		expect(s.drafts).toEqual([draft('ask/s/2', 'First'), draft('ask/s/3', 'Oth')]);
		s.addEntry(entry(5, { key: 'ask/s/2' }));
		expect(s.drafts).toEqual([draft('ask/s/3', 'Oth')]);
	});

	it('orders the runs by creation and keeps their events across a new header', () => {
		const s = new ThreadState(
			thread({ runStreams: [stream('bb', { createdAt: '2026-12-06T13:00:00Z' }), stream('aa')] })
		);
		expect([...s.runs.keys()]).toEqual(['aa', 'bb']);
		s.addRunEvents('aa', [{ pos: '3', event: JSON.stringify(runMessage(1, 'hi')) }]);
		s.setSide({ ...s.side, runStreams: [stream('aa', { ended: 'run_finished', events: 1 })] });
		const view = s.runs.get('aa');
		expect(view?.header.ended).toBe('run_finished');
		expect(view?.conversationOf(ATTEMPT).events).toHaveLength(1);
		expect(s.position('aa')).toBe(3);
	});

	it('renders streamed run events together, once deferred', () => {
		const { defer, flush, queued } = manual();
		const s = new ThreadState(thread({ runStreams: [stream('aa')] }), defer);
		const before = s.runs.get('aa');
		s.addRunEvent({ taskUid: 'aa', pos: '1', event: runMessage(1, 'one') });
		s.addRunEvent({ taskUid: 'aa', pos: '2', event: runMessage(2, 'two') });
		s.addRunEvent({ taskUid: 'zz', pos: '1', event: runMessage(1, 'unknown run') });
		expect(queued).toHaveLength(1);
		expect(s.runs.get('aa')).toBe(before);
		flush();
		expect(s.runs.get('aa')?.conversationOf(ATTEMPT).events).toHaveLength(2);
		expect([...s.runs.keys()]).toEqual(['aa']);
		s.addRunEvent({ taskUid: 'aa', pos: '3', event: runMessage(3, 'three') });
		expect(queued).toHaveLength(1);
	});

	it('adds a run from its first header', () => {
		const s = new ThreadState(thread());
		s.setRunHeader(stream('aa'));
		expect([...s.runs.keys()]).toEqual(['aa']);
		s.addRunEvents('zz', [{ pos: '1', event: '{}' }]);
		expect(s.position('zz')).toBe(0);
	});

	it('says which ended runs lack events', () => {
		const s = new ThreadState(
			thread({ runStreams: [stream('aa', { ended: 'run_finished', events: 1 }), stream('bb', { events: 1 })] })
		);
		expect(s.incomplete('aa')).toBe(true);
		expect(s.incomplete('bb')).toBe(false); // followed: the stream brings them
		expect(s.incomplete('zz')).toBe(false);
		s.addRunEvents('aa', [{ pos: '9', event: JSON.stringify(runMessage(1, 'x')) }]);
		expect(s.incomplete('aa')).toBe(false);
	});

	it('resumes from the last entry and the followed runs at their positions', () => {
		const s = new ThreadState(
			thread({ entries: [entry(4)], runStreams: [stream('aa', { ended: 'run_finished' }), stream('bb'), stream('cc')] })
		);
		s.addRunEvents('bb', [{ pos: '7', event: JSON.stringify(runMessage(1, 'x')) }]);
		expect(s.cursor()).toBe('4,bb:7,cc:0');
		expect(new ThreadState(thread()).cursor()).toBe('');
	});

	it('replaces the task fields', () => {
		const s = new ThreadState(thread());
		s.setTask({ ...s.task, status: 'REVIEW' });
		expect(s.task.status).toBe('REVIEW');
	});
});

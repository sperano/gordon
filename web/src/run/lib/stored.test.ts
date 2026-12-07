import { describe, expect, it } from 'vitest';
import { ATTEMPT_ID, eventMaker } from '../dev/events';
import { decodeEvent, decodeHeader, StoredRun, type RunStreamData } from './stored';

const make = eventMaker();
const message = (text: string) =>
  make({ kind: 'message', message: { role: 'assistant', type: 'text', text } });

function data(over: Partial<RunStreamData> = {}): RunStreamData {
  return {
    taskUid: 'aa',
    runName: 'vik-1-impl',
    run: '{"key":{"cluster":"c","namespace":"n","taskUID":"aa"},"taskName":"vik-1-impl","phase":"running"}',
    attempts: [JSON.stringify({ id: ATTEMPT_ID, coverage: { state: 'following', lines: 3 } })],
    events: 2,
    dropped: 0,
    sourceDropped: 0,
    ended: '',
    createdAt: '2026-12-06T12:00:00Z',
    updatedAt: '2026-12-06T12:01:00Z',
    ...over,
  };
}

describe('decodeEvent', () => {
  it('reads an event, as an object or as JSON', () => {
    const event = message('hi');
    expect(decodeEvent(event)).toBe(event);
    expect(decodeEvent(JSON.stringify(event))).toEqual(event);
  });

  it.each([
    ['not JSON', '{'],
    ['not an object', '[1]'],
    ['null', null],
    ['no id', { attempt: 'a', kind: 'message', message: {}, source: {} }],
    ['no attempt', { id: 'e', kind: 'message', message: {}, source: {} }],
    ['an unknown kind', { id: 'e', attempt: 'a', kind: 'shout', shout: {}, source: {} }],
    ['no payload', { id: 'e', attempt: 'a', kind: 'tool_call', message: {}, source: {} }],
    ['no source', { id: 'e', attempt: 'a', kind: 'message', message: {} }],
  ])('refuses %s', (_name, value) => {
    expect(decodeEvent(value)).toBeUndefined();
  });
});

describe('decodeHeader', () => {
  it('decodes the run and the attempts, keeping the counts', () => {
    const h = decodeHeader(data({ dropped: 3, sourceDropped: 1, ended: 'run_finished' }));
    expect(h.run?.phase).toBe('running');
    expect(h.attempts.map((a) => a.id)).toEqual([ATTEMPT_ID]);
    expect([h.taskUid, h.runName, h.events, h.dropped, h.sourceDropped, h.ended]).toEqual([
      'aa',
      'vik-1-impl',
      2,
      3,
      1,
      'run_finished',
    ]);
  });

  it('leaves out a run before the first snapshot and attempts it cannot read', () => {
    const h = decodeHeader(
      data({ run: null, attempts: ['{', '{"id":3,"coverage":{}}', '{"id":"x"}', '{"id":"ok","coverage":{}}'] }),
    );
    expect(h.run).toBeUndefined();
    expect(h.attempts.map((a) => a.id)).toEqual(['ok']);
    expect(decodeHeader(data({ run: 'nope' })).run).toBeUndefined();
  });
});

describe('StoredRun', () => {
  it('holds each event once, in position order, in its attempt conversation', () => {
    const run = new StoredRun(decodeHeader(data()));
    const first = message('one');
    const second = message('two');
    run.add(4, first);
    run.add(4, message('again')); // same position: held already
    run.add(3, message('older')); // before the last position: held already
    run.add(9, JSON.stringify(second));
    run.add(10, first); // a repeated id
    const view = run.view();
    expect(run.position).toBe(10);
    expect(view.held).toBe(2);
    expect(view.malformed).toBe(0);
    expect(view.conversationOf(ATTEMPT_ID).events.map((e) => e.id)).toEqual([first.id, second.id]);
    expect(view.conversationOf('other').events).toEqual([]);
  });

  it('counts what it cannot read and leaves it out', () => {
    const run = new StoredRun(decodeHeader(data()));
    run.add(1, '{"kind":"message"}');
    run.add(2, message('ok'));
    expect(run.view().malformed).toBe(1);
    expect(run.view().held).toBe(1);
    expect(run.position).toBe(2);
  });

  it('keeps its view until something changes, and adds to a conversation already built', () => {
    const run = new StoredRun(decodeHeader(data()));
    run.add(1, message('one'));
    const view = run.view();
    expect(view.conversationOf(ATTEMPT_ID).items).toHaveLength(1);
    expect(run.view()).toBe(view);
    run.add(2, message('two'));
    const next = run.view();
    expect(next).not.toBe(view);
    expect(next.conversationOf(ATTEMPT_ID).items).toHaveLength(2);
    run.setHeader(decodeHeader(data({ ended: 'run_finished' })));
    expect(run.view()).not.toBe(next);
    expect(run.view().header.ended).toBe('run_finished');
  });

  it('is complete once it ended and every stored event arrived', () => {
    const run = new StoredRun(decodeHeader(data({ events: 2 })));
    run.add(1, message('one'));
    run.add(2, '{');
    expect(run.complete).toBe(false); // still followed
    run.setHeader(decodeHeader(data({ events: 3, ended: 'run_finished' })));
    expect(run.complete).toBe(false);
    run.add(5, message('three'));
    expect(run.complete).toBe(true);
  });
});

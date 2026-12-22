import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import Transcript from './Transcript.svelte';
import { ATTEMPT_ID, eventMaker, type EventBody } from '../dev/events';
import type { CoverageState, TranscriptEvent } from '../lib/contract';
import { buildConversation } from '../lib/conversation';
import { LIMITS } from '../lib/limits';
import { WINDOW_STEP } from '../lib/window';

const TOTAL = 250;
/** Items from the last window's start: TOTAL - WINDOW_STEP. */
const LAST_START = TOTAL - WINDOW_STEP;

const message = (text: string, type: 'text' | 'reasoning' = 'text'): EventBody => ({
  kind: 'message',
  message: { role: 'assistant', type, text },
});
const NOTICE: EventBody = {
  kind: 'lifecycle',
  lifecycle: { phase: 'runner_notice', subtype: 'hook', detail: 'hook ran' },
};
const THINKING: EventBody = { kind: 'lifecycle', lifecycle: { phase: 'thinking' } };
const FAILED_CALL: EventBody = {
  kind: 'tool_call',
  toolCall: { callId: 'c1', name: 'Bash', input: { command: 'make' } },
};
const FAILED_RESULT: EventBody = {
  kind: 'tool_result',
  toolResult: { callId: 'c1', status: 'error', output: 'boom' },
};

function events(bodies: readonly EventBody[]): TranscriptEvent[] {
  return bodies.map(eventMaker());
}

const steps = (n: number, from = 0) =>
  Array.from({ length: n }, (_, i) => message(`Step ${String(from + i)}`));

type Props = Partial<{
  coverage: CoverageState;
  target: { event: string; focus: boolean } | undefined;
  filter: 'all' | 'tools' | 'errors';
  hideNotices: boolean;
  expandAll: boolean;
  matches: ReadonlySet<string>;
  current: string;
  live: boolean;
  following: boolean;
}>;

function show(evs: readonly TranscriptEvent[], props: Props = {}) {
  return render(Transcript, {
    props: {
      conversation: buildConversation(evs, ATTEMPT_ID),
      coverage: 'ended',
      limits: LIMITS,
      target: undefined,
      ...props,
    },
  });
}

const conversationOf = (evs: readonly TranscriptEvent[]) => buildConversation(evs, ATTEMPT_ID);
const lis = () => [...document.querySelectorAll<HTMLElement>('.items > li')];
const ids = () => lis().map((li) => li.id);
const position = () => document.querySelector('.controls span')?.textContent?.replace(/\s+/g, ' ').trim();
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 0)));

afterEach(() => {
  vi.restoreAllMocks();
});

describe('Transcript items', () => {
  it('lists the items in order, each anchored by its first event', () => {
    const evs = events([message('first'), FAILED_CALL, FAILED_RESULT, message('last')]);
    show(evs);
    // The call and its result are one item, anchored by the call's event.
    expect(ids()).toEqual([evs[0], evs[1], evs[3]].map((e) => `event=${e!.id}`));
    expect(lis().map((li) => li.getAttribute('tabindex'))).toEqual(['-1', '-1', '-1']);
    expect(screen.getByRole('article', { name: 'Tool call Bash' })).toBeTruthy();
    expect(position()).toBe('Items 1–3 of 3');
  });

  it('shows a blank reasoning message nowhere, and a thinking batch only as the last item', () => {
    const evs = events([THINKING, message('', 'reasoning'), message('reply'), THINKING]);
    show(evs);
    expect(ids()).toEqual([`event=${evs[2]!.id}`, `event=${evs[3]!.id}`]);
    expect(position()).toBe('Items 1–2 of 2');
  });

  it('marks the last thinking batch as under way only while the attempt is followed live', () => {
    const evs = events([message('a'), THINKING]);
    const { unmount } = show(evs, { live: true, coverage: 'following' });
    expect(screen.getAllByRole('status')).toHaveLength(1);
    unmount();
    show(evs, { live: true, coverage: 'ended' });
    expect(screen.queryByRole('status')).toBeNull();
  });
});

describe('Transcript empty states', () => {
  it('says there are no events yet, with no position buttons', () => {
    show([]);
    expect(position()).toBe('No events yet.');
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'End' })).toBeNull();
    expect(lis()).toHaveLength(0);
  });

  it('says only empty reasoning summaries remain', () => {
    show(events([message('  ', 'reasoning')]));
    expect(position()).toBe('Only empty reasoning summaries, which are hidden.');
  });

  it('adds the hidden runner notices to empty reasoning summaries', () => {
    show(events([message('', 'reasoning'), NOTICE]), { hideNotices: true });
    expect(position()).toBe('Only empty reasoning summaries and hidden runner notices remain.');
  });

  it('keeps notices out of the empty-reasoning text while they are shown', () => {
    show(events([message('', 'reasoning'), NOTICE]));
    expect(position()).toBe('Items 1–1 of 1');
  });

  it('says only runner notices remain when the reader hid them', () => {
    show(events([NOTICE]), { hideNotices: true });
    expect(position()).toBe('Only runner notices, which are hidden.');
  });

  it('says no item passes the filter', () => {
    show(events([message('hi')]), { filter: 'tools' });
    expect(position()).toBe('No item passes the filter.');
  });

  it('says no item passes the filter when hidden notices meet a filter', () => {
    show(events([NOTICE]), { filter: 'errors', hideNotices: true });
    expect(position()).toBe('No item passes the filter.');
  });
});

describe('Transcript filters and notices', () => {
  it('leaves the runner notices out when asked, but for the target', () => {
    const evs = events([message('a'), NOTICE, message('b')]);
    const { unmount } = show(evs, { hideNotices: true });
    expect(ids()).toEqual([`event=${evs[0]!.id}`, `event=${evs[2]!.id}`]);
    unmount();
    show(evs, { hideNotices: true, target: { event: evs[1]!.id, focus: false } });
    expect(ids()).toEqual(evs.map((e) => `event=${e.id}`));
  });

  it('shows only tool items under the tools filter', () => {
    const evs = events([message('a'), FAILED_CALL, FAILED_RESULT, message('b')]);
    show(evs, { filter: 'tools' });
    expect(ids()).toEqual([`event=${evs[1]!.id}`]);
    expect(position()).toBe('Items 1–1 of 1');
  });

  it('shows only failures under the errors filter', () => {
    const evs = events([
      message('a'),
      { kind: 'error', error: { message: 'bad thing' } },
      FAILED_CALL,
      FAILED_RESULT,
    ]);
    show(evs, { filter: 'errors' });
    expect(ids()).toEqual([`event=${evs[1]!.id}`, `event=${evs[2]!.id}`]);
  });

  it('marks the matches and the current result', () => {
    const evs = events(steps(3));
    show(evs, { matches: new Set([evs[0]!.id, evs[2]!.id]), current: evs[2]!.id });
    expect(lis().map((li) => [li.classList.contains('match'), li.classList.contains('current')])).toEqual([
      [true, false],
      [false, false],
      [true, true],
    ]);
    // The current result is targeted: it is open.
    expect(lis().map((li) => li.classList.contains('targeted'))).toEqual([false, false, true]);
  });

  it('opens collapsible items when expanding all', () => {
    const evs = events([message('think', 'reasoning')]);
    const { unmount } = show(evs);
    expect(document.querySelector<HTMLDetailsElement>('details.reasoning')!.open).toBe(false);
    unmount();
    show(evs, { expandAll: true });
    expect(document.querySelector<HTMLDetailsElement>('details.reasoning')!.open).toBe(true);
  });
});

describe('Transcript windowing', () => {
  const evs = events(steps(TOTAL));
  const last = (n: number) => `Step ${String(n)}`;
  const texts = () => lis().map((li) => li.querySelector('.message p:not(.role)')?.textContent);

  it('opens a finished attempt at its start, with Start disabled', () => {
    show(evs);
    expect(position()).toBe(`Items 1–${String(WINDOW_STEP)} of ${String(TOTAL)}`);
    expect(texts()[0]).toBe('Step 0');
    expect(texts().at(-1)).toBe(last(WINDOW_STEP - 1));
    expect((button('Start') as HTMLButtonElement).disabled).toBe(true);
    expect((button('End') as HTMLButtonElement).disabled).toBe(false);
    expect(screen.queryByRole('button', { name: /Show earlier items/ })).toBeNull();
    expect(button(`Show later items (${String(TOTAL - WINDOW_STEP)} after these)`)).toBeTruthy();
  });

  it('opens a followed attempt at its end', () => {
    show(evs, { coverage: 'following', live: true });
    expect(position()).toBe(`Items ${String(LAST_START + 1)}–${String(TOTAL)} of ${String(TOTAL)}`);
    expect(texts()[0]).toBe(last(LAST_START));
    expect((button('End') as HTMLButtonElement).disabled).toBe(true);
    expect(button(`Show earlier items (${String(LAST_START)} before these)`)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Show later items/ })).toBeNull();
  });

  it('opens a pending attempt at its end', () => {
    show(evs, { coverage: 'pending' });
    expect(position()).toBe(`Items ${String(LAST_START + 1)}–${String(TOTAL)} of ${String(TOTAL)}`);
  });

  it('grows towards the end with the later button', async () => {
    show(evs);
    await fireEvent.click(button('Show later items (150 after these)'));
    expect(position()).toBe('Items 1–200 of 250');
    expect(lis()).toHaveLength(200);
    await fireEvent.click(button('Show later items (50 after these)'));
    expect(position()).toBe('Items 1–250 of 250');
    expect(screen.queryByRole('button', { name: /Show later items/ })).toBeNull();
  });

  it('grows towards the start with the earlier button', async () => {
    show(evs, { coverage: 'pending' });
    await fireEvent.click(button('Show earlier items (150 before these)'));
    expect(position()).toBe('Items 51–250 of 250');
    expect(texts()[0]).toBe(last(50));
  });

  it('jumps to the end and back to the start', async () => {
    show(evs);
    await fireEvent.click(button('End'));
    expect(position()).toBe(`Items ${String(LAST_START + 1)}–${String(TOTAL)} of ${String(TOTAL)}`);
    await fireEvent.click(button('Start'));
    expect(position()).toBe(`Items 1–${String(WINDOW_STEP)} of ${String(TOTAL)}`);
    expect(texts()[0]).toBe('Step 0');
  });

  it('scrolls the end of the list into view when jumping to the end', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    show(evs);
    await fireEvent.click(button('End'));
    await settle();
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'end' });
    expect(scroll.mock.contexts[0]).toBe(document.querySelector('.tail'));
  });

  it('restarts around the first item still shown when the filter changes', async () => {
    const mixed = events([
      ...steps(150),
      ...Array.from({ length: 100 }, (_, i): EventBody => ({
        kind: 'error',
        error: { message: `Err ${String(i)}` },
      })),
    ]);
    const { rerender } = show(mixed, { coverage: 'pending' });
    expect(position()).toBe('Items 151–250 of 250');
    await rerender({ filter: 'errors' });
    expect(position()).toBe('Items 1–100 of 100');
    expect(texts()).toHaveLength(100);
  });
});

describe('Transcript target', () => {
  const evs = events(steps(TOTAL));

  it('shows the window around the target, open and marked, and takes the focus when asked', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    show(evs, { target: { event: evs[200]!.id, focus: true } });
    await settle();
    expect(position()).toBe('Items 151–250 of 250');
    const li = document.getElementById(`event=${evs[200]!.id}`)!;
    expect(li.classList.contains('targeted')).toBe(true);
    expect(lis().filter((l) => l.classList.contains('targeted'))).toEqual([li]);
    expect(document.activeElement).toBe(li);
    expect(scroll).toHaveBeenCalledWith({ block: 'center' });
    expect(scroll.mock.contexts).toContain(li);
  });

  it('leaves the focus where it is when the target does not take it', async () => {
    show(evs, { target: { event: evs[5]!.id, focus: false } });
    await settle();
    expect(position()).toBe('Items 1–100 of 250');
    expect(document.activeElement).toBe(document.body);
    expect(document.getElementById(`event=${evs[5]!.id}`)!.classList.contains('targeted')).toBe(true);
  });

  it('stops following when it shows a target', async () => {
    show(evs, { coverage: 'following', live: true, target: { event: evs[10]!.id, focus: false } });
    await settle();
    expect(position()).toBe('Items 1–100 of 250');
    expect(button('Follow new items').getAttribute('aria-pressed')).toBe('false');
  });

  it('ignores a target that is not in the transcript', async () => {
    show(evs, { target: { event: 'nowhere', focus: true } });
    await settle();
    expect(position()).toBe('Items 1–100 of 250');
    expect(document.activeElement).toBe(document.body);
    expect(lis().some((l) => l.classList.contains('targeted'))).toBe(false);
  });

  it('shows another window for a new target', async () => {
    const { rerender } = show(evs, { target: { event: evs[5]!.id, focus: false } });
    await settle();
    await rerender({ target: { event: evs[240]!.id, focus: false } });
    await settle();
    expect(position()).toBe('Items 151–250 of 250');
  });
});

describe('Transcript following', () => {
  it('offers to follow only a live or unread transcript', () => {
    const { unmount } = show(events(steps(2)), { live: false });
    expect(screen.queryByRole('button', { name: /ollow/ })).toBeNull();
    unmount();
    show(events(steps(2)), { live: true });
    expect(button('Follow new items').getAttribute('aria-pressed')).toBe('false');
  });

  it('follows a followed attempt, and pauses on the button', async () => {
    show(events(steps(3)), { coverage: 'following', live: true });
    const following = button('Following new items');
    expect(following.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(following);
    expect(button('Follow new items').getAttribute('aria-pressed')).toBe('false');
    expect(screen.queryByRole('button', { name: 'Following new items' })).toBeNull();
  });

  it('counts the items that arrive while paused, and follows them on the button', async () => {
    const maker = eventMaker();
    const first = steps(3).map(maker);
    const { rerender } = show(first, { live: true });
    const more = steps(2, 3).map(maker);
    await rerender({ conversation: conversationOf([...first, ...more]) });
    expect(position()).toBe('Items 1–3 of 5');
    await fireEvent.click(button('Follow new items (2 new)'));
    expect(position()).toBe('Items 1–5 of 5');
    expect(button('Following new items').getAttribute('aria-pressed')).toBe('true');
  });

  it('shows the unread count of a finished transcript that grew, with the button', async () => {
    const maker = eventMaker();
    const first = steps(1).map(maker);
    const { rerender } = show(first, { live: false });
    expect(screen.queryByRole('button', { name: /ollow/ })).toBeNull();
    await rerender({ conversation: conversationOf([...first, ...steps(1, 1).map(maker)]) });
    expect(button('Follow new items (1 new)').getAttribute('aria-pressed')).toBe('false');
  });

  it('keeps to the end as items arrive while following', async () => {
    const maker = eventMaker();
    const first = steps(TOTAL).map(maker);
    const { rerender } = show(first, { coverage: 'following', live: true });
    expect(position()).toBe('Items 151–250 of 250');
    await rerender({ conversation: conversationOf([...first, ...steps(5, TOTAL).map(maker)]) });
    expect(position()).toBe('Items 156–255 of 255');
    expect(button('Following new items')).toBeTruthy();
  });

  it('keeps the window in place when items arrive while paused', async () => {
    const maker = eventMaker();
    const first = steps(TOTAL).map(maker);
    const { rerender } = show(first, { live: true });
    await rerender({ conversation: conversationOf([...first, ...steps(5, TOTAL).map(maker)]) });
    expect(position()).toBe('Items 1–100 of 255');
    expect(button('Follow new items (5 new)')).toBeTruthy();
  });

  it('keeps the end of the list scrolled to while following', async () => {
    const evs = events(steps(3));
    show(evs, { coverage: 'following', live: true });
    const scroller = document.querySelector<HTMLElement>('.scroller')!;
    Object.defineProperty(scroller, 'scrollHeight', { configurable: true, value: 1000 });
    await fireEvent.click(button('Following new items'));
    await fireEvent.click(button('Follow new items'));
    expect(scroller.scrollTop).toBe(1000);
  });

  it('stops following when the reader scrolls up away from the end', async () => {
    show(events(steps(3)), { coverage: 'following', live: true });
    const scroller = document.querySelector<HTMLElement>('.scroller')!;
    let top = 900;
    Object.defineProperties(scroller, {
      scrollHeight: { configurable: true, value: 1000 },
      clientHeight: { configurable: true, value: 100 },
      scrollTop: { configurable: true, get: () => top, set: (v: number) => (top = v) },
    });
    // Following scrolled to the end: scrolling there is not the reader leaving.
    await fireEvent.scroll(scroller);
    expect(button('Following new items')).toBeTruthy();
    top = 100;
    await fireEvent.scroll(scroller);
    expect(button('Follow new items').getAttribute('aria-pressed')).toBe('false');
  });

  it('keeps following when the reader scrolls up but stays within reach of the end', async () => {
    show(events(steps(3)), { coverage: 'following', live: true });
    const scroller = document.querySelector<HTMLElement>('.scroller')!;
    let top = 900;
    Object.defineProperties(scroller, {
      scrollHeight: { configurable: true, value: 1000 },
      clientHeight: { configurable: true, value: 100 },
      scrollTop: { configurable: true, get: () => top, set: (v: number) => (top = v) },
    });
    await fireEvent.scroll(scroller);
    top = 860;
    await fireEvent.scroll(scroller);
    expect(button('Following new items')).toBeTruthy();
  });
});

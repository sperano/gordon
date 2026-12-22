import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi, type Mock } from 'vitest';
import EventList from './EventList.svelte';
import { ATTEMPT_ID, eventMaker, type EventBody } from '../dev/events';
import type { CoverageState, TranscriptEvent } from '../lib/contract';
import { buildConversation } from '../lib/conversation';
import { PAGE_ROWS } from '../lib/inspector';
import { WINDOW_STEP } from '../lib/window';

const TOTAL = 250;
const LAST_START = TOTAL - WINDOW_STEP;

const message = (text: string): EventBody => ({
  kind: 'message',
  message: { role: 'assistant', type: 'text', text },
});
const steps = (n: number, from = 0) =>
  Array.from({ length: n }, (_, i) => message(`Step ${String(from + i)}`));
const bodies = (list: readonly EventBody[]): TranscriptEvent[] => list.map(eventMaker());
const rowId = (e: TranscriptEvent) => `inspect-${e.id}`;

type Props = Partial<{
  coverage: CoverageState;
  selected: string | undefined;
  matches: ReadonlySet<string>;
  focusOnMount: boolean;
  onselect: Mock<(id: string) => void>;
  onopen: () => void;
}>;

function show(evs: readonly TranscriptEvent[], props: Props = {}) {
  const onselect = vi.fn<(id: string) => void>();
  const result = render(EventList, {
    props: {
      conversation: buildConversation(evs, ATTEMPT_ID),
      events: evs,
      coverage: 'ended',
      selected: undefined,
      onselect,
      ...props,
    },
  });
  return { ...result, onselect: props.onselect ?? onselect };
}

const rows = () => [...document.querySelectorAll<HTMLElement>('[role=option]')];
const listbox = () => screen.getByRole('listbox', { name: 'Events of this attempt' });
const position = () => document.querySelector('.position')?.textContent?.replace(/\s+/g, ' ').trim();
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const cells = (row: HTMLElement) => ({
  line: row.querySelector('.line')?.textContent,
  time: row.querySelector('.time')?.textContent,
  kind: row.querySelector('.kind')?.textContent,
  summary: row.querySelector('.summary')?.textContent,
  status: row.querySelector('.status')?.textContent,
});
const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 0)));

afterEach(() => {
  vi.restoreAllMocks();
});

describe('EventList rows', () => {
  it('lists one row per event with its line, kind and summary', () => {
    const evs = bodies([
      message('hello\nsecond line'),
      { kind: 'error', error: { message: 'it broke' } },
      { kind: 'edit', edit: { path: 'a.go', change: 'update' } },
    ]);
    show(evs);
    expect(rows().map((r) => r.id)).toEqual(evs.map(rowId));
    expect(rows().map((r) => r.dataset.event)).toEqual(evs.map((e) => e.id));
    expect(rows().map((r) => [cells(r).line, cells(r).kind, cells(r).summary])).toEqual([
      ['1', 'Message', 'Assistant: hello'],
      ['2', 'Error', 'it broke'],
      ['3', 'Edit', 'Updated a.go'],
    ]);
    expect(position()).toBe('Events 1–3 of 3');
  });

  it('writes the part after the line when the event is not its first part', () => {
    const base = [message('a'), message('b')].map(eventMaker());
    const evs = [base[0]!, { ...base[1]!, source: { line: 2, part: 3 } }];
    show(evs);
    expect(rows().map((r) => cells(r).line)).toEqual(['1', '2.3']);
  });

  it('shows the time of day of the log time, else the runner time, else none', () => {
    const base = [message('a'), message('b'), message('c')].map(eventMaker());
    const evs = [
      { ...base[0]!, source: { line: 1, part: 0, logTime: '2026-12-06T12:34:56.789Z', runnerTime: '2026-12-06T01:02:03Z' } },
      { ...base[1]!, source: { line: 2, part: 0, runnerTime: '2026-12-06T09:08:07Z' } },
      base[2]!,
    ];
    show(evs);
    expect(rows().map((r) => cells(r).time)).toEqual(['12:34:56', '09:08:07', '']);
    expect(
      [...document.querySelectorAll('time')].map((t) => t.getAttribute('datetime')),
    ).toEqual(['2026-12-06T12:34:56.789Z', '2026-12-06T09:08:07Z', null]);
  });

  it('shows the status of a call and marks a failed one', () => {
    const evs = bodies([
      { kind: 'tool_call', toolCall: { callId: 'c1', name: 'Bash', input: { command: 'make' } } },
      { kind: 'tool_result', toolResult: { callId: 'c1', status: 'error', exitCode: 2, output: 'boom' } },
      { kind: 'tool_call', toolCall: { callId: 'c2', name: 'Bash', input: { command: 'ls' } } },
      message('plain'),
    ]);
    show(evs);
    expect(rows().map((r) => [cells(r).kind, cells(r).summary, cells(r).status])).toEqual([
      ['Tool call', 'Bash make', 'error, exit 2'],
      ['Tool result', 'Bash: boom', 'error, exit 2'],
      ['Tool call', 'Bash ls', 'no result'],
      ['Message', 'Assistant: plain', undefined],
    ]);
    expect(rows().map((r) => r.classList.contains('failed'))).toEqual([true, true, false, false]);
  });

  it('shows an unanswered call as running while the attempt is followed', () => {
    const evs = bodies([
      { kind: 'tool_call', toolCall: { callId: 'c2', name: 'Bash', input: { command: 'ls' } } },
    ]);
    show(evs, { coverage: 'following' });
    expect(cells(rows()[0]!).status).toBe('running');
  });

  it('marks the matches and says so to a screen reader', () => {
    const evs = steps(3).map(eventMaker());
    show(evs, { matches: new Set([evs[1]!.id]) });
    expect(rows().map((r) => r.classList.contains('match'))).toEqual([false, true, false]);
    expect(rows().map((r) => r.querySelector('.visually-hidden')?.textContent)).toEqual([
      undefined,
      ', matches the search',
      undefined,
    ]);
  });

  it('marks only the selected row as selected, and points the listbox at it', () => {
    const evs = steps(3).map(eventMaker());
    show(evs, { selected: evs[2]!.id });
    expect(rows().map((r) => r.getAttribute('aria-selected'))).toEqual(['false', 'false', 'true']);
    expect(listbox().getAttribute('aria-activedescendant')).toBe(rowId(evs[2]!));
  });

  it('points the listbox at nothing when the selected event is not listed', () => {
    const evs = steps(3).map(eventMaker());
    show(evs, { selected: 'elsewhere' });
    expect(rows().map((r) => r.getAttribute('aria-selected'))).toEqual(['false', 'false', 'false']);
    expect(listbox().hasAttribute('aria-activedescendant')).toBe(false);
  });

  it('says there are no events yet', () => {
    show([]);
    expect(position()).toBe('No events yet.');
    expect(rows()).toHaveLength(0);
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('EventList windowing', () => {
  const evs = steps(TOTAL).map(eventMaker());
  const summaries = () => rows().map((r) => cells(r).summary);

  it('opens a finished attempt at its start', () => {
    show(evs);
    expect(position()).toBe('Events 1–100 of 250');
    expect(summaries()[0]).toBe('Assistant: Step 0');
    expect(summaries().at(-1)).toBe('Assistant: Step 99');
    expect(screen.queryByRole('button', { name: /Show earlier events/ })).toBeNull();
    expect(button('Show later events (150 after these)')).toBeTruthy();
  });

  it.each<CoverageState>(['following', 'pending'])('opens a %s attempt at its end', (coverage) => {
    show(evs, { coverage });
    expect(position()).toBe('Events 151–250 of 250');
    expect(summaries()[0]).toBe(`Assistant: Step ${String(LAST_START)}`);
    expect(button('Show earlier events (150 before these)')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Show later events/ })).toBeNull();
  });

  it('opens around the selected event, taking the focus', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    show(evs, { selected: evs[200]!.id });
    await settle();
    expect(position()).toBe('Events 151–250 of 250');
    expect(document.activeElement).toBe(listbox());
    expect(listbox().getAttribute('aria-activedescendant')).toBe(rowId(evs[200]!));
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'center' });
    expect(scroll.mock.contexts[0]).toBe(document.getElementById(rowId(evs[200]!)));
  });

  it('leaves the focus alone when asked, still showing the selected row', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    show(evs, { selected: evs[200]!.id, focusOnMount: false });
    await settle();
    expect(document.activeElement).toBe(document.body);
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'center' });
  });

  it('grows towards the end with the later button', async () => {
    show(evs);
    await fireEvent.click(button('Show later events (150 after these)'));
    expect(position()).toBe('Events 1–200 of 250');
    await fireEvent.click(button('Show later events (50 after these)'));
    expect(position()).toBe('Events 1–250 of 250');
    expect(screen.queryByRole('button', { name: /Show later events/ })).toBeNull();
  });

  it('grows towards the start with the earlier button', async () => {
    show(evs, { coverage: 'pending' });
    await fireEvent.click(button('Show earlier events (150 before these)'));
    expect(position()).toBe('Events 51–250 of 250');
    expect(summaries()[0]).toBe('Assistant: Step 50');
  });

  it('keeps the window in place when events arrive after a reader paused before the end', async () => {
    const maker = eventMaker();
    const first = steps(TOTAL).map(maker);
    const { rerender } = show(first);
    const all = [...first, ...steps(5, TOTAL).map(maker)];
    await rerender({ conversation: buildConversation(all, ATTEMPT_ID), events: all });
    expect(position()).toBe('Events 1–100 of 255');
  });

  it('extends the window to the new end as events arrive when it shows the end', async () => {
    const maker = eventMaker();
    const first = steps(TOTAL).map(maker);
    const { rerender } = show(first, { coverage: 'following' });
    const all = [...first, ...steps(5, TOTAL).map(maker)];
    await rerender({ conversation: buildConversation(all, ATTEMPT_ID), events: all });
    expect(position()).toBe('Events 151–255 of 255');
  });
});

describe('EventList selection', () => {
  const evs = steps(TOTAL).map(eventMaker());
  const press = (key: string) => fireEvent.keyDown(listbox(), { key });

  it('selects the clicked row and focuses the list', async () => {
    const { onselect } = show(evs.slice(0, 3));
    await fireEvent.click(rows()[1]!.querySelector('.summary')!);
    expect(onselect).toHaveBeenCalledExactlyOnceWith(evs[1]!.id);
    expect(document.activeElement).toBe(listbox());
  });

  it('selects nothing for a click outside any row', async () => {
    const { onselect } = show(evs.slice(0, 3));
    await fireEvent.click(listbox());
    expect(onselect).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(listbox());
  });

  it('scrolls the clicked row into view at the nearest edge', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    show(evs.slice(0, 3));
    await fireEvent.click(rows()[2]!);
    await settle();
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'nearest' });
    expect(scroll.mock.contexts[0]).toBe(rows()[2]);
  });

  it('starts at the first row on ArrowDown and the last on ArrowUp when none is selected', async () => {
    const { onselect } = show(evs.slice(0, 3));
    await press('ArrowDown');
    await press('ArrowUp');
    expect(onselect.mock.calls).toEqual([[evs[0]!.id], [evs[2]!.id]]);
  });

  it('moves from the selected row by one, a page, or to either end', async () => {
    // More than a page from the first row, so PageUp is told from Home.
    const from = PAGE_ROWS + 10;
    const { onselect } = show(evs, { selected: evs[from]!.id, focusOnMount: false });
    for (const key of ['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', 'End', 'Home']) await press(key);
    expect(onselect.mock.calls.map(([id]) => id)).toEqual([
      evs[from + 1]!.id,
      evs[from - 1]!.id,
      evs[from + PAGE_ROWS]!.id,
      evs[from - PAGE_ROWS]!.id,
      evs[TOTAL - 1]!.id,
      evs[0]!.id,
    ]);
  });

  it('does not move past the first or last row', async () => {
    const { onselect, rerender } = show(evs.slice(0, 3), { selected: evs[0]!.id });
    await press('ArrowUp');
    await rerender({ selected: evs[2]!.id });
    await press('ArrowDown');
    expect(onselect.mock.calls).toEqual([[evs[0]!.id], [evs[2]!.id]]);
  });

  it('grows the window to show a row it moves to beyond the window', async () => {
    const { onselect, rerender } = show(evs, { selected: evs[100]!.id, focusOnMount: false });
    expect(position()).toBe('Events 51–150 of 250');
    await rerender({ selected: evs[149]!.id });
    expect(position()).toBe('Events 51–150 of 250');
    await press('ArrowDown');
    expect(onselect).toHaveBeenCalledExactlyOnceWith(evs[150]!.id);
    expect(position()).toBe('Events 51–250 of 250');
  });

  it('jumps the window to the end on End', async () => {
    show(evs, { selected: evs[0]!.id, focusOnMount: false });
    await press('End');
    expect(position()).toBe('Events 151–250 of 250');
  });

  it('ignores other keys', async () => {
    const { onselect } = show(evs.slice(0, 3), { selected: evs[0]!.id, focusOnMount: false });
    const unhandled = new KeyboardEvent('keydown', { key: 'a', bubbles: true, cancelable: true });
    listbox().dispatchEvent(unhandled);
    await press('Tab');
    expect(onselect).not.toHaveBeenCalled();
    expect(unhandled.defaultPrevented).toBe(false);
  });

  it('does nothing on an arrow key in an empty list', async () => {
    const { onselect } = show([]);
    await press('ArrowDown');
    expect(onselect).not.toHaveBeenCalled();
  });

  it('opens the detail on Enter with a row selected, without selecting', async () => {
    const onopen = vi.fn<() => void>();
    const { onselect } = show(evs.slice(0, 3), { selected: evs[1]!.id, focusOnMount: false, onopen });
    const enter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    listbox().dispatchEvent(enter);
    expect(onopen).toHaveBeenCalledOnce();
    expect(enter.defaultPrevented).toBe(true);
    expect(onselect).not.toHaveBeenCalled();
  });

  it('leaves Enter alone with no row selected', async () => {
    const onopen = vi.fn<() => void>();
    show(evs.slice(0, 3), { onopen });
    const enter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    listbox().dispatchEvent(enter);
    expect(onopen).not.toHaveBeenCalled();
    expect(enter.defaultPrevented).toBe(false);
  });

  it('takes Enter with no onopen given', async () => {
    show(evs.slice(0, 3), { selected: evs[1]!.id, focusOnMount: false });
    const enter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    listbox().dispatchEvent(enter);
    expect(enter.defaultPrevented).toBe(true);
  });

  it('reveals an event selected elsewhere, without taking the focus', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    const { rerender } = show(evs, { focusOnMount: false });
    expect(position()).toBe('Events 1–100 of 250');
    await rerender({ selected: evs[220]!.id });
    await settle();
    expect(position()).toBe('Events 151–250 of 250');
    expect(listbox().getAttribute('aria-activedescendant')).toBe(rowId(evs[220]!));
    expect(document.activeElement).toBe(document.body);
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'center' });
  });

  it('does not reveal again an event the list selected itself', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    const { rerender } = show(evs.slice(0, 3));
    await fireEvent.click(rows()[1]!);
    await rerender({ selected: evs[1]!.id });
    await settle();
    expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: 'nearest' });
  });

  it('selects nothing and scrolls nowhere when the selection is not listed', async () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
    const { rerender } = show(evs.slice(0, 3));
    await rerender({ selected: 'not-listed' });
    await settle();
    expect(scroll).not.toHaveBeenCalled();
    expect(rows().map((r) => r.getAttribute('aria-selected'))).toEqual(['false', 'false', 'false']);
  });
});

import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import MemoryMeter from './MemoryMeter.svelte';
import Transcript from './Transcript.svelte';
import { ATTEMPT_ID, eventMaker, type EventBody } from '../dev/events';
import type { Memory, TranscriptEvent } from '../lib/contract';
import { buildConversation, isMemorySample, type MemorySampleEvent } from '../lib/conversation';
import { LIMITS } from '../lib/limits';

const MIB = 1024 * 1024;

const FULL: Memory = {
  currentBytes: 1082 * MIB,
  maxBytes: 8192 * MIB,
  anonBytes: 389 * MIB,
  fileBytes: 690 * MIB,
  shmemBytes: 0,
  top: [
    { pid: 79, name: 'claude', rssBytes: 264 * MIB },
    { pid: 80, name: 'python3', rssBytes: 12 * MIB },
  ],
};

const sampleBody = (memory: Memory): EventBody => ({
  kind: 'lifecycle',
  lifecycle: { phase: 'memory_sample', memory },
});
const say = (text: string): EventBody => ({
  kind: 'message',
  message: { role: 'assistant', type: 'text', text },
});

function sampleEvent(memory: Memory, logTime?: string): MemorySampleEvent {
  const ev = eventMaker()(sampleBody(memory));
  const withTime = logTime === undefined ? ev : { ...ev, source: { ...ev.source, logTime } };
  if (!isMemorySample(withTime)) throw new Error('not a memory sample');
  return withTime;
}

function events(bodies: readonly EventBody[]): TranscriptEvent[] {
  return bodies.map(eventMaker());
}

const meter = () => screen.getByRole('meter', { name: 'Memory in use' });

describe('MemoryMeter', () => {
  it('shows the memory in use of the limit, its percentage, time and breakdown', () => {
    render(MemoryMeter, { props: { event: sampleEvent(FULL, '2027-01-01T07:48:01Z') } });
    expect(meter().getAttribute('aria-valuenow')).toBe(String(1082 * MIB));
    expect(meter().getAttribute('aria-valuemax')).toBe(String(8192 * MIB));
    expect(meter().getAttribute('aria-valuetext')).toBe('1.1 GiB of 8 GiB, 13%');
    expect(screen.getByText('1.1 GiB of 8 GiB')).toBeTruthy();
    expect(screen.getByText('13%')).toBeTruthy();
    expect(screen.getByText('Jan 1, 2027, 07:48 UTC').getAttribute('datetime')).toBe('2027-01-01T07:48:01Z');
    const legend = screen.getByRole('list', { name: 'Memory by kind' });
    expect(within(legend).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'anon 389 MiB',
      'file 690 MiB',
      'other 3 MiB',
    ]);
    const widths = [...meter().querySelectorAll<HTMLElement>('.segment')].map((s) => s.style.width);
    // jsdom keeps six significant digits of a width.
    expect(widths).toEqual(['4.74854%', '8.42285%', '0.0366211%']);
  });

  it('lists the top processes in a collapsed section', () => {
    const { container } = render(MemoryMeter, { props: { event: sampleEvent(FULL) } });
    const details = container.querySelector('details');
    expect(details?.open).toBe(false);
    expect(details?.querySelector('summary')?.textContent).toBe('Top processes (2)');
    const rows = [...(details?.querySelectorAll('li') ?? [])].map((li) =>
      [...li.querySelectorAll('.name, .pid, .rss')].map((s) => s.textContent),
    );
    expect(rows).toEqual([
      ['claude', 'pid 79', '264 MiB'],
      ['python3', 'pid 80', '12 MiB'],
    ]);
    const bar = details?.querySelector<HTMLElement>('.process');
    expect(bar?.style.width).toBe('3.22266%');
  });

  it('says an unlimited sample has no limit, with no percentage, breakdown, time or processes', () => {
    const { container } = render(MemoryMeter, {
      props: { event: sampleEvent({ currentBytes: 11 * MIB, top: [] }) },
    });
    expect(meter().getAttribute('aria-valuetext')).toBe('11 MiB of no limit');
    expect(container.querySelector('.percent')).toBeNull();
    expect(container.querySelector('.legend')).toBeNull();
    expect(container.querySelector('time')).toBeNull();
    expect(container.querySelector('details')).toBeNull();
    expect(meter().querySelector<HTMLElement>('.segment.used')?.style.width).toBe('100%');
  });
});

function showTranscript(evs: readonly TranscriptEvent[]) {
  return render(Transcript, {
    props: {
      conversation: buildConversation(evs, ATTEMPT_ID),
      coverage: 'following',
      limits: LIMITS,
      target: undefined,
      live: true,
    },
  });
}

describe('Transcript memory meter', () => {
  it('shows one meter below the items, for the latest sample, and no sample as an item', () => {
    const evs = events([
      sampleBody({ ...FULL, currentBytes: 100 * MIB }),
      say('working'),
      sampleBody(FULL),
    ]);
    const { container } = showTranscript(evs);
    expect(container.querySelectorAll('[role="meter"]').length).toBe(1);
    expect(container.querySelector('footer.memory [role="meter"]')).toBe(meter());
    expect(meter().getAttribute('aria-valuenow')).toBe(String(1082 * MIB));
    expect([...container.querySelectorAll('.items > li')].map((li) => li.id)).toEqual([`event=${evs[1]!.id}`]);
  });

  it('keeps a live thinking batch under way when a sample follows it', () => {
    const thinking: EventBody = { kind: 'lifecycle', lifecycle: { phase: 'thinking' } };
    const { container } = showTranscript(events([say('working'), thinking, sampleBody(FULL)]));
    const status = screen.getByRole('status');
    expect(status.classList.contains('thinking')).toBe(true);
    expect(status.querySelector('.dots')).not.toBeNull();
    expect(container.querySelectorAll('.items > li')).toHaveLength(2);
  });

  it('updates the meter in place when a newer sample arrives', async () => {
    const make = eventMaker();
    const first = [make(say('working')), make(sampleBody({ ...FULL, currentBytes: 100 * MIB }))];
    const { rerender } = showTranscript(first);
    const shown = meter();
    expect(shown.getAttribute('aria-valuenow')).toBe(String(100 * MIB));
    const next = [...first, make(say('more')), make(sampleBody(FULL))];
    await rerender({ conversation: buildConversation(next, ATTEMPT_ID) });
    expect(meter()).toBe(shown);
    expect(meter().getAttribute('aria-valuenow')).toBe(String(1082 * MIB));
  });

  it('shows no meter before the first sample', () => {
    const { container } = showTranscript(events([say('working')]));
    expect(container.querySelector('[role="meter"]')).toBeNull();
    expect(container.querySelector('footer.memory')).toBeNull();
  });

  it('says why the list is empty when it holds only samples', () => {
    const { container } = showTranscript(events([sampleBody(FULL)]));
    expect(container.querySelector('.controls span')?.textContent?.trim()).toBe('Only memory samples, shown below.');
    expect(meter()).toBeTruthy();
  });
});

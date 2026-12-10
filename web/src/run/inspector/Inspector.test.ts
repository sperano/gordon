import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import RunOutput from '../RunOutput.svelte';
import { ATTEMPT_ID, eventMaker, type EventBody } from '../dev/events';
import { FIXTURE_RUNS, findFixture } from '../dev/fixtures';
import type { TranscriptEvent } from '../lib/contract';
import { PAGE_ROWS } from '../lib/inspector';
import { decodeHeader, StoredRun, type RunStreamData } from '../lib/stored';
import { WINDOW_STEP } from '../lib/window';

interface AttemptOver {
  readonly nodeName?: string;
  readonly coverage?: Record<string, unknown>;
}

function attemptJSON(id: string, over: AttemptOver = {}): string {
  const [podUID = '', container = ''] = id.split('.');
  return JSON.stringify({
    id,
    key: { podUID, container, restart: 0 },
    podName: 'pod-x7k2p',
    runner: { kind: 'claude-code' },
    container: { state: 'terminated', exitCode: 0 },
    coverage: { state: 'ended', lines: 3, gaps: 0, truncatedLines: 0, ...over.coverage },
    ...(over.nodeName === undefined ? {} : { nodeName: over.nodeName }),
  });
}

const RUN = JSON.stringify({
  key: { cluster: 'home', namespace: 'kelos-agents', taskUID: 'aa' },
  taskName: 'vik-1-impl-snapshot',
  phase: 'succeeded',
});

function header(over: Partial<RunStreamData> = {}): RunStreamData {
  return {
    taskUid: 'aa',
    runName: 'vik-1-impl',
    run: null,
    attempts: [],
    events: 0,
    dropped: 0,
    sourceDropped: 0,
    ended: 'run_finished',
    createdAt: '2026-12-06T12:00:00Z',
    updatedAt: '2026-12-06T12:00:00Z',
    ...over,
  };
}

/** Renders events in the run view, switched to the inspector. */
async function inspect(
  events: readonly TranscriptEvent[],
  over: Partial<RunStreamData> = {},
  attempt: AttemptOver = {},
) {
  const id = events[0]?.attempt ?? ATTEMPT_ID;
  const run = new StoredRun(
    decodeHeader(header({ attempts: [attemptJSON(id, attempt)], events: events.length, ...over })),
  );
  events.forEach((e, i) => {
    run.add(i + 1, e);
  });
  const result = render(RunOutput, { view: run.view(), live: false });
  await fireEvent.click(screen.getByRole('button', { name: 'Inspector' }));
  return result;
}

const withBodies = (bodies: readonly EventBody[]) => bodies.map(eventMaker());
const rows = () => [...document.querySelectorAll<HTMLElement>('[role=listbox] [role=option]')];
const listbox = () => screen.getByRole('listbox');
const selectedRow = () => rows().find((r) => r.getAttribute('aria-selected') === 'true');
const detail = () => screen.getByRole('region', { name: 'Event detail' });
const facts = (root: HTMLElement) =>
  Object.fromEntries(
    [...root.querySelectorAll('.context dt')].map((dt) => [
      dt.textContent.trim(),
      dt.nextElementSibling?.textContent.replace(/\s+/g, ' ').trim(),
    ]),
  );

const message = (text: string): EventBody => ({
  kind: 'message',
  message: { role: 'assistant', type: 'text', text },
});
const BASH: EventBody = {
  kind: 'tool_call',
  toolCall: { callId: 'c1', name: 'Bash', input: { command: 'make' } },
};

describe('RunOutput views', () => {
  it('shows the conversation first, and the inspector when chosen', async () => {
    const run = new StoredRun(decodeHeader(header({ attempts: [attemptJSON(ATTEMPT_ID)], events: 1 })));
    run.add(1, withBodies([message('hello')])[0]);
    render(RunOutput, { view: run.view(), live: false });
    const views = within(screen.getByRole('group', { name: 'View' })).getAllByRole('button');
    expect(views.map((b) => [b.textContent, b.getAttribute('aria-pressed')])).toEqual([
      ['Conversation', 'true'],
      ['Inspector', 'false'],
    ]);
    expect(screen.queryByRole('listbox')).toBeNull();
    await fireEvent.click(views[1]!);
    expect(views[1]!.getAttribute('aria-pressed')).toBe('true');
    expect(rows().map((r) => r.querySelector('.summary')?.textContent)).toEqual(['Assistant: hello']);
    await fireEvent.click(views[0]!);
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.getByText('hello')).toBeTruthy();
  });
});

describe('Inspector over the runner fixtures', () => {
  it.each(FIXTURE_RUNS.map((f) => [`${f.adapter}/${f.scenario}`, f] as const))(
    'lists every event of %s',
    async (_name, fixture) => {
      const { container } = await inspect(fixture.events);
      expect(rows()).toHaveLength(Math.min(fixture.events.length, WINDOW_STEP));
      expect(container.querySelector('.event-list .position')?.textContent).toContain(
        `of ${fixture.events.length.toLocaleString('en-US')}`,
      );
      expect(container.querySelector('script, iframe, object, embed, form')).toBeNull();
    },
  );

  it('shows the runner, model and session usage the log reported', async () => {
    const { container } = await inspect(findFixture('claude', 'session-basic').events);
    const f = facts(container);
    expect(f.Runner).toBe('Claude Code 2.1.296');
    expect(f.Model).toBe('claude-opus-5-5');
    expect(container.querySelector('[aria-label="Session usage"]')?.textContent).toContain('48,384 cache read');
  });

  it('expands a failed command with its status and related result', async () => {
    const { events } = findFixture('claude', 'tool-failures');
    await inspect(events);
    const failed = rows().find((r) => r.classList.contains('failed') && r.textContent.includes('Tool call'));
    if (!failed) throw new Error('no failed call');
    await fireEvent.click(failed);
    expect(failed.getAttribute('aria-selected')).toBe('true');
    expect(detail().querySelector('.tool .status')?.textContent).toBe('error');
    const related = within(detail()).getByRole('region', { name: 'Related events' });
    expect([...related.querySelectorAll('.relation')].map((r) => r.textContent)).toContain('Result');
  });
});

describe('Inspector keyboard', () => {
  const EVENTS = 3 * WINDOW_STEP;
  const steps = withBodies(Array.from({ length: EVENTS }, (_, i) => message(`Step ${String(i)}`)));
  const selectedText = () => selectedRow()?.textContent ?? '';

  it('moves the selection with the arrows, pages and ends, and shows it', async () => {
    await inspect(steps);
    await fireEvent.keyDown(listbox(), { key: 'ArrowDown' });
    expect(selectedText()).toContain('Step 0');
    expect(listbox().getAttribute('aria-activedescendant')).toBe(selectedRow()?.id);
    for (const key of ['ArrowDown', 'ArrowDown', 'ArrowUp']) await fireEvent.keyDown(listbox(), { key });
    expect(selectedText()).toContain('Step 1');
    await fireEvent.keyDown(listbox(), { key: 'PageDown' });
    expect(selectedText()).toContain(`Step ${String(1 + PAGE_ROWS)}`);
    await fireEvent.keyDown(listbox(), { key: 'End' });
    expect(selectedText()).toContain(`Step ${String(EVENTS - 1)}`);
    await fireEvent.keyDown(listbox(), { key: 'Home' });
    expect(selectedText()).toContain('Step 0');
    expect(detail().textContent).toContain('Step 0');
  });

  it('goes to the detail with Enter and back with Escape', async () => {
    await inspect(steps);
    await fireEvent.keyDown(listbox(), { key: 'ArrowDown' });
    await fireEvent.keyDown(listbox(), { key: 'Enter' });
    expect(document.activeElement).toBe(detail());
    await fireEvent.keyDown(detail(), { key: 'Escape' });
    expect(document.activeElement).toBe(listbox());
  });

  it('asks for a selection before any event is chosen', async () => {
    await inspect(steps);
    expect(detail().textContent).toContain('Select an event in the list');
  });
});

describe('Inspector states', () => {
  const raw: EventBody = { kind: 'raw', raw: { reason: 'text', text: 'hi', bytes: 2 } };

  it('names the run and the node the pod was scheduled on', async () => {
    const { container } = await inspect(withBodies([raw]), { run: RUN }, { nodeName: 'worker-1.example.com' });
    const f = facts(container);
    expect(container.querySelector('.context h2')?.textContent).toBe('vik-1-impl-snapshot');
    // A line break separates the namespace from the UID.
    expect(f.Task).toBe('home/kelos-agentsUID aa');
    expect(f.Node).toBe('worker-1.example.com');
  });

  it('says what the stored run does not report', async () => {
    const { container } = await inspect(withBodies([raw]));
    const f = facts(container);
    expect(container.querySelector('.context h2')?.textContent).toBe('vik-1-impl');
    expect(f.Task).toBe('Unknown: no snapshot of the run was stored');
    expect(f.Node).toBe('Not scheduled');
    expect(f.Model).toBe('Unknown');
    expect(f.Created).toBe('Unknown');
  });

  it('ties an unknown fact and a missing call to the events dropped', async () => {
    const result: EventBody = { kind: 'tool_result', toolResult: { callId: 'gone', status: 'ok' } };
    const { container } = await inspect(withBodies([result]), { dropped: 2, sourceDropped: 1 });
    expect(facts(container).Model).toBe('Unknown in the events held (its event may be among the 3 dropped)');
    await fireEvent.click(rows()[0]!);
    expect(detail().textContent).toContain('it may be among the 3 oldest events the run dropped');
  });

  it('keeps gaps and cut lines in view', async () => {
    const { container } = await inspect(withBodies([raw]), {}, { coverage: { gaps: 2, truncatedLines: 1 } });
    expect(container.querySelector('.context')?.textContent).toContain(
      'This transcript is incomplete: 2 gaps and 1 line cut to the line size limit.',
    );
  });

  it('shows the selected event as Gordon normalized it', async () => {
    const events = withBodies([raw]);
    await inspect(events);
    await fireEvent.click(rows()[0]!);
    const json = detail().querySelector('.normalized')?.textContent ?? '';
    expect(json).toContain(`"id": "${events[0]!.id}"`);
    expect(detail().querySelector('.facts code')?.textContent).toBe(events[0]!.id);
  });
});

describe('Inspector search and filters', () => {
  const kindBox = (name: string) => {
    const label = [...document.querySelectorAll('.kind')].find((k) => k.textContent.trim().startsWith(name));
    const box = label?.querySelector('input');
    if (!box) throw new Error(`no kind ${name}`);
    return box;
  };

  it('steps through the matches of a search, two identical lines being two', async () => {
    const events = withBodies([message('same text'), BASH, message('same text')]);
    await inspect(events);
    const field = screen.getByRole('searchbox');
    await fireEvent.input(field, { target: { value: 'SAME' } });
    expect(rows().filter((r) => r.classList.contains('match'))).toHaveLength(2);
    await fireEvent.keyDown(field, { key: 'Enter' });
    expect(selectedRow()?.dataset.event).toBe(events[0]!.id);
    await fireEvent.keyDown(field, { key: 'Enter' });
    expect(selectedRow()?.dataset.event).toBe(events[2]!.id);
    expect(document.querySelector('.filters')?.textContent).toContain('2 of 2');
    await fireEvent.keyDown(field, { key: 'Enter', shiftKey: true });
    expect(selectedRow()?.dataset.event).toBe(events[0]!.id);
    expect(document.querySelector('.filters')?.textContent).toContain('1 of 2');
  });

  it('keeps the selection through filter changes, and says when the filters hide it', async () => {
    const events = withBodies([message('one'), BASH, message('two')]);
    await inspect(events);
    await fireEvent.click(rows()[1]!);
    await fireEvent.click(kindBox('Message'));
    expect(rows().map((r) => r.dataset.event)).toEqual([events[0]!.id, events[2]!.id]);
    expect(screen.getByText(/The selected event is not among the events the filters list/)).toBeTruthy();
    expect(detail().textContent).toContain('Bash');
    await fireEvent.click(screen.getByRole('button', { name: 'List every event' }));
    expect(selectedRow()?.dataset.event).toBe(events[1]!.id);
    expect(kindBox('Message').checked).toBe(false);
  });

  it('says when no event passes the filters', async () => {
    await inspect(withBodies([message('one')]));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Failures only' }));
    expect(screen.getByText('No event of this attempt passes the filters.')).toBeTruthy();
    expect(screen.queryByText('No events yet.')).toBeNull();
  });
});

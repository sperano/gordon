import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it } from 'vitest';
import RunOutput from './RunOutput.svelte';
import { eventMaker, type EventBody } from './dev/events';
import { FIXTURE_RUNS } from './dev/fixtures';
import { shownItems } from './lib/conversation';
import { DIFF_PREVIEW_LINES } from './lib/diff';
import { EXPAND_ALL_STORAGE_KEY } from './lib/expand';
import { PREVIEW_LINES } from './lib/text';
import { decodeHeader, StoredRun, type RunStreamData } from './lib/stored';
import { WINDOW_STEP } from './lib/window';

function attempt(id: string, kind = 'claude-code', state = 'ended') {
  return JSON.stringify({
    id,
    key: { podUID: 'p', container: 'c', restart: 0 },
    podName: 'pod',
    runner: { kind },
    container: { state: 'terminated' },
    coverage: { state, lines: 12, gaps: 0, truncatedLines: 0 },
  });
}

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

function runOf(data: RunStreamData, events: readonly unknown[]): StoredRun {
  const run = new StoredRun(decodeHeader(data));
  events.forEach((e, i) => run.add(i + 1, e));
  return run;
}

describe('RunOutput', () => {
  it.each(FIXTURE_RUNS.map((f) => [`${f.adapter}/${f.scenario}`, f] as const))(
    "renders every item of %s's golden",
    (_name, fixture) => {
      const id = fixture.events[0]?.attempt ?? '';
      const run = runOf(header({ attempts: [attempt(id)], events: fixture.events.length }), fixture.events);
      const { container } = render(RunOutput, { view: run.view(), live: false });
      const items = shownItems(run.view().conversationOf(id).items);
      expect(container.querySelectorAll('.items > li')).toHaveLength(Math.min(items.length, WINDOW_STEP));
      expect(run.view().malformed).toBe(0);
    },
  );

  it('shows the latest attempt, and another when chosen', async () => {
    const message = (attemptId: string, n: number, text: string) => ({
      seq: n,
      id: `${attemptId}:x:${String(n)}:0`,
      attempt: attemptId,
      kind: 'message',
      source: { line: n, part: 0 },
      message: { role: 'assistant', type: 'text', text },
    });
    const run = runOf(header({ attempts: [attempt('a0'), attempt('a1', 'codex')] }), [
      message('a0', 1, 'first try'),
      message('a1', 1, 'second try'),
    ]);
    render(RunOutput, { view: run.view(), live: false });
    const group = screen.getByRole('group', { name: 'Attempts' });
    const buttons = within(group).getAllByRole('button');
    expect(buttons.map((b) => [b.textContent, b.getAttribute('aria-pressed')])).toEqual([
      ['Attempt 1 · Claude Code', 'false'],
      ['Attempt 2 · Codex', 'true'],
    ]);
    expect(screen.getByText('second try')).toBeTruthy();
    expect(screen.queryByText('first try')).toBeNull();
    await fireEvent.click(buttons[0]!);
    expect(screen.getByText('first try')).toBeTruthy();
    expect(screen.queryByText('second try')).toBeNull();
  });

  it('says how many events were dropped or could not be read', () => {
    const run = runOf(header({ attempts: [attempt('a0')], dropped: 3, sourceDropped: 2 }), ['{']);
    render(RunOutput, { view: run.view(), live: false });
    expect(screen.getAllByRole('note').map((n) => n.textContent?.trim())).toEqual([
      'The 5 oldest events of this run were dropped to stay within bounds.',
      '1 stored events could not be read and are not shown.',
    ]);
  });

  it('says when there is no output, yet or at all', () => {
    const { unmount } = render(RunOutput, { view: runOf(header({ ended: '' }), []).view(), live: true });
    expect(screen.getByText('No output yet.')).toBeTruthy();
    unmount();
    render(RunOutput, { view: runOf(header(), []).view(), live: false });
    expect(screen.getByText('No output was stored for this run.')).toBeTruthy();
  });

  it('offers to follow a live attempt', () => {
    const run = runOf(header({ ended: '', attempts: [attempt('a0', 'claude-code', 'following')] }), []);
    render(RunOutput, { view: run.view(), live: true });
    expect(document.querySelector('.run-output > .note')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Following the log, 12 lines read',
    );
    expect(screen.getByRole('button', { name: 'Following new items' }).getAttribute('aria-pressed')).toBe('true');
  });
});

/** Lines in an output or a diff past what either shows before expanding. */
const LONG_LINES = 60;
const numbered = (prefix: string) =>
  Array.from({ length: LONG_LINES }, (_, i) => `${prefix}${String(i + 1)}`).join('\n');
const LONG_OUTPUT = numbered('out ');
const LONG_DIFF = numbered('+diff ');

/** A run of a Bash call with a long output, an edit with a long diff, reasoning, a runner notice and a raw line. */
function longRun() {
  const bodies: EventBody[] = [
    { kind: 'tool_call', toolCall: { callId: 'c1', name: 'Bash', input: { command: 'make' } } },
    { kind: 'tool_result', toolResult: { callId: 'c1', status: 'ok', output: LONG_OUTPUT } },
    { kind: 'edit', edit: { path: 'a.go', change: 'update', diff: LONG_DIFF } },
    { kind: 'message', message: { role: 'assistant', type: 'reasoning', text: 'Weighing the build.' } },
    { kind: 'lifecycle', lifecycle: { phase: 'runner_notice', subtype: 'hook', detail: 'first\nsecond' } },
    { kind: 'raw', raw: { reason: 'unknown_type', text: '{"type":"novel"}', bytes: 16 } },
  ];
  const events = bodies.map(eventMaker('a0'));
  return runOf(header({ attempts: [attempt('a0')], events: events.length }), events);
}

const expandBox = () => screen.getByRole('checkbox', { name: 'Expand all' });
const toolCard = () => screen.getByRole('article', { name: 'Tool call Bash' }).querySelector('details')!;
const outputText = () => toolCard().querySelector('.output:last-of-type pre')!.textContent;
/** Whether the reasoning, the runner notice and the raw line are open, in that order. */
const othersOpen = () =>
  ['details.reasoning', '.runner-notice details', 'details.raw'].map(
    (selector) => document.querySelector<HTMLDetailsElement>(selector)!.open,
  );
const diffLineCount = () => document.querySelectorAll('.diff .line').length;

describe('RunOutput expand all', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('starts collapsed, with each output and diff cut', () => {
    render(RunOutput, { view: longRun().view(), live: false, store: localStorage });
    expect((expandBox() as HTMLInputElement).checked).toBe(false);
    expect(toolCard().open).toBe(false);
    expect(othersOpen()).toEqual([false, false, false]);
    expect(outputText()).toBe(LONG_OUTPUT.split('\n').slice(0, PREVIEW_LINES).join('\n'));
    expect(screen.getByRole('button', { name: `Show all ${String(LONG_LINES)} lines` })).toBeTruthy();
    expect(diffLineCount()).toBe(DIFF_PREVIEW_LINES);
  });

  it('opens every tool call, reasoning, notice and raw line with its whole output and diff when ticked, and keeps the choice', async () => {
    render(RunOutput, { view: longRun().view(), live: false, store: localStorage });
    await fireEvent.click(expandBox());
    expect(toolCard().open).toBe(true);
    expect(othersOpen()).toEqual([true, true, true]);
    expect(outputText()).toBe(LONG_OUTPUT);
    expect(diffLineCount()).toBe(LONG_LINES);
    expect(screen.queryByRole('button', { name: /^Show all/ })).toBeNull();
    expect(localStorage.getItem(EXPAND_ALL_STORAGE_KEY)).toBe('true');

    await fireEvent.click(expandBox());
    expect(toolCard().open).toBe(false);
    expect(othersOpen()).toEqual([false, false, false]);
    expect(diffLineCount()).toBe(DIFF_PREVIEW_LINES);
    expect(localStorage.getItem(EXPAND_ALL_STORAGE_KEY)).toBe('false');
  });

  it('starts expanded when the kept choice says so', () => {
    localStorage.setItem(EXPAND_ALL_STORAGE_KEY, 'true');
    render(RunOutput, { view: longRun().view(), live: false, store: localStorage });
    expect((expandBox() as HTMLInputElement).checked).toBe(true);
    expect(toolCard().open).toBe(true);
    expect(outputText()).toBe(LONG_OUTPUT);
  });

  it('is offered in the conversation only', async () => {
    render(RunOutput, { view: longRun().view(), live: false, store: localStorage });
    await fireEvent.click(screen.getByRole('button', { name: 'Inspector' }));
    expect(screen.queryByRole('checkbox', { name: 'Expand all' })).toBeNull();
  });
});

import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import RunOutput from './RunOutput.svelte';
import { FIXTURE_RUNS } from './dev/fixtures';
import { shownItems } from './lib/conversation';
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

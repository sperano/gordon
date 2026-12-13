<script lang="ts">
  // A run's output inline in the task thread: Lucarne's conversation view
  // (conversation/Transcript.svelte and its items) over the events Gordon
  // stored, one attempt at a time, the latest by default; or Lucarne's
  // inspector over the same events, one row each, for debugging. "Expand all"
  // opens every item of the conversation with its whole output (the reader's
  // choice, kept in localStorage).
  import Transcript from './conversation/Transcript.svelte';
  import { localStore } from '../lib/theme';
  import Inspector from './inspector/Inspector.svelte';
  import type { Attempt } from './lib/contract';
  import { loadExpandAll, saveExpandAll } from './lib/expand';
  import { formatCount } from './lib/format';
  import { COVERAGE_LABELS, RUNNER_LABELS } from './lib/labels';
  import { LIMITS } from './lib/limits';
  import type { StoredRunView } from './lib/stored';

  let {
    view,
    live,
    store = localStore(),
  }: {
    view: StoredRunView;
    /** Whether events may still arrive: the view then follows them. */
    live: boolean;
    /** Where the reader's "Expand all" choice is kept (localStorage). */
    store?: Storage;
  } = $props();

  const VIEW_LABELS = { conversation: 'Conversation', inspector: 'Inspector' } as const;
  type View = keyof typeof VIEW_LABELS;
  const VIEWS = Object.keys(VIEW_LABELS) as View[];

  let chosen: string | undefined = $state();
  let shownView: View = $state('conversation');
  // The store is read once, when the run's output is shown.
  // svelte-ignore state_referenced_locally
  let expandAll = $state(loadExpandAll(store));

  function toggleExpandAll(e: Event) {
    expandAll = (e.currentTarget as HTMLInputElement).checked;
    saveExpandAll(store, expandAll);
  }
  const attempts = $derived(view.header.attempts);
  const selected: Attempt | undefined = $derived(
    attempts.find((a) => a.id === chosen) ?? attempts.at(-1),
  );
  const conversation = $derived(selected ? view.conversationOf(selected.id) : undefined);
  const dropped = $derived(view.header.dropped + view.header.sourceDropped);

  function attemptLabel(a: Attempt, i: number): string {
    return `Attempt ${String(i + 1)} · ${RUNNER_LABELS[a.runner.kind] ?? a.runner.kind}`;
  }
</script>

<div class="run-output">
  <div class="bar">
    <div class="views" role="group" aria-label="View">
      {#each VIEWS as v (v)}
        <button
          type="button"
          aria-pressed={v === shownView}
          onclick={() => {
            shownView = v;
          }}>{VIEW_LABELS[v]}</button
        >
      {/each}
    </div>
    {#if shownView === 'conversation'}
      <label class="option"
        ><input type="checkbox" checked={expandAll} onchange={toggleExpandAll} /> Expand all</label
      >
    {/if}
  </div>
  {#if attempts.length > 1}
    <div class="attempts" role="group" aria-label="Attempts">
      {#each attempts as a, i (a.id)}
        <button
          type="button"
          aria-pressed={a.id === selected?.id}
          onclick={() => {
            chosen = a.id;
          }}>{attemptLabel(a, i)}</button
        >
      {/each}
    </div>
  {/if}
  {#if dropped > 0}
    <p class="notice warning" role="note">
      The {formatCount(dropped)} oldest events of this run were dropped to stay within bounds.
    </p>
  {/if}
  {#if view.malformed > 0}
    <p class="notice warning" role="note">
      {formatCount(view.malformed)} stored events could not be read and are not shown.
    </p>
  {/if}
  {#if selected && conversation}
    <p class="note">
      {COVERAGE_LABELS[selected.coverage.state] ?? selected.coverage.state}, {formatCount(
        selected.coverage.lines,
      )} lines read
    </p>
    {#key selected.id}
      {#if shownView === 'inspector'}
        <Inspector {view} attempt={selected} />
      {:else}
        <Transcript
          {conversation}
          coverage={selected.coverage.state}
          limits={LIMITS}
          target={undefined}
          {expandAll}
          {live}
        />
      {/if}
    {/key}
  {:else}
    <p class="note">{live ? 'No output yet.' : 'No output was stored for this run.'}</p>
  {/if}
</div>

<style>
  .run-output {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .views,
  .attempts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
  }
  .option {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: var(--font-size-sm);
  }
  .views button[aria-pressed='true'],
  .attempts button[aria-pressed='true'] {
    background: var(--color-selected);
  }
  /* What Lucarne's theme declared for every page, for its components here only. */
  .run-output :global(.notice) {
    margin: 0;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-border);
    border-left-width: 4px;
    border-radius: var(--radius);
  }
  .run-output :global(.notice.warning) {
    background: var(--color-warning-bg);
    color: var(--color-warning);
    border-color: var(--color-warning);
  }
  .run-output :global(.notice.error) {
    background: var(--color-danger-bg);
    color: var(--color-danger);
    border-color: var(--color-danger);
  }
  .run-output :global(.notice.info) {
    background: var(--color-info-bg);
    color: var(--color-info);
  }
  .run-output :global(.note) {
    margin: 0.25rem 0;
    color: var(--color-muted);
    font-size: var(--font-size-sm);
  }
  .run-output :global(.muted) {
    color: var(--color-muted);
  }
  .run-output :global(.visually-hidden) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .run-output :global(pre) {
    margin: 0;
    border: 1px solid var(--color-border);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>

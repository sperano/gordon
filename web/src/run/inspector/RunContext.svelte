<script lang="ts">
  // What the run and the attempt shown say of themselves, and what their
  // events held report (model, session, the session's usage).
  import type { Attempt, Run, Time, TranscriptEvent } from '../lib/contract';
  import { formatCount, formatTime } from '../lib/format';
  import { sessionFacts } from '../lib/inspector';
  import {
    CONTAINER_STATE_LABELS,
    COVERAGE_LABELS,
    RUN_PHASE_LABELS,
    RUNNER_LABELS,
  } from '../lib/labels';
  import { usageParts } from '../lib/usage';

  const UNKNOWN = 'Unknown';
  const NOT_SCHEDULED = 'Not scheduled';

  let {
    run,
    runName,
    selected,
    dropped,
    events,
  }: {
    /** The run as the pod log reader saw it; undefined before its first snapshot. */
    run: Run | undefined;
    /** The Kelos Task's name, Gordon's name for the run. */
    runName: string;
    selected: Attempt;
    /** How many of the run's oldest events were dropped to stay within bounds. */
    dropped: number;
    /** The events of the selected attempt the page holds. */
    events: readonly TranscriptEvent[];
  } = $props();

  const facts = $derived(sessionFacts(events));
  const runner = $derived.by(() => {
    const kind = selected.runner.kind;
    const version = selected.runner.version ?? facts.runnerVersion;
    const label = RUNNER_LABELS[kind] ?? kind;
    return version === undefined ? label : `${label} ${version}`;
  });
  const container = $derived.by(() => {
    const c = selected.container;
    const exit = c.exitCode === undefined ? '' : `, exit code ${String(c.exitCode)}`;
    const reason = c.reason === undefined ? '' : ` (${c.reason})`;
    return `${CONTAINER_STATE_LABELS[c.state]}${exit}${reason}`;
  });
  const usage = $derived(facts.usage ? usageParts(facts.usage) : undefined);
  // A fact read from the events held may be in an event dropped to keep the run bounded.
  const droppedNote = $derived(
    dropped > 0 ? `its event may be among the ${formatCount(dropped)} dropped` : undefined,
  );
  const eventUnknown = $derived(
    droppedNote === undefined ? UNKNOWN : `${UNKNOWN} in the events held (${droppedNote})`,
  );
  const usageUnknown = $derived.by(() => {
    const held =
      droppedNote === undefined
        ? `${UNKNOWN}: the log reports no session total`
        : `${UNKNOWN}: the events held report no session total (${droppedNote})`;
    const partial =
      facts.partialUsages > 0
        ? `, only ${formatCount(facts.partialUsages)} usage events of smaller scopes (see the list)`
        : '';
    return `${held}${partial}.`;
  });
  const runTimes: readonly { label: string; time: Time | undefined }[] = $derived([
    { label: 'Created', time: run?.created },
    { label: 'Started', time: run?.started },
    { label: 'Completed', time: run?.completed },
  ]);
</script>

{#snippet fact(label: string, value: string | undefined, unknown: string = UNKNOWN)}
  <dt>{label}</dt>
  {#if value === undefined}
    <dd class="unknown">{unknown}</dd>
  {:else}
    <dd>{value}</dd>
  {/if}
{/snippet}

{#snippet time(label: string, value: Time | undefined)}
  {@render fact(label, value === undefined ? undefined : formatTime(value))}
{/snippet}

<div class="context">
  <div class="title">
    <h2>{run?.taskName ?? runName}</h2>
    {#if run}
      <span class="phase {run.phase}">{RUN_PHASE_LABELS[run.phase]}</span>
      {#if run.deleted}<span class="phase failed">Task deleted</span>{/if}
    {/if}
  </div>

  <h3>Run</h3>
  <dl class="facts">
    <dt>Task</dt>
    {#if run}
      <dd>
        <code>{run.key.cluster}/{run.key.namespace}</code><br />UID <code>{run.key.taskUID}</code>
      </dd>
    {:else}
      <dd class="unknown">{UNKNOWN}: no snapshot of the run was stored</dd>
    {/if}
    {@render fact('Runner', runner)}
    {#each runTimes as t (t.label)}{@render time(t.label, t.time)}{/each}
  </dl>

  <h3>Attempt</h3>
    <dl class="facts">
      <dt>Pod</dt>
      <dd><code>{selected.podName}</code></dd>
      <dt>Node</dt>
      {#if selected.nodeName === undefined}
        <dd class="unknown">{NOT_SCHEDULED}</dd>
      {:else}
        <dd><code>{selected.nodeName}</code></dd>
      {/if}
      <dt>Container</dt>
      <dd><code>{selected.key.container}</code>, restart {selected.key.restart}</dd>
      {@render fact('Model', facts.model, eventUnknown)}
      {@render fact('Session', facts.sessionId, eventUnknown)}
      {@render fact('State', container)}
      {@render time('Started', selected.container.startedAt)}
      {@render time('Finished', selected.container.finishedAt)}
      <dt>Log</dt>
      <dd>
        {COVERAGE_LABELS[selected.coverage.state]}{selected.coverage.reason === undefined
          ? ''
          : ` (${selected.coverage.reason})`}, {formatCount(selected.coverage.lines)} lines read
      </dd>
      <dt>Events</dt>
      <dd>{formatCount(events.length)} held</dd>
    </dl>

    <h3>Usage</h3>
    {#if usage === undefined}
      <p class="unknown">{usageUnknown}</p>
    {:else if usage.length === 0}
      <p class="unknown">The session total reports no counter.</p>
    {:else}
      <ul class="usage" aria-label="Session usage">
        {#each usage as part, i (i)}<li>{part}</li>{/each}
      </ul>
    {/if}

</div>

<style>
  .context {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    font-size: 0.875rem;
  }
  .title {
    display: flex;
    gap: 0.5rem;
    align-items: baseline;
    flex-wrap: wrap;
  }
  h2 {
    margin: 0;
    font-size: 1.125rem;
    overflow-wrap: anywhere;
  }
  h3 {
    margin: 0.5rem 0 0;
    font-size: 0.8125rem;
    text-transform: uppercase;
    color: var(--color-muted);
  }
  .phase {
    font-size: 0.8125rem;
    font-weight: 600;
    padding: 0 0.5rem;
    border: 1px solid var(--color-border);
    border-radius: 1rem;
    color: var(--color-muted);
  }
  .phase.succeeded {
    color: var(--color-success);
  }
  .phase.failed {
    color: var(--color-danger);
  }
  .facts {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 0.125rem 0.75rem;
    margin: 0;
  }
  dt {
    color: var(--color-muted);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .unknown {
    color: var(--color-muted);
    font-style: italic;
  }
  p {
    margin: 0;
  }
  .usage {
    margin: 0;
    padding-left: 1.25rem;
  }
</style>

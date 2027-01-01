<script lang="ts">
  import type { MemorySampleEvent } from '../lib/conversation';
  import { formatBytes, formatCount, formatTime } from '../lib/format';
  import { SEGMENT_LABELS, formatPercent, memoryMeter, processWidth } from '../lib/memory';

  let { event }: { event: MemorySampleEvent } = $props();

  const memory = $derived(event.lifecycle.memory);
  const meter = $derived(memoryMeter(memory));
  const time = $derived(event.source.logTime ?? event.source.runnerTime);
  const limit = $derived(memory.maxBytes === undefined ? 'no limit' : formatBytes(memory.maxBytes));
  const amount = $derived(`${formatBytes(memory.currentBytes)} of ${limit}`);
  const valueText = $derived(
    meter.percent === undefined ? amount : `${amount}, ${formatPercent(meter.percent)}`,
  );
  // A bar of one "in use" segment has nothing to break down.
  const broken = $derived(meter.segments.some((s) => s.kind !== 'used'));
</script>

<div class="memory-meter">
  <p class="head">
    <span class="label">Memory</span>
    <span
      class="bar"
      role="meter"
      aria-label="Memory in use"
      aria-valuemin={0}
      aria-valuemax={meter.scaleBytes}
      aria-valuenow={memory.currentBytes}
      aria-valuetext={valueText}
    >
      {#each meter.segments as segment (segment.kind)}
        <span class="segment {segment.kind}" style:width="{segment.width}%"></span>
      {/each}
    </span>
    <span class="amount">{amount}</span>
    {#if meter.percent !== undefined}<span class="percent">{formatPercent(meter.percent)}</span>{/if}
    {#if time !== undefined}<time class="time" datetime={time}>{formatTime(time)}</time>{/if}
  </p>
  {#if broken}
    <ul class="legend" aria-label="Memory by kind">
      {#each meter.segments as segment (segment.kind)}
        <li><span class="swatch {segment.kind}" aria-hidden="true"></span>{SEGMENT_LABELS[segment.kind]} {formatBytes(segment.bytes)}</li>
      {/each}
    </ul>
  {/if}
  {#if memory.top.length > 0}
    <details class="top">
      <summary>Top processes ({formatCount(memory.top.length)})</summary>
      <ol>
        {#each memory.top as process, i (i)}
          <li>
            <span class="name">{process.name}</span>
            <span class="pid">pid {process.pid}</span>
            <span class="bar small" aria-hidden="true">
              <span class="segment process" style:width="{processWidth(process.rssBytes, meter.scaleBytes)}%"></span>
            </span>
            <span class="rss">{formatBytes(process.rssBytes)}</span>
          </li>
        {/each}
      </ol>
    </details>
  {/if}
</div>

<style>
  .memory-meter {
    font-size: 0.8125rem;
    color: var(--color-muted);
  }
  .head {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }
  .label {
    font-weight: 600;
  }
  .bar {
    display: flex;
    flex: 1;
    height: 0.75rem;
    overflow: hidden;
    border-radius: var(--radius);
    background: var(--color-meter-track);
  }
  .bar.small {
    height: 0.5rem;
  }
  .segment {
    height: 100%;
  }
  .amount {
    color: var(--color-fg);
  }
  .anon {
    background: var(--color-meter-anon);
  }
  .file {
    background: var(--color-meter-file);
  }
  .shmem {
    background: var(--color-meter-shmem);
  }
  .other {
    background: var(--color-meter-other);
  }
  .used,
  .process {
    background: var(--color-meter-used);
  }
  .legend {
    list-style: none;
    margin: 0.25rem 0 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0 1rem;
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: 0.375rem;
  }
  .swatch {
    width: 0.625rem;
    height: 0.625rem;
    border-radius: 2px;
  }
  .top summary {
    cursor: pointer;
  }
  .top ol {
    list-style: none;
    margin: 0.25rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .top li {
    display: grid;
    grid-template-columns: minmax(8rem, 12rem) 6rem 1fr 5rem;
    align-items: center;
    gap: 0.75rem;
  }
  .name {
    color: var(--color-fg);
    overflow-wrap: anywhere;
  }
  .rss {
    text-align: right;
  }
</style>

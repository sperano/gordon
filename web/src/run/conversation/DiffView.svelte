<script lang="ts">
  import { DIFF_PREVIEW_LINES, diffLines } from '../lib/diff';
  import { formatCount } from '../lib/format';
  import { wholeOutput } from './expand';

  let { diff }: { diff: string } = $props();

  const whole = wholeOutput();
  let expanded = $state(false);
  const lines = $derived(diffLines(diff));
  const shown = $derived(expanded || whole() ? lines : lines.slice(0, DIFF_PREVIEW_LINES));
</script>

<pre class="diff"><code
    >{#each shown as line, i (i)}<span class="line {line.kind}">{line.text}</span>{/each}</code
  ></pre>
{#if lines.length > DIFF_PREVIEW_LINES && !whole()}
  <button type="button" aria-expanded={expanded} onclick={() => (expanded = !expanded)}>
    {expanded ? 'Show less' : `Show all ${formatCount(lines.length)} lines of the diff`}
  </button>
{/if}

<style>
  .diff {
    padding: 0.25rem 0;
  }
  .line {
    display: block;
    padding: 0 0.75rem;
    min-height: 1lh;
  }
  .add {
    background: var(--color-diff-add-bg);
    color: var(--color-diff-add);
  }
  .delete {
    background: var(--color-diff-del-bg);
    color: var(--color-diff-del);
  }
  .hunk {
    background: var(--color-diff-hunk-bg);
    color: var(--color-diff-hunk);
  }
  .header {
    color: var(--color-muted);
  }
  button {
    margin-top: 0.25rem;
  }
</style>

<script lang="ts">
	// The BuildKit builders' health, as fonderie's latest probes saw it.
	import { formatTime } from '../run/lib/format';
	import type { Builder } from './builds';
	import { builderTone, platformLabel, workersText } from './buildsview';
	import { age } from './inbox';

	interface Props {
		/** Null when fonderie's probes are off. */
		builders: Builder[] | null;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
	}

	let { builders, now }: Props = $props();
</script>

<section class="builders" aria-labelledby="builders-heading">
	<h2 id="builders-heading">Builders</h2>
	{#if builders === null}
		<p class="note">fonderie does not probe its builders.</p>
	{:else if builders.length === 0}
		<p class="note">No probe has finished yet.</p>
	{:else}
		<ul>
			{#each builders as builder (builder.platform)}
				<li>
					<span class="platform" title={builder.address}>{platformLabel(builder.platform)}</span>
					<span class="chip {builderTone(builder)}">{builder.state}</span>
					<time class="note" datetime={builder.since} title={formatTime(builder.since)}>since {age(builder.since, now)}</time>
					{#if builder.state === 'healthy'}<span class="note">{workersText(builder.workers)}</span>{/if}
					{#if builder.error}<span class="error">{builder.error}</span>{/if}
				</li>
			{/each}
		</ul>
	{/if}
</section>

<style>
	h2 {
		font-size: var(--font-size-md);
		margin: 0 0 var(--space-2);
	}
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-pill);
		background: var(--color-surface);
	}
	.platform {
		font-weight: 600;
	}
	.note {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
		overflow-wrap: anywhere;
	}
</style>

<script lang="ts">
	// A run that started where its output will show once Gordon stores it:
	// the follower has not read its pod yet.
	let { run, pod }: { run: string; pod: string | null } = $props();
</script>

<section class="run" aria-label="Run {run}">
	<header>
		<span class="mark" aria-hidden="true">○</span>
		<strong>run {run}</strong>
		<span class="chip">waiting for output</span>
	</header>
	<p class="foot">
		{#if pod}
			Pod <code>{pod}</code> is up; its output shows here once Gordon follows it.
		{:else}
			Its pod has not started yet.
		{/if}
	</p>
</section>

<style>
	.run {
		margin-left: calc(2rem + var(--space-3));
		padding: var(--space-3);
		border: 1px dashed var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
	}
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.mark {
		color: var(--color-muted);
	}
	.foot {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
</style>

<script lang="ts">
	// The cancels' answers, each until dismissed: all of them, or only
	// those of one queue's builds.
	import type { BuildCancels } from './buildcancel.svelte';

	interface Props {
		cancels: BuildCancels;
		/** The queue (queueKey) whose answers are shown; all when unset. */
		queue?: string;
	}

	let { cancels, queue }: Props = $props();

	const shown = $derived([...cancels.notices].filter(([, n]) => queue === undefined || n.queue === queue));
</script>

{#each shown as [id, notice] (id)}
	<p class="notice {notice.tone}" role="status">
		{notice.text}
		<button type="button" onclick={() => cancels.notices.delete(id)}>Dismiss</button>
	</p>
{/each}

<style>
	.notice {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		margin: 0 0 var(--space-2);
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
	}
	.notice.success {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.notice.warning {
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.notice.danger {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

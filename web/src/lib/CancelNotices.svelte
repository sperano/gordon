<script lang="ts">
	// The cancels' answers of one view, each until dismissed.
	import type { BuildCancels } from './buildcancel.svelte';

	let { cancels }: { cancels: BuildCancels } = $props();
</script>

{#each cancels.notices as [id, notice] (id)}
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

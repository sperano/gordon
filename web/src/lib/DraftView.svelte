<script lang="ts">
	// The task's draft in the main pane, read only (draft.ts): its title and
	// description as the owner wrote them, said to be replaced by the plan
	// when an approved plan's title and brief took their place, and a way
	// back to the thread.
	import DescriptionBody from './DescriptionBody.svelte';
	import type { Draft } from './draft';
	import type { Attachment } from './thread';

	interface Props {
		draft: Draft;
		/** The task's attachments: the images the description names are shown. */
		attachments?: Attachment[];
		onclose: () => void;
	}

	let { draft, attachments = [], onclose }: Props = $props();

	const hasDescription = $derived(draft.description !== null && draft.description.trim() !== '');
</script>

<section class="surface draft" aria-labelledby="draft-heading">
	<div class="head">
		<h3 id="draft-heading">Draft</h3>
		<button type="button" onclick={onclose}>Back to thread</button>
	</div>
	<p class="note" role="note">
		{draft.replacedBy !== null
			? `Read only: the task as written, before plan v${draft.replacedBy} replaced it.`
			: 'Read only: the task as written.'}
	</p>
	<h4 class="title">{draft.title}</h4>
	{#if hasDescription && draft.description !== null}
		<DescriptionBody text={draft.description} format={draft.format} {attachments} />
	{:else}
		<p class="empty">No description.</p>
	{/if}
</section>

<style>
	.surface {
		padding: var(--space-4);
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	h3 {
		margin: 0;
	}
	.note {
		margin: var(--space-3) 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-neutral);
		background: var(--color-neutral-bg);
	}
	.title {
		margin: 0 0 var(--space-2);
	}
	.empty {
		color: var(--color-muted);
	}
</style>

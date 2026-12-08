<script lang="ts">
	// The relation changes a page sent and what became of each: on its
	// way, refused (and why), or accepted and not read back from Vikunja
	// yet. A relation is drawn as one only once Gordon's own rows hold it.
	import { notDoneText, UNKNOWN_OUTCOME_TEXT } from './commands';
	import type { Tracked } from './outbox.svelte';
	import { changeLabel, relationRefusal, type ChangeState, type RelationChange } from './relations';

	export interface ShownChange {
		item: Tracked;
		change: RelationChange;
		state: ChangeState;
		/** What the list calls the change; changeLabel and the other task's title without one. */
		label?: string;
	}

	interface Props {
		changes: ShownChange[];
		onretry: (key: string) => void;
		ondismiss: (key: string) => void;
		/** Sends the opposite of an accepted change. */
		onundo?: (change: RelationChange) => void;
	}

	let { changes, onretry, ondismiss, onundo }: Props = $props();
</script>

{#if changes.length > 0}
	<ul class="changes" aria-label="Relation changes">
		{#each changes as { item, change, state, label } (item.key)}
			<li>
				{#if label}
					<strong>{label}</strong>
				{:else}
					<strong>{changeLabel(change)}</strong>
					<span class="title">{change.title}</span>
				{/if}
				{#if state === 'sending'}
					<span class="chip info" role="status">sending…</span>
				{:else if state === 'failed'}
					<span class="chip danger" role="alert">not sent: {item.error}</span>
					<button type="button" onclick={() => onretry(item.key)}>Retry</button>
					<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
				{:else if state === 'deciding'}
					<span class="chip info" role="status">sent · waiting for Gordon to decide</span>
				{:else if state === 'refused' && item.outcome.state === 'refused'}
					<span class="chip {item.outcome.unchanged ? '' : 'danger'}" role="alert">{relationRefusal(item.outcome)}</span>
					<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
				{:else if state === 'refused' && item.outcome.state === 'failed'}
					<span class="chip danger" role="alert">{notDoneText(item.outcome)}</span>
					<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
				{:else if state === 'unknown'}
					<span class="chip" role="status">{UNKNOWN_OUTCOME_TEXT}</span>
					<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
				{:else}
					<span class="chip success" role="status"
						>accepted · {change.remove ? 'goes' : 'shows'} once Gordon reads the task back from Vikunja</span
					>
					{#if onundo}
						<button type="button" onclick={() => onundo(change)}>Undo</button>
					{/if}
					<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
				{/if}
			</li>
		{/each}
	</ul>
{/if}

<style>
	.changes {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--font-size-sm);
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
	.title {
		color: var(--color-muted);
	}
	button {
		padding: 0 var(--space-2);
	}
</style>

<script lang="ts">
	import type { DraftRelation, RelationTask } from './newtask';
	import TaskSearch from './TaskSearch.svelte';

	interface Props {
		/** The relation's name: Parent, Blocked by, Related. */
		label: string;
		/** The tasks picked for this relation. */
		chosen: DraftRelation[];
		/** No more relation fits. */
		full: boolean;
		/** The tasks matching what is typed, those already related left out. */
		search: (query: string) => Promise<RelationTask[]>;
		onadd: (task: RelationTask) => void;
		onremove: (task: string) => void;
	}

	let { label, chosen, full, search, onadd, onremove }: Props = $props();

	const uid = $props.id();
</script>

<div class="relation">
	<label class="name" for={`${uid}-search`}>{label}</label>
	<div class="value">
		{#if chosen.length > 0}
			<ul class="chosen" aria-label={`${label}: picked`}>
				{#each chosen as r (r.task)}
					<li class="chip info">
						<span>#{r.task} {r.title}</span>
						<button type="button" class="remove" aria-label={`Remove ${label.toLowerCase()} #${r.task}`} onclick={() => onremove(r.task)}
							>×</button
						>
					</li>
				{/each}
			</ul>
		{/if}
		<TaskSearch
			id={`${uid}-search`}
			{label}
			placeholder={full ? 'No more relations fit' : undefined}
			disabled={full}
			{search}
			onpick={onadd}
		/>
	</div>
</div>

<style>
	.relation {
		display: grid;
		grid-template-columns: 7rem 1fr;
		gap: var(--space-2);
		align-items: start;
	}
	.name {
		padding-top: var(--space-1);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.value {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.chosen {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
	}
	.chosen li {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.remove {
		padding: 0 var(--space-1);
		border: none;
		border-radius: var(--radius-pill);
		background: none;
		color: inherit;
		line-height: 1;
	}
</style>

<script lang="ts">
	// The board's counted view of closed tasks: Done and Won't do, kept
	// apart (their own BoardColumn each) so the outcome stays visible; no
	// close or cancel action applies to a closed task.
	import BoardColumn from './BoardColumn.svelte';
	import type { BoardColumn as Column, BoardParentTask } from './board';
	import type { ProjectDefaults } from './boardaction';
	import type { PullRequest, TaskSummary } from './thread';

	interface Props {
		done: Column;
		wontDo: Column;
		parents: Map<string, BoardParentTask>;
		pullRequests: Map<string, PullRequest[]>;
		defaults: Map<string, ProjectDefaults>;
		projectColors: Map<string, string>;
		showProject: boolean;
		now: number;
		onopen: (task: TaskSummary) => void;
	}

	let { done, wontDo, parents, pullRequests, defaults, projectColors, showProject, now, onopen }: Props = $props();

	const noMap = new Map<string, never>();
	const noop = () => {};
</script>

<div class="closed" aria-label="Closed tasks">
	{#each [done, wontDo] as column (column.status)}
		<BoardColumn
			{column}
			{parents}
			{pullRequests}
			planning={noMap}
			blockers={noMap}
			{defaults}
			{projectColors}
			{showProject}
			{now}
			dragging={undefined}
			sending={undefined}
			ondragstart={noop}
			ondragend={noop}
			ondrop={noop}
			{onopen}
			onplan={noop}
			onstart={noop}
		/>
	{/each}
</div>

<style>
	.closed {
		display: flex;
		gap: var(--space-3);
	}
</style>

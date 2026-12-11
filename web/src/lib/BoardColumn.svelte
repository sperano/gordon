<script lang="ts">
	// One status of the board. Only running and done take a drop (start,
	// close), and only of a task the drop would change (dropCommand).
	import BoardCard from './BoardCard.svelte';
	import { dropCommand, type BoardColumn, type BoardParentTask } from './board';
	import { statusLabel, statusTone, type TaskSummary } from './thread';

	interface Props {
		column: BoardColumn;
		parents: Map<string, BoardParentTask>;
		/** Each project's color (a named theme color or a #rrggbb); empty means the ordinary card border. */
		projectColors: Map<string, string>;
		now: number;
		/** The task being dragged, if any. */
		dragging: TaskSummary | undefined;
		/** The task whose command is on its way, if any. */
		sending: string | undefined;
		ondragstart: (task: TaskSummary) => void;
		ondragend: () => void;
		/** A task was dropped on the column, which takes it. */
		ondrop: (task: TaskSummary, column: BoardColumn) => void;
	}

	let { column, parents, projectColors, now, dragging, sending, ondragstart, ondragend, ondrop }: Props = $props();

	const label = $derived(statusLabel(column.status));
	const takes = $derived(dragging !== undefined && dropCommand(dragging.status, column.status) !== null);
	let over = $state(false);

	function dragover(e: DragEvent) {
		if (!takes) {
			return;
		}
		e.preventDefault();
		if (e.dataTransfer) {
			e.dataTransfer.dropEffect = 'move';
		}
		over = true;
	}

	function drop(e: DragEvent) {
		over = false;
		if (!takes || dragging === undefined) {
			return;
		}
		e.preventDefault();
		ondrop(dragging, column);
	}
</script>

<section
	class="column {statusTone(column.status)}"
	class:takes
	class:over={takes && over}
	aria-label={label}
	ondragover={dragover}
	ondragleave={() => (over = false)}
	ondrop={drop}
>
	<h2>
		{label}
		<span class="count">{column.total}</span>
	</h2>
	{#if column.total > column.tasks.length}
		<p class="more">The {column.tasks.length} most recent of {column.total}.</p>
	{/if}
	<ul>
		{#each column.tasks as task (task.id)}
			<BoardCard
				{task}
				parent={parents.get(task.id)}
				projectColor={projectColors.get(task.project) ?? ''}
				{now}
				sending={sending === task.id}
				{ondragstart}
				{ondragend}
			/>
		{/each}
	</ul>
</section>

<style>
	.column {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: var(--board-column-width);
		max-width: var(--board-column-width);
		padding: var(--space-3);
		background: var(--color-surface-sunken);
		border: 2px dashed transparent;
		border-radius: var(--radius);
	}
	.takes {
		border-color: var(--color-accent);
	}
	.over {
		border-style: solid;
	}
	h2 {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		font-size: var(--font-size-md);
	}
	.count {
		border-radius: var(--radius-pill);
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	.backlog .count {
		color: var(--color-status-backlog);
		background: var(--color-status-backlog-bg);
	}
	.queued .count {
		color: var(--color-status-queued);
		background: var(--color-status-queued-bg);
	}
	.running .count {
		color: var(--color-status-running);
		background: var(--color-status-running-bg);
	}
	.waiting-on-you .count {
		color: var(--color-status-waiting-on-you);
		background: var(--color-status-waiting-on-you-bg);
	}
	.review .count {
		color: var(--color-status-review);
		background: var(--color-status-review-bg);
	}
	.done .count {
		color: var(--color-status-done);
		background: var(--color-status-done-bg);
	}
	.wont-do .count {
		color: var(--color-status-wont-do);
		background: var(--color-status-wont-do-bg);
	}
	.more {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	ul {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		list-style: none;
		margin: 0;
		padding: 0;
	}
</style>

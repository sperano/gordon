<script lang="ts">
	// One status of the board, or its lane of the tasks awaiting the
	// owner's go. Only running and done take a drop (start, close), and
	// only of a task the drop would change (dropCommand).
	import BoardCard from './BoardCard.svelte';
	import { dropCommand, type BoardColumn, type BoardLane, type BoardParentTask } from './board';
	import { statusLabel, statusTone, type PullRequest, type TaskStatus, type TaskSummary } from './thread';

	interface Props {
		/** A status's column, or the lane of the tasks awaiting approval (a BoardLane). */
		column: BoardColumn | BoardLane;
		parents: Map<string, BoardParentTask>;
		/** Each task's agent pull requests, by task id. */
		pullRequests: Map<string, PullRequest[]>;
		/** Each project's color (a named theme color or a #rrggbb); empty means the ordinary card border. */
		projectColors: Map<string, string>;
		/** Whether each card names its project (the every-project board). */
		showProject: boolean;
		now: number;
		/** The task being dragged, if any. */
		dragging: TaskSummary | undefined;
		/** The task whose command is on its way, if any. */
		sending: string | undefined;
		ondragstart: (task: TaskSummary) => void;
		ondragend: () => void;
		/** A task was dropped on the column of status, which takes it. */
		ondrop: (task: TaskSummary, status: TaskStatus) => void;
	}

	let { column, parents, pullRequests, projectColors, showProject, now, dragging, sending, ondragstart, ondragend, ondrop }: Props = $props();

	/** The column's status; null for the lane awaiting approval, which takes no drop. */
	const status = $derived('status' in column ? column.status : null);
	const label = $derived(status === null ? 'needs approval' : statusLabel(status));
	const tone = $derived(status === null ? 'needs-approval' : statusTone(status));
	const takes = $derived(dragging !== undefined && status !== null && dropCommand(dragging.status, status) !== null);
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
		if (!takes || dragging === undefined || status === null) {
			return;
		}
		e.preventDefault();
		ondrop(dragging, status);
	}
</script>

<section
	class="column {tone}"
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
	{#if status === null && column.total > 0}
		<p class="more">Agents' subtasks: open one to approve or reject it.</p>
	{/if}
	{#if column.total > column.tasks.length}
		<p class="more">The {column.tasks.length} most recent of {column.total}.</p>
	{/if}
	<ul>
		{#each column.tasks as task (task.id)}
			<BoardCard
				{task}
				parent={parents.get(task.id)}
				pullRequests={pullRequests.get(task.id) ?? []}
				projectColor={projectColors.get(task.project) ?? ''}
				{showProject}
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
		box-sizing: border-box;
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
	/* Pinned to the top of the board's scroll box while the cards scroll
	   under it; it spans the column's padding so no card shows beside it. */
	h2 {
		position: sticky;
		top: 0;
		z-index: 1;
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin: calc(-1 * var(--space-3)) calc(-1 * var(--space-3)) 0;
		padding: var(--space-3);
		border-radius: var(--radius) var(--radius) 0 0;
		background: var(--color-surface-sunken);
		font-size: var(--font-size-md);
	}
	.count {
		border-radius: var(--radius-pill);
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	.needs-approval .count {
		color: var(--color-attention);
		background: var(--color-attention-bg);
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

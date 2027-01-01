<script lang="ts">
	// One of the board's six status lanes (Backlog, Queued, Running,
	// Waiting on you, Review, Ready to merge). The Needs approval,
	// Planning and Blocked lanes are their own components
	// (BoardNeedsApproval, BoardPlanning, BoardBlocked), and Done and
	// Won't do are counted views, not lanes (BoardClosed). Only Running
	// takes a drop, and only of a task it would change (dropCommand): it
	// opens the task drawer on the resolved settings rather than starting
	// at once.
	import BoardCard from './BoardCard.svelte';
	import { dropCommand, type BoardColumn, type BoardParentTask } from './board';
	import type { ProjectDefaults } from './boardaction';
	import type { PlanningActivity } from './planning';
	import { statusLabel, statusTone, type PullRequest, type TaskStatus, type TaskSummary } from './thread';

	interface Props {
		column: BoardColumn;
		parents: Map<string, BoardParentTask>;
		/** Each task's agent pull requests, by task id. */
		pullRequests: Map<string, PullRequest[]>;
		/** Each Backlog or Waiting on you task's planning activity, by task id. */
		planning: Map<string, PlanningActivity>;
		/** Each Queued task's open blocker, by task id. */
		blockers: Map<string, BoardParentTask>;
		/** Every configured project's execution defaults, by name. */
		defaults: Map<string, ProjectDefaults>;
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
		/** Opens the task drawer. */
		onopen: (task: TaskSummary) => void;
		onplan: (task: TaskSummary) => void;
		onstart: (task: TaskSummary) => void;
	}

	let {
		column,
		parents,
		pullRequests,
		planning,
		blockers,
		defaults,
		projectColors,
		showProject,
		now,
		dragging,
		sending,
		ondragstart,
		ondragend,
		ondrop,
		onopen,
		onplan,
		onstart
	}: Props = $props();

	const status = $derived(column.status);
	const label = $derived(statusLabel(status));
	const tone = $derived(statusTone(status));
	const takes = $derived(dragging !== undefined && dropCommand(dragging.status, status) !== null);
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
	{#if column.total > column.tasks.length}
		<p class="more">The {column.tasks.length} most recent of {column.total}.</p>
	{/if}
	<ul>
		{#each column.tasks as task (task.id)}
			<BoardCard
				{task}
				parent={parents.get(task.id)}
				pullRequests={pullRequests.get(task.id) ?? []}
				planning={planning.get(task.id)}
				blocker={blockers.get(task.id)}
				{defaults}
				projectColor={projectColors.get(task.project) ?? ''}
				{showProject}
				{now}
				sending={sending === task.id}
				{ondragstart}
				{ondragend}
				{onopen}
				{onplan}
				{onstart}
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

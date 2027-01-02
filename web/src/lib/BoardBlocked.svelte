<script lang="ts">
	// The board's "starts after blockers" lane (board.ts's Board.blocked):
	// the Queued tasks an open task blocks, or that are snoozed until
	// unblocked, out of their status's column. Each starts by itself once
	// its blockers are done; its card names the blocker it waits for and
	// offers Don't start, which cancels the queued start. A blocked
	// Backlog or Waiting on you task stays in its own column, as only the
	// owner starts it. The lane takes no drop and its cards never drag:
	// nothing starts a blocked task before its blockers settle.
	import BoardCard from './BoardCard.svelte';
	import type { BoardLane, BoardParentTask } from './board';
	import type { ProjectDefaults } from './boardaction';
	import type { PlanningActivity } from './planning';
	import type { PullRequest, TaskSummary } from './thread';

	interface Props {
		lane: BoardLane;
		parents: Map<string, BoardParentTask>;
		pullRequests: Map<string, PullRequest[]>;
		/** Each Backlog or Waiting on you task's planning activity, by task id. */
		planning: Map<string, PlanningActivity>;
		/** Each task's open blocker, by task id. */
		blockers: Map<string, BoardParentTask>;
		defaults: Map<string, ProjectDefaults>;
		projectColors: Map<string, string>;
		showProject: boolean;
		now: number;
		/** The id of the task a command is on its way for, if any. */
		sending: string | undefined;
		onopen: (task: TaskSummary) => void;
		/** Sends Don't start: cancels a card's queued start. */
		oncancel: (task: TaskSummary) => void;
	}

	let { lane, parents, pullRequests, planning, blockers, defaults, projectColors, showProject, now, sending, onopen, oncancel }: Props =
		$props();

	const noop = () => {};

	/** The lane's name: what its tasks do once their blockers are done. */
	const LANE_TITLE = 'starts after blockers';
</script>

<section class="column" aria-label={LANE_TITLE}>
	<h2>
		{LANE_TITLE}
		<span class="count">{lane.total}</span>
	</h2>
	{#if lane.total > lane.tasks.length}
		<p class="more">The {lane.tasks.length} most recent of {lane.total}.</p>
	{/if}
	<ul>
		{#each lane.tasks as task (task.id)}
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
				blocked
				ondragstart={noop}
				ondragend={noop}
				{onopen}
				{oncancel}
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
	/* Pinned like a status column's header (BoardColumn). */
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
		color: var(--color-warning);
		background: var(--color-warning-bg);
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

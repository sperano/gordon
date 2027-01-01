<script lang="ts">
	// The board's lane of the tasks whose plan is being drafted (board.ts's
	// Board.planningLane): the Backlog and Waiting on you tasks whose
	// planning request waits for the project Session or is being planned,
	// out of their status's column until the Session answers. Each card
	// keeps its planning badge (boardaction.ts's cardBadge) and drags as
	// it would from its column: a start supersedes the request. The lane
	// itself takes no drop.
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
		/** The id of the task whose direct action is being sent, if any. */
		sending?: string;
		ondragstart: (task: TaskSummary) => void;
		ondragend: () => void;
		onopen: (task: TaskSummary) => void;
	}

	let {
		lane,
		parents,
		pullRequests,
		planning,
		blockers,
		defaults,
		projectColors,
		showProject,
		now,
		sending,
		ondragstart,
		ondragend,
		onopen
	}: Props = $props();
</script>

<section class="column" aria-label="planning">
	<h2>
		planning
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
				{ondragstart}
				{ondragend}
				{onopen}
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
		color: var(--color-info);
		background: var(--color-info-bg);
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

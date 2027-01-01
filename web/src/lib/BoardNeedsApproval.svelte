<script lang="ts">
	// The board's lane of the open tasks awaiting the owner's go, first in
	// the row of lanes and shown by default (BoardPage's toggle hides it):
	// an agent's do subtask, proposed until approved, has a card per
	// parent plan, counting its proposed children once; the standalone
	// proposals (an ask's create_task, no parent) and the tasks whose own
	// plan waits each have their own card and flow. Its cards take no
	// drop and never drag (BoardCard's fixed: no card starts a drag, and
	// its drag handlers do nothing).
	import BoardCard from './BoardCard.svelte';
	import type { BoardLane, BoardParentTask } from './board';
	import type { ProjectDefaults } from './boardaction';
	import { taskHref } from './inbox';
	import type { PlanningActivity } from './planning';
	import type { PullRequest, TaskSummary } from './thread';

	interface Props {
		lane: BoardLane;
		parents: Map<string, BoardParentTask>;
		pullRequests: Map<string, PullRequest[]>;
		/** Each Backlog or Waiting on you task's planning activity, by task id: a waiting plan's badge. */
		planning: Map<string, PlanningActivity>;
		defaults: Map<string, ProjectDefaults>;
		projectColors: Map<string, string>;
		showProject: boolean;
		now: number;
		onopen: (task: TaskSummary) => void;
	}

	let { lane, parents, pullRequests, planning, defaults, projectColors, showProject, now, onopen }: Props = $props();

	interface ParentGroup {
		parent: BoardParentTask;
		tasks: TaskSummary[];
	}

	/** lane's proposed subtasks grouped by their lowest-id parent
	 * (boardParents), in the groups' first-seen order; a task with none,
	 * or one whose own plan waits rather than its proposal, stands on its
	 * own (standalone), keeping its individual approval flow. */
	const groups = $derived.by((): { grouped: ParentGroup[]; standalone: TaskSummary[] } => {
		const byParent = new Map<string, ParentGroup>();
		const standalone: TaskSummary[] = [];
		for (const task of lane.tasks) {
			const parent = task.awaitingApproval ? parents.get(task.id) : undefined;
			if (!parent) {
				standalone.push(task);
				continue;
			}
			const group = byParent.get(parent.id);
			if (group) {
				group.tasks.push(task);
			} else {
				byParent.set(parent.id, { parent, tasks: [task] });
			}
		}
		return { grouped: [...byParent.values()], standalone };
	});

	const noop = () => {};
</script>

<section class="panel" aria-label="Needs approval">
	<h2>
		Needs approval
		<span class="count">{lane.total}</span>
	</h2>
	{#if lane.total > lane.tasks.length}
		<p class="more">The {lane.tasks.length} most recent of {lane.total}.</p>
	{/if}
	<ul>
		{#each groups.grouped as group (group.parent.id)}
			<li class="group">
				<span class="chip">Plan</span>
				<a class="title" href={taskHref(group.parent)}>{group.parent.title}</a>
				<span class="detail">
					{group.tasks.length} proposed {group.tasks.length === 1 ? 'child' : 'children'}, grouped by their parent plan
				</span>
				<a class="action primary" href={taskHref(group.parent)}>Review parent plan</a>
			</li>
		{/each}
		{#each groups.standalone as task (task.id)}
			<BoardCard
				{task}
				parent={parents.get(task.id)}
				pullRequests={pullRequests.get(task.id) ?? []}
				planning={planning.get(task.id)}
				{defaults}
				projectColor={projectColors.get(task.project) ?? ''}
				{showProject}
				{now}
				sending={false}
				fixed
				ondragstart={noop}
				ondragend={noop}
				{onopen}
			/>
		{/each}
	</ul>
</section>

<style>
	.panel {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: var(--board-column-width);
		max-width: var(--board-column-width);
		box-sizing: border-box;
		padding: var(--space-3);
		background: var(--color-surface-sunken);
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
		color: var(--color-attention);
		background: var(--color-attention-bg);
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
	.group {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-2) var(--space-3);
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	.title {
		font-weight: 600;
	}
	.detail {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.action.primary {
		align-self: flex-start;
		color: var(--color-on-accent);
		background: var(--color-accent);
		border-color: var(--color-accent);
		border-radius: var(--radius-sm);
		padding: var(--space-1) var(--space-2);
		font-size: var(--font-size-sm);
	}
</style>

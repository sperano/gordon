<script lang="ts">
	import { formatTime } from '../run/lib/format';
	import { age, modeLabel, taskHref, type InboxTask } from './inbox';
	import OriginChip from './OriginChip.svelte';

	interface Props {
		heading: string;
		/** The status the section lists: its color (app.css --color-status-*), or
		 * needs-approval for the tasks awaiting approval (the board's lane's color). */
		tone: 'waiting-on-you' | 'needs-approval' | 'ready-to-merge' | 'review';
		tasks: InboxTask[];
		/** What the section says when tasks is empty. */
		empty: string;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
	}

	let { heading, tone, tasks, empty, now }: Props = $props();
</script>

<section class="surface section {tone}" aria-label={heading}>
	<h2>
		{heading}
		<span class="count">{tasks.length}</span>
	</h2>
	{#if tasks.length === 0}
		<p class="empty">{empty}</p>
	{:else}
		<ul>
			{#each tasks as task (task.id)}
				<li>
					<a class="title" href={taskHref(task)} data-row-link>{task.title}</a>
					<span class="meta">
						<span class="chip">{task.project}</span>
						<span class="chip info">{modeLabel(task.mode)}</span>
						{#if task.planAwaitingApproval}<span class="chip attention">plan</span>{/if}
						{#if task.agent}<span class="chip">{task.agent}</span>{/if}
						{#if task.effort}<span class="chip">effort {task.effort}</span>{/if}
						{#if task.local}<span class="chip warning">local</span>{/if}
						{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
						<OriginChip origin={task.origin} />
						{#each task.pullRequests ?? [] as pr (pr.url)}
							<a class="chip merged" href={pr.url} target="_blank" rel="noopener noreferrer"
								>{pr.repository}#{pr.number}</a
							>
						{/each}
						<time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now)}</time>
					</span>
				</li>
			{/each}
		</ul>
	{/if}
</section>

<style>
	.section {
		border-left-width: var(--space-1);
	}
	.waiting-on-you {
		border-left-color: var(--color-status-waiting-on-you);
	}
	.needs-approval {
		border-left-color: var(--color-attention);
	}
	.ready-to-merge {
		border-left-color: var(--color-status-ready-to-merge);
	}
	.review {
		border-left-color: var(--color-status-review);
	}
	h2 {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin: 0 0 var(--space-3);
	}
	.count {
		border-radius: var(--radius-pill);
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
	}
	.waiting-on-you .count {
		color: var(--color-status-waiting-on-you);
		background: var(--color-status-waiting-on-you-bg);
	}
	.needs-approval .count {
		color: var(--color-attention);
		background: var(--color-attention-bg);
	}
	.ready-to-merge .count {
		color: var(--color-status-ready-to-merge);
		background: var(--color-status-ready-to-merge-bg);
	}
	.review .count {
		color: var(--color-status-review);
		background: var(--color-status-review-bg);
	}
	.empty {
		margin: 0;
		color: var(--color-muted);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-1) var(--space-4);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	li:first-child {
		border-top: none;
	}
	.title {
		font-weight: 600;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1);
	}
	a.chip {
		text-decoration: none;
	}
	time {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

<script lang="ts">
	// The thread's header: the task's typed fields, its pull requests, who
	// has the ball, and the tasks related to it.
	import { modeLabel } from './inbox';
	import StatusBadge from './StatusBadge.svelte';
	import {
		ballOf,
		threadHref,
		type PullRequest,
		type RelatedTask,
		type Relations,
		type TaskSummary
	} from './thread';

	let {
		task,
		relations,
		pullRequests
	}: { task: TaskSummary; relations: Relations; pullRequests: PullRequest[] } = $props();

	const ball = $derived(ballOf(task.status));
	const groups = $derived(
		(
			[
				['parent', relations.parents],
				['blocked by', relations.blockedBy],
				['blocking', relations.blocking],
				['related', relations.related]
			] as [string, RelatedTask[]][]
		).filter(([, tasks]) => tasks.length > 0)
	);
</script>

<header class="task-header">
	<div class="title">
		<h2>{task.title}</h2>
		<StatusBadge status={task.status} />
	</div>
	{#if task.archived}
		<p class="archived" role="note">Archived from Vikunja: read-only. No command can be sent to this task.</p>
	{/if}
	<p class="fields">
		<span class="chip">{task.project}</span>
		<span class="chip info">{modeLabel(task.mode)}</span>
		<span class="chip">{task.agent ?? 'default agent'}</span>
		{#if task.effort}<span class="chip">effort {task.effort}</span>{/if}
		{#if task.local}<span class="chip warning">local</span>{/if}
		{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
		{#if task.fixSuggestions}<span class="chip">fix suggestions</span>{/if}
		{#each pullRequests as pr (pr.url)}
			<a class="chip merged" href={pr.url} target="_blank" rel="noopener noreferrer"
				>{pr.repository}#{pr.number}</a
			>
		{/each}
		<span class="chip ball {ball.holder}">{ball.label}</span>
	</p>
	{#if groups.length > 0}
		<dl class="relations">
			{#each groups as [label, tasks] (label)}
				<div>
					<dt>{label}</dt>
					{#each tasks as t (t.id)}
						<dd>
							<a href={threadHref(t.id)}>{t.title}</a>
							<StatusBadge status={t.status} small />
						</dd>
					{/each}
				</div>
			{/each}
		</dl>
	{/if}
</header>

<style>
	.title {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
	}
	h2 {
		margin: 0;
	}
	.archived {
		margin: var(--space-3) 0 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.fields {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
	}
	.fields a.chip {
		text-decoration: none;
	}
	.ball.agent {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.ball.you {
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.ball.gordon {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.relations {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-6);
		margin: var(--space-3) 0 0;
		font-size: var(--font-size-sm);
	}
	.relations div {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
	dt {
		color: var(--color-muted);
	}
	dd {
		margin: 0;
	}
</style>

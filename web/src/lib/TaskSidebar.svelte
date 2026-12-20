<script lang="ts">
	// Beside the thread: the task's runs, its subtasks and its siblings
	// (the other subtasks of its parents), and its attachments; the
	// attachments alone beside the global chat.
	import { formatTime } from '../run/lib/format';
	import { age } from './inbox';
	import StatusBadge from './StatusBadge.svelte';
	import { graphHref } from './parent';
	import AttachmentsCard from './AttachmentsCard.svelte';
	import { runEndText } from './runend';
	import type { AttachApi } from './attachments';
	import { threadHref, type Attachment, type RelatedTask, type RunSummary } from './thread';

	let {
		id,
		attachments,
		attach,
		archived = false,
		onattached,
		runs,
		now,
		subtasks,
		siblings,
		attachmentsOnly = false
	}: {
		id: string;
		attachments: Attachment[];
		/** Attaches files to the task; without it its attachments are only listed. */
		attach?: AttachApi;
		archived?: boolean;
		/** Called once files were attached. */
		onattached?: () => void;
		runs: RunSummary[];
		/** The time the runs' ages are counted to. */
		now: number;
		subtasks: RelatedTask[];
		siblings: RelatedTask[];
		/** Shows the attachments alone (the global chat has no runs or relations). */
		attachmentsOnly?: boolean;
	} = $props();
</script>

{#snippet tasks(list: RelatedTask[], empty: string)}
	{#if list.length === 0}
		<p class="empty">{empty}</p>
	{:else}
		<ul>
			{#each list as t (t.id)}
				<li><a href={threadHref(t.id)}>{t.title}</a> <StatusBadge status={t.status} small /></li>
			{/each}
		</ul>
	{/if}
{/snippet}

<aside class="sidebar">
	{#if attachmentsOnly}
		<AttachmentsCard task={id} {attachments} api={attach} {archived} {onattached} />
	{:else}
		<section class="surface" aria-label="Runs on this task">
			<h3>Runs on this task</h3>
			{#if runs.length === 0}
				<p class="empty">No run yet.</p>
			{:else}
				<ul>
					{#each runs as run (run.name)}
						<li>
							<span class="dot {run.state}" aria-hidden="true"></span>
							<span class="name">{run.name}</span>
							<span class="meta">
								{run.agent ?? run.family}{run.account ? ` · ${run.account}` : ''} · {run.state}{run.phase ? ` (${run.phase})` : ''}
								{#if run.generation > 1}· generation {run.generation}{/if}
							</span>
							<time class="meta" datetime={run.createdAt} title={formatTime(run.createdAt)}>{age(run.createdAt, now)}</time>
							{#if run.end}
								{@const summary = runEndText(run.end)}
								{#if summary}<span class="meta">{summary}</span>{/if}
								{#if run.end.message}<span class="meta">{run.end.message}</span>{/if}
								{#if run.end.response}
									<details class="meta">
										<summary>Final message</summary>
										<pre>{run.end.response}</pre>
									</details>
								{/if}
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>
		<section class="surface" aria-label="Subtasks">
			<h3>Subtasks</h3>
			{@render tasks(subtasks, 'None.')}
			{#if subtasks.length > 0}
				<p class="graph"><a href={graphHref(id)}>Dependency graph</a></p>
			{/if}
		</section>
			<AttachmentsCard task={id} {attachments} api={attach} {archived} {onattached} />
	<section class="surface" aria-label="Siblings">
			<h3>Siblings</h3>
			{@render tasks(siblings, 'No parent, or no other subtask under it.')}
		</section>
	{/if}
</aside>

<style>
	.sidebar {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.surface {
		padding: var(--space-4);
	}
	h3 {
		margin: 0 0 var(--space-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	li {
		overflow-wrap: anywhere;
	}
	.dot {
		display: inline-block;
		width: var(--space-2);
		height: var(--space-2);
		border-radius: var(--radius-pill);
		background: var(--color-muted);
	}
	.dot.active,
	.dot.submitting {
		background: var(--color-success);
	}
	.meta {
		display: block;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	pre {
		margin: var(--space-1) 0 0;
		white-space: pre-wrap;
		max-height: 12rem;
		overflow: auto;
	}
	.graph {
		margin: var(--space-2) 0 0;
	}
	.empty {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

<script lang="ts">
	// One subtask under its parent: its id, title (a link to its thread),
	// status, and its last message, cut to an excerpt.
	import StatusBadge from './StatusBadge.svelte';
	import { age } from './inbox';
	import { excerpt } from './parent';
	import { threadHref, type Entry, type TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		message: Entry | undefined;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
	}

	let { task, message, now }: Props = $props();
</script>

<li class="child">
	<span class="top">
		<span class="id">#{task.vikunjaId}</span>
		<a class="title" href={threadHref(task.id)}>{task.title}</a>
		<StatusBadge status={task.status} small />
	</span>
	{#if message}
		<p class="message">
			<span class="who">
				{message.author || message.source} ·
				<time datetime={message.at} title={message.at}>{age(message.at, now)}</time>
			</span>
			<span class="text">{excerpt(message)}</span>
		</p>
	{:else}
		<p class="message empty">No message yet.</p>
	{/if}
</li>

<style>
	.child {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-2) var(--space-3);
		background: var(--color-bg);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
	.id,
	.who,
	.empty {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.title {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.message {
		margin: 0;
		display: flex;
		flex-direction: column;
		overflow-wrap: anywhere;
	}
</style>

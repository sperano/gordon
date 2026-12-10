<script lang="ts">
	import { taskNumber } from './tasknumber';
	// One subtask under its parent: its id, title (a link to its thread),
	// status, its scheduler state, and its last message, cut to an excerpt.
	import { formatTime } from '../run/lib/format';
	import StatusBadge from './StatusBadge.svelte';
	import { age } from './inbox';
	import { excerpt, scheduleLabel, type ScheduleState } from './parent';
	import { entryAuthor, threadHref, type Entry, type TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		message: Entry | undefined;
		/** The scheduler's state of the subtask, when known. */
		state?: ScheduleState;
		/** The subtasks whose open pull requests change the same files (overlapText), null for none. */
		overlap?: string | null;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
	}

	let { task, message, state, overlap = null, now }: Props = $props();
</script>

<li class="child">
	<span class="top">
		<span class="id">{taskNumber(task)}</span>
		<a class="title" href={threadHref(task.id)}>{task.title}</a>
		<StatusBadge status={task.status} small />
		{#if state}
			<span class="state" class:cycle={state === 'CYCLE'} class:proposed={state === 'PROPOSED'}>{scheduleLabel(state)}</span>
		{/if}
		{#if overlap}
			<span class="state overlap">{overlap}</span>
		{/if}
	</span>
	{#if message}
		<p class="message">
			<span class="who">
				{entryAuthor(message)} ·
				<time datetime={message.at} title={formatTime(message.at)}>{age(message.at, now)}</time>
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
	.empty,
	.state {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.state.cycle,
	.state.proposed,
	.state.overlap {
		font-weight: 600;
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

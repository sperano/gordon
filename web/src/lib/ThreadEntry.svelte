<script lang="ts">
	// One transcript entry: a message (the owner's, an agent's, a comment, a
	// review, a notice) as a row with its author and body; an event (a run,
	// a pull request, a subtask, a command, a step) as one line.
	import { formatTime } from '../run/lib/format';
	import EntryBody from './EntryBody.svelte';
	import type { Progress } from './commands';
	import type { Entry } from './thread';

	interface Props {
		entry: Entry;
		/** How far a message sent through Gordon got (commands.ts progressOf). */
		progress?: Progress;
		/** Takes back the queued follow-up of Gordon message id; absent, or while one is being taken back, no button. */
		onretract?: (message: string) => void;
	}

	let { entry, progress, onretract }: Props = $props();

	/** The kinds shown as messages; any other is an event line. */
	const MESSAGES = new Set(['owner_message', 'agent_reply', 'comment', 'review_verdict', 'notice', 'task_created']);
	const KIND_LABELS: Record<string, string> = {
		task_created: 'created the task',
		owner_message: '',
		agent_reply: 'reply',
		comment: 'comment',
		review_verdict: 'review',
		notice: 'notice',
		pr_event: 'pull request',
		run_event: 'run',
		subtask_event: 'subtask',
		step: 'step',
		command: 'command'
	};

	const message = $derived(MESSAGES.has(entry.kind));
	const label = $derived(KIND_LABELS[entry.kind] ?? entry.kind);
	const who = $derived(entry.author || entry.source);
	const link = $derived(/^https:\/\//.test(entry.ref) ? entry.ref : undefined);
</script>

{#if message}
	<article class="message {entry.kind}">
		<span class="avatar" aria-hidden="true">{who.slice(0, 1).toUpperCase()}</span>
		<div class="content">
			<header>
				<strong>{who}</strong>
				<time datetime={entry.at}>{formatTime(entry.at)}</time>
				{#if label}<span class="chip">{label}</span>{/if}
				{#if progress}
					<span class="chip {progress.tone}" role="status">{progress.label}</span>
					{#if progress.retract && onretract}
						{@const message = progress.retract}
						<button type="button" class="retract" onclick={() => onretract(message)}>Retract</button>
					{/if}
				{:else if entry.detail}<span class="chip info">{entry.detail}</span>{/if}
				{#if link}<a href={link} target="_blank" rel="noopener noreferrer">source</a>{/if}
			</header>
			<EntryBody {entry} />
		</div>
	</article>
{:else}
	<div class="event {entry.kind}">
		<time datetime={entry.at}>{formatTime(entry.at)}</time>
		<span class="what">
			<span class="chip">{label}</span>
			{#if entry.author}<strong>{entry.author}</strong>{/if}
			{entry.detail}
			{#if link}<a href={link} target="_blank" rel="noopener noreferrer">{entry.ref}</a>{:else if entry.ref}<code
					>{entry.ref}</code
				>{/if}
		</span>
		{#if entry.body !== ''}
			<details>
				<summary>Details</summary>
				<EntryBody {entry} />
			</details>
		{/if}
	</div>
{/if}

<style>
	.message {
		display: grid;
		grid-template-columns: 2rem 1fr;
		gap: var(--space-3);
	}
	.avatar {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: var(--radius-pill);
		background: var(--color-info-bg);
		color: var(--color-info);
		font-weight: 700;
	}
	.agent_reply .avatar,
	.review_verdict .avatar {
		background: var(--color-running-bg);
		color: var(--color-running);
	}
	.notice .avatar,
	.task_created .avatar {
		background: var(--color-neutral-bg);
		color: var(--color-neutral);
	}
	.content {
		min-width: 0;
	}
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
		margin-bottom: var(--space-1);
	}
	time {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.event {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
		padding-left: calc(2rem + var(--space-3));
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.event details {
		flex-basis: 100%;
	}
	.retract {
		font-size: var(--font-size-sm);
		padding: 0 var(--space-2);
	}
</style>

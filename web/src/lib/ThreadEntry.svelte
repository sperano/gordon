<script lang="ts">
	// One transcript entry: a message (the owner's, an agent's, a comment, a
	// review, a notice) as a row with its author and body; an event (a run,
	// a pull request, a subtask, a command, a step) as one line.
	import { formatTime } from '../run/lib/format';
	import { age } from './inbox';
	import { avatarURL } from './avatar';
	import EntryBody from './EntryBody.svelte';
	import type { ImageSource } from './descriptionimages';
	import { MESSAGE_KINDS, refTask, type Branch } from './branch';
	import { detailLabel, type Progress } from './commands';
	import { entryAuthor, threadHref, type Entry } from './thread';

	interface Props {
		entry: Entry;
		/** The time the entry's age is counted to. */
		now: number;
		/** An ask's reply still being written (drafts.ts): shown quietly, with no chip, until its entry comes. */
		streaming?: boolean;
		/** How far a message sent through Gordon got (commands.ts progressOf). */
		progress?: Progress;
		/** Takes back the queued follow-up of Gordon message id; absent, or while one is being taken back, no button. */
		onretract?: (message: string) => void;
		/** The subtasks branched from this message (branch.ts branchesOf). */
		branches?: Branch[];
		/** Opens the form that branches this message into a subtask; absent, no button. */
		onbranch?: () => void;
		/** Branches into a plain new task rather than a subtask (the global chat's). */
		branchNew?: boolean;
		/** Where the image references of the entry's Markdown are served (the task's attachments). */
		images?: ImageSource;
	}

	let { entry, now, streaming = false, progress, onretract, branches = [], onbranch, branchNew = false, images }: Props = $props();

	const KIND_LABELS: Record<string, string> = {
		task_created: 'created the task',
		owner_message: '',
		// An agent's message is a reply by its place in the thread: no chip says so.
		agent_reply: '',
		comment: 'comment',
		review_verdict: 'review',
		notice: 'notice',
		pr_event: 'pull request',
		run_event: 'run',
		subtask_event: 'subtask',
		step: 'step',
		command: 'command'
	};

	const message = $derived(MESSAGE_KINDS.has(entry.kind));
	const label = $derived(KIND_LABELS[entry.kind] ?? entry.kind);
	const who = $derived(entryAuthor(entry));
	const avatar = $derived(avatarURL(who));
	let failedAvatar = $state<string | null>(null);
	const link = $derived(/^https:\/\//.test(entry.ref) ? entry.ref : undefined);
	/** The task an event names (a subtask branched from a message). */
	const task = $derived(refTask(entry.ref));
	/** A run's ref is its Kelos run name: kept for matching streams and search, not shown. */
	const shownRef = $derived(entry.kind === 'run_event' ? '' : entry.ref);
</script>

{#if message}
	<article class="message {entry.kind}" class:streaming aria-busy={streaming}>
		<span class="avatar" aria-hidden="true">{#if avatar && failedAvatar !== avatar}
				<img src={avatar} alt="" onerror={() => (failedAvatar = avatar)} />
			{:else}{who.slice(0, 1).toUpperCase()}{/if}</span
		>
		<div class="content">
			<header>
				<strong>{who}</strong>
				<time datetime={entry.at} title={formatTime(entry.at)}>{age(entry.at, now)}</time>
				{#if label}<span class="chip">{label}</span>{/if}
				{#if streaming}
					<!-- No chip: its progress is on the message it answers (commands.ts askProgress). -->
				{:else if progress}
					<span class="chip {progress.tone}" role="status" title={progress.title}>{progress.label}</span>
					{#if progress.retract && onretract}
						{@const message = progress.retract}
						<button type="button" class="retract" onclick={() => onretract(message)}>Retract</button>
					{/if}
				{:else if entry.detail}<span class="chip info">{detailLabel(entry.detail)}</span>{/if}
				{#if link}<a href={link} target="_blank" rel="noopener noreferrer">source</a>{/if}
				{#if onbranch}
					<button
						type="button"
						class="branch reveal"
						title={branchNew ? 'Create a task from this message' : 'Create a subtask of this task from this message'}
						onclick={onbranch}>{branchNew ? 'Branch into a new task' : 'Branch into subtask'}</button
					>
				{/if}
			</header>
			<EntryBody {entry} {images} />
			{#if branches.length > 0}
				<ul class="branches" aria-label="Subtasks branched from this message">
					{#each branches as b (b.key)}
						<li>
							{#if b.state === 'created'}
								<span class="chip success">branched</span>
								<a href={threadHref(b.task)}>{b.title || `task ${b.task}`}</a>
							{:else if b.state === 'refused'}
								<span class="chip danger" role="alert">branch {b.why}</span>
								<span>{b.title}</span>
							{:else}
								<span class="chip info" role="status"
									>{b.state === 'deciding' ? 'branching · waiting for Gordon to decide' : 'branching · Gordon is creating the subtask'}</span
								>
								<span>{b.title}</span>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	</article>
{:else}
	<div class="event {entry.kind}">
		<time datetime={entry.at} title={formatTime(entry.at)}>{age(entry.at, now)}</time>
		<span class="what">
			<span class="chip">{label}</span>
			{#if entry.author}<strong>{entry.author}</strong>{/if}
			{detailLabel(entry.detail)}
			{#if link}<a href={link} target="_blank" rel="noopener noreferrer">{entry.ref}</a>{:else if task}<a href={threadHref(task)}
					>{entry.body || `task ${task}`}</a
				>{:else if shownRef}<code
					>{shownRef}</code
				>{/if}
		</span>
		{#if entry.body !== '' && !task}
			<details>
				<summary>Details</summary>
				<EntryBody {entry} {images} />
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
		position: relative;
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: var(--radius-pill);
		background: var(--color-info-bg);
		color: var(--color-info);
		font-weight: 700;
		overflow: hidden;
	}
	.avatar img {
		width: 100%;
		height: 100%;
		object-fit: cover;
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
	.streaming .content :global(.body) {
		color: var(--color-muted);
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
	.retract,
	.branch {
		font-size: var(--font-size-sm);
		padding: 0 var(--space-2);
	}
	.branch {
		margin-left: auto;
		border-color: transparent;
		background: none;
		color: var(--color-muted);
	}
	/* The branch button, on a task page and in the global chat alike, is
	   noise until its message is pointed at or focused. Transparent rather
	   than hidden, so it stays in the tab order and the accessibility tree;
	   a touch screen, with no hover, keeps it visible. */
	@media (hover: hover) {
		.message:not(:hover):not(:focus-within) .branch.reveal {
			opacity: 0;
		}
	}
	.branches {
		list-style: none;
		margin: var(--space-2) 0 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--font-size-sm);
	}
	.branches li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
</style>

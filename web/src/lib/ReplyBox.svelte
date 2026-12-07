<script lang="ts">
	// The thread's reply box: a message to the task's responder. Ask (the
	// project's read-only ask lane, an answer in seconds) is the default;
	// do starts a follow-up run of the task's agent, as a `/gordon` comment
	// does. A sent message stays listed here until the transcript holds it.
	import { defaultMode, sendProblem, type MessageMode } from './commands';
	import type { Tracked } from './outbox.svelte';

	interface Props {
		project: string;
		/** The responders the task takes (the API's messageModes). */
		modes: MessageMode[];
		/** The messages sent and not yet in the transcript, oldest first. */
		pending: Tracked[];
		onsend: (mode: MessageMode, text: string) => void;
		onretry: (key: string) => void;
		/** Gives up a failed message; its text comes back for editing. */
		ondiscard: (key: string) => void;
	}

	let { project, modes, pending, onsend, onretry, ondiscard }: Props = $props();

	const MODE_LABELS: Record<MessageMode, string> = { ASK: 'ask', DO: 'do' };
	const MODE_HINTS: Record<MessageMode, string> = {
		ASK: 'Ask: the ask lane answers in seconds and changes nothing.',
		DO: "Do: the task's agent runs on this message, after the run answering the task."
	};
	const ALL_MODES: MessageMode[] = ['ASK', 'DO'];

	let text = $state('');
	let chosen = $state<MessageMode | undefined>();
	let problem = $state<string | undefined>();
	const mode = $derived(chosen && modes.includes(chosen) ? chosen : defaultMode(modes));
	const askOff = $derived(modes.length > 0 && !modes.includes('ASK'));

	function submit() {
		if (!mode) {
			return;
		}
		problem = sendProblem(text);
		if (problem) {
			return;
		}
		onsend(mode, text);
		text = '';
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			submit();
		}
	}

	function discard(item: Tracked) {
		if (text.trim() === '') {
			text = item.text;
		}
		ondiscard(item.key);
	}
</script>

<section class="reply" aria-label="Reply">
	{#if pending.length > 0}
		<ul class="pending" aria-label="Messages being sent">
			{#each pending as item (item.key)}
				<li class:failed={item.state === 'failed'}>
					<span class="chip {item.state === 'failed' ? 'danger' : 'info'}">{item.label}</span>
					<span class="text">{item.text}</span>
					{#if item.state === 'sending'}
						<span class="state" role="status">sending…</span>
					{:else if item.state === 'stored'}
						<span class="state" role="status">sent · waiting for Gordon to record it</span>
					{:else}
						<span class="state" role="alert">not sent: {item.error}</span>
						<button type="button" onclick={() => onretry(item.key)}>Retry</button>
						<button type="button" onclick={() => discard(item)}>Edit</button>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if modes.length === 0}
		<p class="off" role="note">
			No message can be sent: project {project} is not in Gordon's routing configuration, so no agent would read it.
		</p>
	{:else}
		<form
			onsubmit={(e) => {
				e.preventDefault();
				submit();
			}}
		>
			<fieldset class="modes">
				<legend>Send as</legend>
				{#each ALL_MODES as m (m)}
					<label title={MODE_HINTS[m]}>
						<input type="radio" name="reply-mode" value={m} checked={mode === m} disabled={!modes.includes(m)} onchange={() => (chosen = m)} />
						{MODE_LABELS[m]}
					</label>
				{/each}
			</fieldset>
			<textarea
				aria-label="Message"
				rows="3"
				placeholder="Reply… (Ctrl+Enter sends)"
				bind:value={text}
				onkeydown={keydown}
				oninput={() => (problem = undefined)}
			></textarea>
			<div class="foot">
				<p class="muted">
					{mode ? MODE_HINTS[mode] : ''}
					{#if askOff}<span class="ask-off">Project {project} has no ask lane, so ask is off.</span>{/if}
					<kbd>Ctrl</kbd>+<kbd>Enter</kbd> sends.
				</p>
				<button type="submit" class="primary" aria-keyshortcuts="Control+Enter Meta+Enter">Send</button>
			</div>
			{#if problem}
				<p class="problem" role="alert">{problem}</p>
			{/if}
		</form>
	{/if}
</section>

<style>
	.reply {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding-top: var(--space-4);
		border-top: 1px solid var(--color-border);
	}
	.pending {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.pending li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	.pending li.failed {
		background: var(--color-danger-bg);
	}
	.pending .text {
		flex: 1 1 12rem;
		min-width: 0;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.pending .state {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.pending .failed .state {
		color: var(--color-danger);
	}
	form {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.modes {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		margin: 0;
		padding: 0;
		border: none;
	}
	.modes legend {
		float: left;
		padding: 0;
		margin-right: var(--space-4);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
	}
	.foot {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-4);
	}
	.muted,
	.off {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.ask-off {
		color: var(--color-warning);
	}
	.problem {
		margin: 0;
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>

<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import { sendProblem } from './commands';
	import { trapTab } from './dialog';
	import EntryBody from './EntryBody.svelte';
	import { CHAT_POLL_MS, type ChatApi, type ChatEntry } from './chat';

	type ChatPoll = (read: () => void, ms: number) => () => void;
	const defaultChatPoll: ChatPoll = (read, ms) => {
		const timer = setInterval(read, ms);
		return () => clearInterval(timer);
	};

	interface Props {
		api: ChatApi;
		newKey?: () => string;
		onclose: () => void;
		pollMs?: number;
		poll?: ChatPoll;
	}

	let { api, newKey = () => crypto.randomUUID(), onclose, pollMs = CHAT_POLL_MS, poll = defaultChatPoll }: Props = $props();

	const uid = $props.id();
	let dialog: HTMLDivElement;
	let area: HTMLTextAreaElement;
	let transcript: HTMLDivElement;
	let entries = $state<ChatEntry[]>([]);
	let loaded = $state(false);
	let reading = false;
	let readQueued = false;
	let readError = $state<string | undefined>();
	let text = $state('');
	let sendError = $state<string | undefined>();
	let sending = $state(false);
	let heldKey: string | undefined;

	function message(entry: ChatEntry) {
		return {
			source: 'gordon',
			kind: entry.role === 'owner' ? 'owner_message' : 'agent_reply',
			body: entry.body
		};
	}

	async function scrollToEnd() {
		await tick();
		if (transcript) {
			transcript.scrollTop = transcript.scrollHeight;
		}
	}

	async function read() {
		if (reading) {
			readQueued = true;
			return;
		}
		reading = true;
		try {
			const page = await api.load();
			entries = page.entries;
			loaded = true;
			readError = undefined;
			await scrollToEnd();
		} catch (e) {
			readError = e instanceof Error ? e.message : String(e);
		} finally {
			reading = false;
			if (readQueued) {
				readQueued = false;
				void read();
			}
		}
	}

	async function submit() {
		const problem = sendProblem(text);
		if (problem) {
			sendError = problem;
			return;
		}
		sending = true;
		sendError = undefined;
		heldKey ??= newKey();
		try {
			await api.send(heldKey, text);
			text = '';
			heldKey = undefined;
			await read();
		} catch (e) {
			sendError = `Not sent: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			sending = false;
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			onclose();
			return;
		}
		if (e.target === area && e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			void submit();
			return;
		}
		trapTab(e, dialog);
	}

	onMount(() => {
		const opener = document.activeElement;
		area.focus();
		void read();
		const stop = poll(() => void read(), pollMs);
		return () => {
			stop();
			if (opener instanceof HTMLElement) {
				opener.focus();
			}
		};
	});
</script>

<div class="backdrop" role="presentation" onclick={onclose}></div>
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
	bind:this={dialog}
	class="dialog surface"
	role="dialog"
	aria-modal="true"
	aria-labelledby={`${uid}-title`}
	tabindex="-1"
	onkeydown={keydown}
>
	<header class="head">
		<div>
			<h2 id={`${uid}-title`}>Chat</h2>
			<p>One conversation across every Gordon-managed project.</p>
		</div>
		<button type="button" class="close" aria-label="Close" onclick={onclose}>×</button>
	</header>
	<div class="transcript" bind:this={transcript} role="log" aria-label="Conversation" aria-live="polite">
		{#if !loaded && !readError}
			<p class="muted">Reading the conversation…</p>
		{:else if entries.length === 0 && !readError}
			<p class="muted">Start the conversation.</p>
		{/if}
		{#each entries as entry (entry.id)}
			<article class:owner={entry.role === 'owner'}>
				<header>
					<strong>{entry.author || (entry.role === 'owner' ? 'You' : 'Gordon')}</strong>
					<time datetime={entry.at}>{formatTime(entry.at)}</time>
				</header>
				<EntryBody entry={message(entry)} />
			</article>
		{/each}
		{#if readError}
			<div class="read-error">
				<p role="alert">Could not read the conversation: {readError}</p>
				<button type="button" onclick={() => void read()}>Try again</button>
			</div>
		{/if}
	</div>
	<form
		onsubmit={(e) => {
			e.preventDefault();
			void submit();
		}}
	>
		<textarea
			bind:this={area}
			bind:value={text}
			aria-label="Message"
			rows="3"
			placeholder="Ask anything… (Ctrl+Enter sends)"
			disabled={sending}
			oninput={() => {
				heldKey = undefined;
				sendError = undefined;
			}}
		></textarea>
		<div class="composer-foot">
			<span class="muted"><kbd>Ctrl</kbd>+<kbd>Enter</kbd> sends.</span>
			<button type="submit" class="primary" aria-keyshortcuts="Control+Enter Meta+Enter" disabled={sending}
				>{sending ? 'Sending…' : 'Send'}</button
			>
		</div>
		{#if sendError}<p class="problem" role="alert">{sendError}</p>{/if}
	</form>
</div>

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 10;
		background: var(--color-shadow);
		opacity: 0.6;
	}
	.dialog {
		position: fixed;
		top: 5vh;
		left: 50%;
		z-index: 11;
		display: grid;
		grid-template-rows: auto minmax(10rem, 1fr) auto;
		box-sizing: border-box;
		width: min(48rem, calc(100vw - var(--space-8)));
		height: min(90vh, 52rem);
		transform: translateX(-50%);
	}
	.head,
	.composer-foot,
	article header {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-3);
	}
	.head h2,
	.head p,
	.read-error p,
	.problem {
		margin: 0;
	}
	.head p,
	time,
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.close {
		border: none;
		background: none;
		font-size: var(--font-size-lg);
	}
	.transcript {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		margin: var(--space-4) calc(-1 * var(--space-2));
		padding: 0 var(--space-2);
		overflow-y: auto;
	}
	article {
		align-self: flex-start;
		max-width: 90%;
		padding: var(--space-3);
		border-radius: var(--radius);
		background: var(--color-surface-sunken);
	}
	article.owner {
		align-self: flex-end;
		background: var(--color-selected);
	}
	article header {
		margin-bottom: var(--space-2);
	}
	form {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding-top: var(--space-3);
		border-top: 1px solid var(--color-border);
	}
	textarea {
		box-sizing: border-box;
		width: 100%;
		resize: vertical;
	}
	.read-error,
	.problem {
		color: var(--color-danger);
	}
	.read-error {
		display: flex;
		align-items: baseline;
		gap: var(--space-2);
	}
</style>

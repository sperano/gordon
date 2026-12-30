<script lang="ts">
	// The global chat's header, in place of a task's: its name and the
	// model its Session runs, beside its variant, and the model it is
	// switching to while Gordon replaces the Session (read again until the
	// switch is over). Settings chooses the model. With restart, a button
	// restarts the Session.
	import { onMount } from 'svelte';
	import ChatRestart from './ChatRestart.svelte';
	import type { Receipt } from './commands';
	import { failure } from './newtask';
	import { modelLine, SWITCH_POLL_MS, type GlobalChatApi, type GlobalChatSession } from './globalchat';
	import { pollSwitch, SessionReads, SWITCH_POLL_LIMIT_MS } from './switchpoll';

	interface Props {
		/** Reads the Session; without it the header names the chat alone. */
		api?: GlobalChatApi;
		/** How often it reads the Session again while it is switching. */
		pollMs?: number;
		/** How long it reads a switch again at most. */
		pollLimitMs?: number;
		/** Sends the Session's restart under key; without it there is no Restart button. */
		restart?: (key: string) => Promise<Receipt>;
		newKey?: () => string;
	}

	let {
		api,
		pollMs = SWITCH_POLL_MS,
		pollLimitMs = SWITCH_POLL_LIMIT_MS,
		restart,
		newKey = () => crypto.randomUUID()
	}: Props = $props();

	/** Undefined before the first read; null when the Session is deployed with Kelos. */
	let session = $state<GlobalChatSession | null | undefined>();
	let error = $state<string | undefined>();
	const line = $derived(session ? modelLine(session) : undefined);
	/** Only a change of this restarts the switch poll, so an answer does not reset its limit. */
	const switching = $derived(session?.switching === true);

	const reads = new SessionReads(
		(chat) => {
			session = chat.session;
			error = undefined;
		},
		(e) => {
			error = failure(e);
		}
	);

	onMount(() => {
		const chat = api;
		if (chat) {
			void reads.run(() => chat.load());
		}
	});

	// A switch ends without any event on the task: read the Session again until it does.
	$effect(() => {
		const chat = api;
		if (!chat || !switching) {
			return;
		}
		return pollSwitch(reads, () => chat.load(), pollMs, pollLimitMs);
	});
</script>

<header class="chat-header">
	<div class="title">
		<h2>Global chat</h2>
		{#if restart}
			<ChatRestart session={null} {restart} {newKey} />
		{/if}
	</div>
	{#if line}
		<p class="model">
			{#if line.running}
				<span class="chip info" title="The variant the global Session runs">{line.running.variant}</span>
				<code title="Its model">{line.running.model}</code>
			{/if}
			{#if line.switchingTo}
				<span class="chip warning" role="status">switching to <code>{line.switchingTo.model}</code></span>
			{/if}
		</p>
	{/if}
	{#if error}
		<p class="error" role="alert">Could not read the global Session: {error}</p>
	{/if}
</header>

<style>
	.chat-header {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.title {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-4);
	}
	h2,
	p {
		margin: 0;
	}
	.model {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--font-size-sm);
	}
	.error {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

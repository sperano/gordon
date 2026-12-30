<script lang="ts">
	// A project's chat header, in place of a task's: the chat's name and
	// the ask Session answering it, with the variant it runs. With
	// restart, a button restarts that Session.
	import { onMount } from 'svelte';
	import ChatRestart from './ChatRestart.svelte';
	import type { Receipt } from './commands';
	import { failure } from './newtask';
	import type { ProjectChat, ProjectChatApi } from './projectchat';

	interface Props {
		project: string;
		/** Reads the chat's Session; without it the header names the chat alone. */
		api?: ProjectChatApi;
		/** Sends the Session's restart under key; without it there is no Restart button. */
		restart?: (key: string) => Promise<Receipt>;
		newKey?: () => string;
	}

	let { project, api, restart, newKey = () => crypto.randomUUID() }: Props = $props();

	let chat = $state<ProjectChat | undefined>();
	let error = $state<string | undefined>();

	onMount(() => {
		const chats = api;
		if (!chats) {
			return;
		}
		let stopped = false;
		chats
			.open(project)
			.then((c) => {
				if (!stopped) {
					chat = c;
				}
			})
			.catch((e: unknown) => {
				if (!stopped) {
					error = failure(e);
				}
			});
		return () => {
			stopped = true;
		};
	});
</script>

<header class="chat-header">
	<div class="title">
		<h2>{project} chat</h2>
		{#if restart}
			<ChatRestart session={chat?.session ?? null} {restart} {newKey} />
		{/if}
	</div>
	{#if chat}
		<p class="session">
			<span class="chip info" title="The variant the project's chat Session runs">{chat.variant}</span>
			<code title="The project's chat Session">{chat.session}</code>
		</p>
	{/if}
	{#if error}
		<p class="error" role="alert">Could not read the project's Session: {error}</p>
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
	.session {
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

<script lang="ts">
	// The global chat's page (/chat): it reads the global chat task's id,
	// then shows that task's thread (TaskPage, which branches on its kind).
	import { onMount, type Snippet } from 'svelte';
	import { failure } from './newtask';
	import type { GlobalChatApi } from './globalchat';

	interface Props {
		api: GlobalChatApi;
		/** The task page of the global chat task, by its id. */
		thread: Snippet<[string]>;
	}

	let { api, thread }: Props = $props();

	let id = $state<string | undefined>();
	let error = $state<string | undefined>();

	async function read() {
		error = undefined;
		try {
			id = (await api.load()).id;
		} catch (e) {
			error = failure(e);
		}
	}

	onMount(() => void read());
</script>

{#if id}
	{@render thread(id)}
{:else if error}
	<div class="error" role="alert">
		<p>Could not read the global chat: {error}</p>
		<button type="button" onclick={read}>Try again</button>
	</div>
{:else}
	<p class="loading">Reading the global chat…</p>
{/if}

<style>
	.loading {
		color: var(--color-muted);
	}
	.error {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.error p {
		margin: 0;
	}
</style>

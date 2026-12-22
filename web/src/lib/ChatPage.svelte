<script lang="ts">
	// A chat's page: the global chat's (/chat) or a project's
	// (/chat/{project}). It reads the chat task's id (a project's is
	// created on its first open), then shows that task's thread (TaskPage,
	// which branches on its kind), under a picker of every chat.
	import { type Snippet } from 'svelte';
	import { failure } from './newtask';
	import type { GlobalChatApi } from './globalchat';
	import { chatHref, type ProjectChatApi } from './projectchat';

	interface Props {
		api: GlobalChatApi;
		/** Opens a project's chat and lists the projects that have one. */
		projectChats?: ProjectChatApi;
		/** The project whose chat this is; null for the global chat. */
		project?: string | null;
		/** The task page of the chat task, by its id. */
		thread: Snippet<[string]>;
	}

	let { api, projectChats, project = null, thread }: Props = $props();

	let id = $state<string | undefined>();
	let error = $state<string | undefined>();
	/** The projects the picker offers; empty until read, or when they cannot be. */
	let projects = $state<string[]>([]);
	const name = $derived(project === null ? 'the global chat' : `the ${project} chat`);

	async function read(of: string | null) {
		id = undefined;
		error = undefined;
		try {
			const next = of === null ? (await api.load()).id : await openProject(of);
			if (of === project) {
				id = next;
			}
		} catch (e) {
			if (of === project) {
				error = failure(e);
			}
		}
	}

	async function openProject(of: string): Promise<string> {
		if (!projectChats) {
			throw new Error('no project chat API');
		}
		return (await projectChats.open(of)).id;
	}

	$effect(() => void read(project));

	$effect(() => {
		const chats = projectChats;
		if (!chats) {
			return;
		}
		let stopped = false;
		// The picker is a convenience: without its list, the page still shows its chat.
		chats
			.projects()
			.then((names) => {
				if (!stopped) {
					projects = names;
				}
			})
			.catch(() => undefined);
		return () => {
			stopped = true;
		};
	});
</script>

{#if projects.length > 0}
	<nav class="picker" aria-label="Chats">
		<a href={chatHref(null)} aria-current={project === null ? 'page' : undefined}>Global</a>
		{#each projects as p (p)}
			<a href={chatHref(p)} aria-current={project === p ? 'page' : undefined}>{p}</a>
		{/each}
	</nav>
{/if}

{#if id}
	{#key id}
		{@render thread(id)}
	{/key}
{:else if error}
	<div class="error" role="alert">
		<p>Could not read {name}: {error}</p>
		<button type="button" onclick={() => read(project)}>Try again</button>
	</div>
{:else}
	<p class="loading">Reading {name}…</p>
{/if}

<style>
	.picker {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-bottom: var(--space-4);
		font-size: var(--font-size-sm);
	}
	.picker a {
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-fg);
		text-decoration: none;
	}
	.picker a:hover {
		text-decoration: underline;
	}
	.picker a[aria-current='page'] {
		font-weight: 700;
		background: var(--color-surface-sunken);
	}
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

<script lang="ts">
	// One tag of the settings page's tags: its colour and name, saved
	// together, and its deletion, asked first.
	import { failure } from './newtask';
	import { MAX_TAG_LENGTH, normalizeTag, type Tag, type TagsApi } from './tags';

	interface Props {
		tag: Tag;
		api: TagsApi;
		/** Called once a save or deletion went through: the list is read again. */
		onchange: () => void;
	}

	let { tag, api, onchange }: Props = $props();

	// A fresh row for each read (keyed by name), so the draft starts from the tag.
	// svelte-ignore state_referenced_locally
	let name = $state(tag.name);
	// svelte-ignore state_referenced_locally
	let color = $state(tag.color);
	let confirming = $state(false);
	let busy = $state(false);
	let error = $state<string | undefined>();

	const changed = $derived(normalizeTag(name) !== tag.name || color !== tag.color);

	async function run(write: () => Promise<unknown>) {
		busy = true;
		error = undefined;
		try {
			await write();
			onchange();
		} catch (e) {
			error = failure(e);
		} finally {
			busy = false;
		}
	}

	function save(e: SubmitEvent) {
		e.preventDefault();
		void run(() => api.update(tag.name, name, color));
	}
</script>

<li>
	<form onsubmit={save}>
		<input type="color" aria-label="Colour of {tag.name}" bind:value={color} disabled={busy} />
		<input type="text" aria-label="Name of {tag.name}" maxlength={MAX_TAG_LENGTH} bind:value={name} disabled={busy} />
		<span class="count">{tag.tasks === 1 ? '1 task' : `${tag.tasks} tasks`}</span>
		<button type="submit" disabled={busy || !changed || name.trim() === ''}>Save</button>
		{#if confirming}
			<span role="alert">Take {tag.name} off {tag.tasks === 1 ? '1 task' : `${tag.tasks} tasks`} and delete it?</span>
			<button type="button" class="danger" disabled={busy} onclick={() => run(() => api.remove(tag.name))}>Delete</button>
			<button type="button" disabled={busy} onclick={() => (confirming = false)}>Keep</button>
		{:else}
			<button type="button" disabled={busy} onclick={() => (confirming = true)}>Delete…</button>
		{/if}
	</form>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</li>

<style>
	form {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	input[type='color'] {
		width: 2rem;
		padding: 0;
	}
	.count {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.danger {
		color: var(--color-danger);
	}
	.error {
		margin: var(--space-1) 0 0;
		color: var(--color-danger);
	}
</style>

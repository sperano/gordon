<script lang="ts">
	// One tag of the settings page's tags: its colour and name, saved
	// together, and its deletion, asked first.
	import { failure } from './newtask';
	import { normalizeTag, type Refusal, type Tag, type TagsApi } from './tags';

	interface Props {
		tag: Tag;
		api: TagsApi;
		/** The colours offered before the free picker. */
		presets: string[];
		/**
		 * Called once a save or deletion went through or was refused: the
		 * list is read again, so a tag renamed or deleted elsewhere shows
		 * as it now is instead of failing every retry. `refused` is the
		 * refusal, for the card to show should this row not survive the
		 * read. The row stays disabled until it settles, so a second Save
		 * never sends the name this one just replaced.
		 */
		onchange: (refused?: Refusal) => Promise<void> | void;
	}

	let { tag, api, presets, onchange }: Props = $props();

	// A fresh row for each name and colour read (TagsCard keys the rows by
	// both), so the draft starts from the tag as it is stored.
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
		let refused: Refusal | undefined;
		try {
			await write();
		} catch (e) {
			error = failure(e);
			refused = { tag: tag.name, error };
		}
		try {
			await onchange(refused);
		} finally {
			busy = false;
		}
	}

	// The colour is sent only when the draft changed it, so a rename keeps
	// a recolour made elsewhere since this row was read.
	function save(e: SubmitEvent) {
		e.preventDefault();
		void run(() => api.update(tag.name, name, color !== tag.color ? color : null));
	}
</script>

<li>
	<form onsubmit={save}>
		{#each presets as preset (preset)}
			<button
				type="button"
				class="preset"
				style:background={preset}
				title={preset}
				aria-label="Colour {preset} for {tag.name}"
				aria-pressed={color === preset}
				disabled={busy}
				onclick={() => (color = preset)}
			></button>
		{/each}
		<input type="color" aria-label="Colour of {tag.name}" bind:value={color} disabled={busy} />
		<input type="text" aria-label="Name of {tag.name}" bind:value={name} disabled={busy} />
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
	.preset {
		width: 1.25rem;
		height: 1.25rem;
		padding: 0;
		border: 1px solid var(--color-border);
		border-radius: 50%;
	}
	.preset[aria-pressed='true'] {
		outline: 2px solid var(--color-accent);
		outline-offset: 1px;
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

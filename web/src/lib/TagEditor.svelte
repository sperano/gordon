<script lang="ts">
	// The task header's tags: each tag with a button taking it off, and a
	// field adding one (an existing tag's name, read once the field is
	// first focused and offered as it is typed,
	// or a new one, which Gordon creates in its next colour), each change
	// written at once.
	import TagChip from './TagChip.svelte';
	import { MAX_TASK_TAGS, withTag, withoutTag, type TagsApi, type TagsState } from './tags';
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		api: TagsApi;
		/** The task's tags as the write answered them. */
		onchange: (state: TagsState) => void;
	}

	let { task, api, onchange }: Props = $props();

	/** The datalist of the existing tags' names. */
	const LIST_ID = 'tag-names';

	let known = $state<string[]>([]);
	let name = $state('');
	let busy = $state(false);
	let error = $state<string | undefined>();

	const tags = $derived(task.tags ?? []);
	const full = $derived(tags.length >= MAX_TASK_TAGS);

	let listed = false;

	/** Reads the existing tags once, when the field is first focused; a
	 * failed read is tried again on the next focus. */
	function listKnown() {
		if (listed) {
			return;
		}
		listed = true;
		api.list().then(
			(all) => (known = all.map((t) => t.name)),
			() => {
				// Without the list the field still takes any name.
				listed = false;
			}
		);
	}

	async function write(names: string[]) {
		busy = true;
		error = undefined;
		try {
			onchange(await api.set(task.id, names));
			// A name written is suggested again once taken off the task.
			known = [...new Set([...known, ...names])].sort();
			return true;
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			busy = false;
		}
	}

	async function add(e: SubmitEvent) {
		e.preventDefault();
		const names = withTag(tags, name);
		if (names.length === tags.length) {
			name = '';
			return;
		}
		if (await write(names)) {
			name = '';
		}
	}
</script>

<div class="tags" role="group" aria-label="Tags">
	{#each tags as tag (tag.name)}
		<span class="tag">
			<TagChip {tag} />
			<button
				type="button"
				class="remove"
				aria-label="Remove tag {tag.name}"
				disabled={busy}
				onclick={() => write(withoutTag(tags, tag.name))}>×</button
			>
		</span>
	{/each}
	{#if !full}
		<form onsubmit={add}>
			<input
				type="text"
				placeholder="Add a tag"
				aria-label="Add a tag"
				list={LIST_ID}
				bind:value={name}
				onfocus={listKnown}
				disabled={busy}
			/>
			<datalist id={LIST_ID}>
				{#each known.filter((k) => !tags.some((t) => t.name === k)) as k (k)}
					<option value={k}></option>
				{/each}
			</datalist>
			<button type="submit" disabled={busy || name.trim() === ''}>Add</button>
		</form>
	{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</div>

<style>
	.tags {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
		font-size: var(--font-size-sm);
	}
	.tag {
		display: inline-flex;
		align-items: center;
	}
	.remove {
		padding: 0 var(--space-1);
		border: none;
		background: none;
		color: var(--color-muted);
		cursor: pointer;
	}
	form {
		display: flex;
		gap: var(--space-1);
	}
	input {
		width: 10rem;
	}
	.error {
		flex-basis: 100%;
		margin: 0;
		color: var(--color-danger);
	}
</style>

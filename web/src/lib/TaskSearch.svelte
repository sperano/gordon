<script lang="ts">
	// A task picker's search: a text field and the tasks it matches, by a
	// part of the title or an id. Enter picks the first match. Shared by
	// the new-task form's relations and the relation editors.
	import { onDestroy, onMount } from 'svelte';
	import { SEARCH_DEBOUNCE_MS } from './newtask';
	import { failure, type RelationTask } from './newtask';

	interface Props {
		/** The field's id, for the label its owner draws; without one, label names it. */
		id?: string;
		/** What the field and its list are called. */
		label: string;
		placeholder?: string;
		disabled?: boolean;
		/** What the field starts with, searched at once. */
		initial?: string;
		/** The tasks matching what is typed. */
		search: (query: string) => Promise<RelationTask[]>;
		onpick: (task: RelationTask) => void;
		/** Escape was pressed; what was typed is passed. */
		oncancel?: (query: string) => void;
		/** Reads each text typed before it is searched; true takes the event (the picker closes). */
		ontyped?: (query: string) => boolean;
	}

	let {
		id,
		label,
		placeholder = 'Search a title or type an id',
		disabled = false,
		initial = '',
		search,
		onpick,
		oncancel,
		ontyped
	}: Props = $props();

	// svelte-ignore state_referenced_locally
	let query = $state(initial);
	let found = $state<RelationTask[] | undefined>();
	let error = $state<string | undefined>();
	let input: HTMLInputElement;

	export function focus() {
		input.focus();
	}

	let timer: ReturnType<typeof setTimeout> | undefined;

	/** Searches the text typed once the typing pauses for SEARCH_DEBOUNCE_MS. */
	function typed() {
		const of = query;
		clearTimeout(timer);
		if (ontyped?.(of)) {
			return;
		}
		if (of.trim() === '') {
			found = undefined;
			error = undefined;
			return;
		}
		timer = setTimeout(() => void run(of), SEARCH_DEBOUNCE_MS);
	}

	/** Searches of; an answer to an older text is dropped. */
	async function run(of: string) {
		try {
			const tasks = await search(of);
			if (of === query) {
				found = tasks;
				error = undefined;
			}
		} catch (e) {
			if (of === query) {
				found = undefined;
				error = `Could not read the tasks: ${failure(e)}`;
			}
		}
	}

	function pick(task: RelationTask) {
		clearTimeout(timer);
		onpick(task);
		query = '';
		found = undefined;
		input?.focus();
	}

	function keydown(e: KeyboardEvent) {
		// Enter picks the first match instead of submitting a form.
		if (e.key === 'Enter' && !e.ctrlKey && !e.metaKey) {
			e.preventDefault();
			if (found && found.length > 0) {
				pick(found[0]);
			}
		} else if (e.key === 'Escape' && oncancel) {
			e.preventDefault();
			e.stopPropagation();
			oncancel(query);
		}
	}

	onMount(() => {
		if (query !== '') {
			void run(query);
		}
	});

	onDestroy(() => clearTimeout(timer));
</script>

<input
	bind:this={input}
	bind:value={query}
	{id}
	type="search"
	autocomplete="off"
	aria-label={id ? undefined : label}
	{placeholder}
	{disabled}
	oninput={typed}
	onkeydown={keydown}
/>
{#if error}
	<p class="error" role="alert">{error}</p>
{:else if found}
	{#if found.length === 0}
		<p class="none" role="status">No task matches.</p>
	{:else}
		<ul class="found" aria-label={`${label}: matching tasks`}>
			{#each found as task (task.id)}
				<li>
					<button type="button" onclick={() => pick(task)}>
						<span class="id">#{task.id}</span>
						{task.title}
						<span class="where">{task.project}</span>
					</button>
				</li>
			{/each}
		</ul>
	{/if}
{/if}

<style>
	.found {
		list-style: none;
		margin: 0;
		padding: 0;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	.found button {
		display: block;
		width: 100%;
		border: none;
		border-radius: 0;
		text-align: left;
	}
	.found button:hover {
		background: var(--color-hover);
	}
	.id,
	.where,
	.none {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.none,
	.error {
		margin: 0;
	}
	.error {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>

<script lang="ts">
	// Relating a task in two explicit steps: find the other task, then say
	// how it relates. Nothing is sent before a kind is chosen; a kind the
	// page can see is wrong says why instead.
	import { onMount, tick } from 'svelte';
	import type { RelationTask } from './newtask';
	import { KIND_LABELS, type EditKind } from './relations';
	import TaskSearch from './TaskSearch.svelte';

	interface Props {
		kinds: EditKind[];
		/** The tasks matching what is typed. */
		search: (query: string) => Promise<RelationTask[]>;
		/** What the search starts with. */
		initial?: string;
		/** Why the page does not send this relation; undefined when it does. */
		problem: (kind: EditKind, task: RelationTask) => string | undefined;
		onadd: (kind: EditKind, task: RelationTask) => void;
		/** Closed without a relation; what was typed in the search is passed. */
		oncancel: (query: string) => void;
		/** Reads each text typed in the search; true takes it (the adder closes). */
		ontyped?: (query: string) => boolean;
	}

	let { kinds, search, initial = '', problem, onadd, oncancel, ontyped }: Props = $props();

	/** What each kind makes of the task picked. */
	const KIND_HINTS: Record<EditKind, string> = {
		PARENT: "It becomes this task's parent",
		SUBTASK: "It becomes this task's subtask",
		BLOCKED_BY: 'This task waits for it',
		BLOCKING: 'It waits for this task',
		RELATED: 'The two are related, neither waits'
	};

	let picked = $state<RelationTask | undefined>();
	let refused = $state<string | undefined>();
	let field = $state<TaskSearch | undefined>();
	let kindRow = $state<HTMLDivElement | undefined>();

	async function pick(task: RelationTask) {
		picked = task;
		refused = undefined;
		await tick();
		kindRow?.querySelector('button')?.focus();
	}

	function choose(kind: EditKind) {
		if (!picked) {
			return;
		}
		refused = problem(kind, picked);
		if (refused === undefined) {
			onadd(kind, picked);
		}
	}

	async function again() {
		picked = undefined;
		refused = undefined;
		await tick();
		field?.focus();
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			oncancel('');
		}
	}

	onMount(() => field?.focus());
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="adder" role="group" aria-label="Relate a task" onkeydown={keydown}>
	{#if picked}
		<p class="picked">
			<span class="id">#{picked.id}</span>
			{picked.title}
			<span class="where">{picked.project}</span>
		</p>
		<div class="kinds" role="group" aria-label="How it relates" bind:this={kindRow}>
			<span class="lead">Relate it as</span>
			{#each kinds as kind (kind)}
				<button type="button" title={KIND_HINTS[kind]} onclick={() => choose(kind)}>{KIND_LABELS[kind]}</button>
			{/each}
			<button type="button" class="quiet" onclick={again}>Another task</button>
			<button type="button" class="quiet" onclick={() => oncancel('')}>Cancel</button>
		</div>
		{#if refused}
			<p class="refused" role="alert">{refused}</p>
		{/if}
	{:else}
		<div class="find">
			<TaskSearch bind:this={field} label="Task to relate" {initial} {search} onpick={pick} {oncancel} {ontyped} />
		</div>
		<button type="button" class="quiet" onclick={() => oncancel('')}>Cancel</button>
	{/if}
</div>

<style>
	.adder {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	.find {
		flex: 1 1 16rem;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.picked,
	.refused {
		flex-basis: 100%;
		margin: 0;
	}
	.kinds {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.id,
	.where,
	.lead {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.quiet {
		border-color: transparent;
		background: none;
		color: var(--color-muted);
	}
	.refused {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>

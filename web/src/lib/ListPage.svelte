<script lang="ts">
	// The list view of a project's tasks (every project's without one),
	// a list and a table view in one: a sortable table of the
	// board's tasks, its columns and closed tasks the owner's choice.
	import { onDestroy, onMount } from 'svelte';
	import ListControls from './ListControls.svelte';
	import ListTable from './ListTable.svelte';
	import ViewSwitch from './ViewSwitch.svelte';
	import { FOLLOW_MS, FOLLOW_READS, REFRESH_MS, type BoardPage } from './board';
	import { BoardReader } from './boardreader.svelte';
	import { forget, navigate, remember, ROW_LINK } from './keynav';
	import { poll } from './poll';
	import {
		listHref,
		loadPrefs,
		LIST_STORAGE_KEY,
		nextSort,
		parsePrefs,
		rowShows,
		rowsOf,
		savePrefs,
		sortRows,
		unlisted,
		type ListPrefs,
		type SortColumn
	} from './tasklist';
	import { tagsOf } from './tags';
	import { localStore } from './theme';

	interface Props {
		/** The list's project; null for every project's. */
		project: string | null;
		/** Reads the tasks (loadBoard bound to fetch). */
		load: (project: string | null) => Promise<BoardPage>;
		/** The clock the ages are measured against, read at each refresh. */
		now: () => number;
		/** Where the owner's columns, sort and closed choice are kept (localStorage). */
		store?: Storage;
		refreshMs?: number;
		/** How often it reads while a task created here has not shown yet. */
		followMs?: number;
		/** How many such reads it makes before leaving the task to refreshMs. */
		followReads?: number;
	}

	let {
		project,
		load,
		now,
		store = localStore(),
		refreshMs = REFRESH_MS,
		followMs = FOLLOW_MS,
		followReads = FOLLOW_READS
	}: Props = $props();

	// The props are read once: the app mounts a new page for another project.
	// svelte-ignore state_referenced_locally
	const reader = new BoardReader({ load: () => load(project), now, what: 'the tasks', followMs, followReads });
	// svelte-ignore state_referenced_locally
	let prefs = $state<ListPrefs>(loadPrefs(store));
	let filter = $state('');
	let tag = $state('');

	const rows = $derived(
		reader.page
			? sortRows(
					rowsOf(reader.page.board).filter((r) => rowShows(r, filter, prefs.showClosed, tag)),
					prefs.sort
				)
			: []
	);
	// The tags of the rows the closed-tasks switch admits: a tag only closed
	// tasks carry is not offered while they are hidden.
	const tagChoices = $derived(
		reader.page ? tagsOf(rowsOf(reader.page.board).filter((r) => rowShows(r, '', prefs.showClosed)).map((r) => r.task)) : []
	);
	const missing = $derived(reader.page ? unlisted(reader.page.board, prefs.showClosed) : 0);

	function change(next: ListPrefs) {
		prefs = next;
		savePrefs(store, next);
	}

	/** Another tab saved its choice, or cleared the storage (key null):
	 * this one takes it, so its next save does not write back the copy
	 * read at mount. */
	function reload(e: StorageEvent) {
		if (e.key === LIST_STORAGE_KEY || e.key === null) {
			prefs = parsePrefs(e.newValue);
		}
	}

	function sortBy(column: SortColumn) {
		change({ ...prefs, sort: nextSort(prefs.sort, column) });
	}

	/** A task was stored for creation in taskProject: when this list
	 * shows that project, it reads until one more task is on it. */
	export function created(taskProject: string) {
		reader.created(project, taskProject);
	}

	let container = $state<HTMLElement | undefined>();

	/** The arrow keys (and j/k) move between the rows' task links. */
	function keydown(e: KeyboardEvent) {
		if (container) {
			navigate(e, container, ROW_LINK);
		}
	}

	/** Keeps the place of a focused row a refresh removes. */
	function focusin(e: FocusEvent) {
		if (container) {
			remember(e, container, ROW_LINK);
		}
	}

	/** Lets go of that place once the focus leaves the rows by choice. */
	function focusout() {
		if (container) {
			forget(container);
		}
	}

	onDestroy(() => reader.stop());

	// A hidden tab skips its reads and catches up when shown again.
	onMount(() => poll(() => void reader.refresh(), refreshMs));
</script>

<svelte:window onstorage={reload} onkeydown={keydown} />

<div class="list-page" bind:this={container} onfocusin={focusin} onfocusout={focusout}>
	<nav class="projects" aria-label="Projects">
		<a href={listHref(null)} aria-current={project === null ? 'page' : undefined}>All projects</a>
		{#each reader.page?.projects ?? [] as p (p.name)}
			<a href={listHref(p.name)} aria-current={project === p.name ? 'page' : undefined}>{p.name}</a>
		{/each}
	</nav>
	<ViewSwitch {project} current="list" />
	<ListControls {prefs} bind:filter bind:tag tags={tagChoices} onchange={change} />
	{#if reader.error}
		<p class="error" role="alert">{reader.error}</p>
	{/if}
	{#if reader.page}
		<ListTable {rows} columns={prefs.columns} sort={prefs.sort} now={reader.readAt} onsort={sortBy} />
		{#if missing > 0}
			<p class="hint">
				{missing === 1 ? '1 older task is' : `${missing} older tasks are`} not listed: only each status’s most recently
				changed tasks are read.
			</p>
		{/if}
	{:else if !reader.error}
		<p class="hint">Reading the tasks…</p>
	{/if}
</div>

<style>
	.list-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.projects {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.projects a[aria-current='page'] {
		font-weight: 700;
		text-decoration: none;
	}
	.hint {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

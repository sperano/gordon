<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import NewTaskForm from './NewTaskForm.svelte';
	import QuickAdd from './QuickAdd.svelte';
	import {
		emptyDraft,
		failure,
		projectOptions,
		readProject,
		storeProject,
		type Draft,
		type NewTaskApi,
		type NewTaskProject
	} from './newtask';
	import { localStore } from './theme';

	interface Props {
		api: NewTaskApi;
		/** What it opens on: the quick-add line, or the full form. */
		start: 'line' | 'form';
		/** The project of the page it was opened from, when it has one. */
		project?: string | null;
		newKey?: () => string;
		storage?: Pick<Storage, 'getItem' | 'setItem'> | undefined;
		/** The view changed (the line gave way to the form). */
		onview?: (view: 'line' | 'form') => void;
		/** A task was stored for creation in project. */
		oncreated?: (project: string) => void;
		/** Gordon created the stored task, of Gordon id id: the caller opens its page. */
		onopen?: (id: string) => void;
	}

	let { api, start, project = null, newKey = () => crypto.randomUUID(), storage = localStore(), onview, oncreated, onopen }: Props = $props();

	let options = $state<NewTaskProject[] | undefined>();
	let error = $state<string | undefined>();
	let view = $state<'line' | 'form'>(untrack(() => start));
	let draft = $state<Draft | undefined>();
	let notCarried = $state<string[]>([]);

	/** The project a new task goes to unless it names one: the page's,
	 * else the last one used, when the API still lists it. */
	const fallback = $derived.by(() => {
		const known = (name: string | null) => (name !== null && options && projectOptions(options, name) ? name : null);
		return known(project) ?? known(readProject(storage));
	});

	async function read() {
		error = undefined;
		try {
			options = await api.options();
		} catch (e) {
			error = `Could not read the projects: ${failure(e)}`;
		}
	}

	function openForm(from: Draft, flagged: string[]) {
		draft = from;
		notCarried = flagged;
		view = 'form';
		onview?.('form');
	}

	function stored(to: string) {
		storeProject(storage, to);
		oncreated?.(to);
	}

	onMount(() => void read());
</script>

{#if error}
	<p class="error" role="alert">{error}</p>
	<button type="button" onclick={read}>Try again</button>
{:else if !options}
	<p class="loading">Reading the projects…</p>
{:else if options.length === 0}
	<p class="loading">No project is configured: there is nowhere to create a task.</p>
{:else if view === 'line'}
	<QuickAdd
		{options}
		project={fallback}
		parse={api.parse}
		create={api.create}
		outcome={api.outcome}
		{newKey}
		onform={openForm}
		oncreated={stored}
		{onopen}
	/>
{:else}
	<NewTaskForm
		{options}
		initial={draft ?? emptyDraft(options, fallback)}
		{notCarried}
		create={api.create}
		upload={api.upload}
		outcome={api.outcome}
		loadTasks={api.tasks}
		loadTask={api.task}
		{newKey}
		oncreated={stored}
		{onopen}
	/>
{/if}

<style>
	.loading,
	.error {
		margin: 0 0 var(--space-2);
	}
	.loading {
		color: var(--color-muted);
	}
	.error {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

<script lang="ts">
	// The search page: a field, and the tasks of every project (closed and
	// archived ones too) whose title or description holds every word
	// typed, or the task of a typed id. What is searched stays in the
	// address, so a reload or a link shows the same results.
	import { onDestroy, onMount } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import StatusBadge from './StatusBadge.svelte';
	import { age, taskHref } from './inbox';
	import { failure } from './newtask';
	import {
		fitsSearch,
		MAX_SEARCH_BYTES,
		SEARCH_PAGE_DEBOUNCE_MS,
		SEARCH_LIMIT,
		searchHref,
		type FoundTask
	} from './search';
	import { taskNumber } from './tasknumber';

	interface Props {
		/** What the address searches. */
		initial?: string;
		search: (query: string) => Promise<FoundTask[]>;
		/** Puts an address in place of the page's (history.replaceState). */
		replace: (href: string) => void;
		/** The time the ages are measured against (ms since the epoch). */
		now: () => number;
	}

	let { initial = '', search, replace, now }: Props = $props();

	// svelte-ignore state_referenced_locally
	let query = $state(initial);
	/** The results shown, the query they answer, and whether it found more. */
	let found = $state<{ of: string; tasks: FoundTask[]; more: boolean } | undefined>();
	let error = $state<string | undefined>();
	let input: HTMLInputElement;
	let timer: ReturnType<typeof setTimeout> | undefined;

	/** Searches what is typed once the typing pauses. */
	function typed() {
		clearTimeout(timer);
		timer = setTimeout(() => void run(query), SEARCH_PAGE_DEBOUNCE_MS);
	}

	/** Searches of at once; an answer to an older text is dropped. */
	async function run(of: string) {
		clearTimeout(timer);
		replace(searchHref(of));
		if (of.trim() === '' || !fitsSearch(of)) {
			found = undefined;
			error = of.trim() === '' ? undefined : `Search at most ${MAX_SEARCH_BYTES} bytes.`;
			return;
		}
		try {
			const tasks = await search(of);
			if (of === query) {
				found = { of: of.trim(), tasks: tasks.slice(0, SEARCH_LIMIT), more: tasks.length > SEARCH_LIMIT };
				error = undefined;
			}
		} catch (e) {
			if (of === query) {
				found = undefined;
				error = `Could not search: ${failure(e)}`;
			}
		}
	}

	function submit(e: SubmitEvent) {
		e.preventDefault();
		void run(query);
	}

	onMount(() => {
		input.focus();
		if (query.trim() !== '') {
			void run(query);
		}
	});

	onDestroy(() => clearTimeout(timer));
</script>

<section class="surface">
	<form role="search" onsubmit={submit}>
		<input
			bind:this={input}
			bind:value={query}
			type="search"
			name="q"
			autocomplete="off"
			aria-label="Search the tasks"
			placeholder="Words of a title or description, or a task id"
			oninput={typed}
		/>
	</form>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{:else if found}
		{#if found.tasks.length === 0}
			<p class="empty" role="status">No task matches “{found.of}”.</p>
		{:else}
			<p class="count" role="status">
				{found.more ? `The first ${SEARCH_LIMIT}` : found.tasks.length}
				{found.tasks.length === 1 ? 'task matches' : 'tasks match'} “{found.of}”.
			</p>
			<ul aria-label="Matching tasks">
				{#each found.tasks as task (task.id)}
					<li>
						<span class="number">{taskNumber(task)}</span>
						<a class="title" href={taskHref(task)} data-row-link>{task.title}</a>
						<span class="meta">
							<span class="chip">{task.project}</span>
							<StatusBadge status={task.status} small />
							{#if task.archived}<span class="chip">archived</span>{/if}
							<time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now())}</time>
						</span>
					</li>
				{/each}
			</ul>
		{/if}
	{/if}
</section>

<style>
	form {
		margin-bottom: var(--space-4);
	}
	input {
		width: 100%;
	}
	.empty,
	.count,
	.error {
		margin: 0 0 var(--space-2);
		color: var(--color-muted);
	}
	.error {
		color: var(--color-danger);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	.number,
	time {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.title {
		flex: 1;
		font-weight: 600;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1);
	}
</style>

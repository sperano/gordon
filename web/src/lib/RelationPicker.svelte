<script lang="ts">
	import { failure, type DraftRelation, type RelationTask } from './newtask';

	interface Props {
		/** The relation's name: Parent, Blocked by, Related. */
		label: string;
		/** The tasks picked for this relation. */
		chosen: DraftRelation[];
		/** No more relation fits. */
		full: boolean;
		/** The tasks matching what is typed, those already related left out. */
		search: (query: string) => Promise<RelationTask[]>;
		onadd: (task: RelationTask) => void;
		onremove: (task: string) => void;
	}

	let { label, chosen, full, search, onadd, onremove }: Props = $props();

	const uid = $props.id();
	let query = $state('');
	let found = $state<RelationTask[] | undefined>();
	let error = $state<string | undefined>();
	let input: HTMLInputElement;

	/** Searches what is typed; an answer to an older text is dropped. */
	async function typed() {
		const of = query;
		if (of.trim() === '') {
			found = undefined;
			error = undefined;
			return;
		}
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
		onadd(task);
		query = '';
		found = undefined;
		input.focus();
	}

	function keydown(e: KeyboardEvent) {
		// Enter picks the first match instead of submitting the form.
		if (e.key === 'Enter' && !e.ctrlKey && !e.metaKey) {
			e.preventDefault();
			if (found && found.length > 0) {
				pick(found[0]);
			}
		}
	}
</script>

<div class="relation">
	<label class="name" for={`${uid}-search`}>{label}</label>
	<div class="value">
		{#if chosen.length > 0}
			<ul class="chosen" aria-label={`${label}: picked`}>
				{#each chosen as r (r.task)}
					<li class="chip info">
						<span>#{r.task} {r.title}</span>
						<button type="button" class="remove" aria-label={`Remove ${label.toLowerCase()} #${r.task}`} onclick={() => onremove(r.task)}
							>×</button
						>
					</li>
				{/each}
			</ul>
		{/if}
		<input
			bind:this={input}
			bind:value={query}
			id={`${uid}-search`}
			type="search"
			autocomplete="off"
			placeholder={full ? 'No more relations fit' : 'Search a title or type an id'}
			disabled={full}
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
	</div>
</div>

<style>
	.relation {
		display: grid;
		grid-template-columns: 7rem 1fr;
		gap: var(--space-2);
		align-items: start;
	}
	.name {
		padding-top: var(--space-1);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.value {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.chosen,
	.found {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.chosen {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
	}
	.chosen li {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.remove {
		padding: 0 var(--space-1);
		border: none;
		border-radius: var(--radius-pill);
		background: none;
		color: inherit;
		line-height: 1;
	}
	.found {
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

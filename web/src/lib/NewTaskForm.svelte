<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { boardHref } from './board';
	import { modeLabel } from './inbox';
	import RelationPicker from './RelationPicker.svelte';
	import {
		createdMessage,
		draftProblem,
		effortsOf,
		emptyDraft,
		failure,
		matchTasks,
		MAX_RELATIONS,
		PICKER_ROWS,
		projectOptions,
		RELATION_KINDS,
		RELATION_LABELS,
		settle,
		typedId,
		type CreateReceipt,
		type Draft,
		type NewTaskProject,
		type RelationKind,
		type RelationTask
	} from './newtask';

	interface Props {
		options: NewTaskProject[];
		/** What the form opens with (a quick-add line's draft, or an empty one). */
		initial: Draft;
		/** What the quick-add line said that the form could not take. */
		notCarried?: string[];
		create: (draft: Draft, key: string, send: boolean) => Promise<CreateReceipt>;
		/** Every project's recent tasks, read once for the relation pickers. */
		loadTasks: () => Promise<RelationTask[]>;
		loadTask: (id: string) => Promise<RelationTask | null>;
		newKey: () => string;
		oncreated?: (project: string) => void;
	}

	let { options, initial, notCarried = [], create, loadTasks, loadTask, newKey, oncreated }: Props = $props();

	const uid = $props.id();
	// The form owns its draft from here: a later initial is another form's.
	let draft = $state<Draft>(untrack(() => ({ ...initial, relations: [...initial.relations] })));
	let error = $state<string | undefined>();
	let notice = $state<{ text: string; project: string } | undefined>();
	let busy = $state(false);
	/** The task's idempotency key, kept until it is stored. */
	let key: string | undefined;
	let tasks: Promise<RelationTask[]> | undefined;
	let title: HTMLInputElement;

	const project = $derived(projectOptions(options, draft.project));
	const efforts = $derived(effortsOf(project, draft.agent));
	const agentName = $derived(draft.agent === '' ? (project?.defaultAgent ?? 'the default agent') : draft.agent);
	const defaultEffort = $derived(
		draft.agent === '' || draft.agent === project?.defaultAgent ? (project?.defaultEffort ?? null) : null
	);
	const taken = $derived(draft.relations.map((r) => r.task));
	const sendHint = $derived(
		draft.mode === 'ASK'
			? `Ask now sends the description (the title without one) to ${draft.project}'s ask session.`
			: draft.mode === 'DISCUSS'
				? `Ask now starts ${agentName} to discuss the task; it opens no pull request.`
				: `Ask now starts ${agentName} on the task.`
	);

	function changed() {
		draft = settle(draft, options);
	}

	/** The tasks a picker's text matches: the recent ones by title or id,
	 * and the task of a typed id the recent ones lack. */
	async function search(query: string): Promise<RelationTask[]> {
		tasks ??= loadTasks();
		let all: RelationTask[];
		try {
			all = await tasks;
		} catch (e) {
			tasks = undefined;
			throw e;
		}
		const found = matchTasks(all, query, taken);
		const id = typedId(query);
		if (id !== null && !taken.includes(id) && !found.some((t) => t.id === id)) {
			const task = await loadTask(id);
			if (task) {
				found.unshift(task);
			}
		}
		return found.slice(0, PICKER_ROWS);
	}

	function relate(kind: RelationKind, task: RelationTask) {
		if (draft.relations.length < MAX_RELATIONS && !taken.includes(task.id)) {
			draft.relations = [...draft.relations, { kind, task: task.id, title: task.title }];
		}
	}

	function unrelate(task: string) {
		draft.relations = draft.relations.filter((r) => r.task !== task);
	}

	/** Stores the task: for later, or with its first message (send). A
	 * retry after a failure sends the same key, so the task is created
	 * once. */
	async function submit(send: boolean) {
		if (busy) {
			return;
		}
		const problem = draftProblem(draft, options);
		if (problem !== '') {
			error = problem;
			notice = undefined;
			return;
		}
		busy = true;
		try {
			key ??= newKey();
			const receipt = await create($state.snapshot(draft), key, send);
			notice = { text: createdMessage(draft.title.trim(), draft.project, send, receipt.duplicate), project: draft.project };
			error = undefined;
			key = undefined;
			oncreated?.(draft.project);
			draft = emptyDraft(options, draft.project);
			title.focus();
		} catch (e) {
			notice = undefined;
			error = `Could not save the task: ${failure(e)}`;
		} finally {
			busy = false;
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			void submit(true);
		}
	}

	onMount(() => title.focus());
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<form
	class="new-task"
	aria-label="New task"
	onkeydown={keydown}
	onsubmit={(e) => {
		e.preventDefault();
		void submit(false);
	}}
>
	{#if notCarried.length > 0}
		<div class="not-carried" role="alert">
			<p>The line had tokens that name nothing; they are not in this form:</p>
			<ul>
				{#each notCarried as item (item)}
					<li>{item}</li>
				{/each}
			</ul>
		</div>
	{/if}
	<div class="row">
		<div class="field project">
			<label for={`${uid}-project`}>Project</label>
			<select id={`${uid}-project`} bind:value={draft.project} onchange={changed}>
				{#each options as o (o.project)}
					<option value={o.project}>{o.project}</option>
				{/each}
			</select>
		</div>
		<div class="field grow">
			<label for={`${uid}-title`}>Title</label>
			<input bind:this={title} id={`${uid}-title`} type="text" autocomplete="off" aria-required="true" bind:value={draft.title} />
		</div>
	</div>
	<div class="row">
		<div class="field">
			<label for={`${uid}-agent`}>Agent</label>
			<select id={`${uid}-agent`} bind:value={draft.agent} onchange={changed}>
				<option value="">Default ({project?.defaultAgent ?? 'none configured'})</option>
				{#each project?.agents ?? [] as a (a.name)}
					<option value={a.name}>{a.name}</option>
				{/each}
			</select>
		</div>
		<div class="field">
			<label for={`${uid}-mode`}>Mode</label>
			<select id={`${uid}-mode`} bind:value={draft.mode}>
				{#each project?.modes ?? [] as m (m)}
					<option value={m}>{modeLabel(m)}</option>
				{/each}
			</select>
		</div>
		<fieldset class="field efforts">
			<legend>Effort</legend>
			{#if efforts.length === 0}
				<p class="muted">{agentName} takes no effort setting.</p>
			{:else}
				<label class="option">
					<input type="radio" name={`${uid}-effort`} value="" bind:group={draft.effort} />
					Default{defaultEffort ? ` (${defaultEffort})` : ''}
				</label>
				{#each efforts as e (e)}
					<label class="option">
						<input type="radio" name={`${uid}-effort`} value={e} bind:group={draft.effort} />
						{e}
					</label>
				{/each}
			{/if}
		</fieldset>
	</div>
	<div class="field">
		<label for={`${uid}-description`}>Description</label>
		<textarea id={`${uid}-description`} rows="8" bind:value={draft.description} aria-describedby={`${uid}-description-hint`}
		></textarea>
		<p class="muted" id={`${uid}-description-hint`}>
			Markdown, saved as written: no token is read here. Screenshots cannot be attached yet.
		</p>
	</div>
	<fieldset class="relations">
		<legend>Relations</legend>
		{#each RELATION_KINDS as kind (kind)}
			<RelationPicker
				label={RELATION_LABELS[kind]}
				chosen={draft.relations.filter((r) => r.kind === kind)}
				full={draft.relations.length >= MAX_RELATIONS}
				{search}
				onadd={(task) => relate(kind, task)}
				onremove={unrelate}
			/>
		{/each}
	</fieldset>
	<fieldset class="flags">
		<legend>Flags</legend>
		<label class="option"><input type="checkbox" bind:checked={draft.local} /> Local</label>
		<label class="option"><input type="checkbox" bind:checked={draft.manualSteps} /> Manual steps after merge</label>
	</fieldset>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if notice}
		<p class="notice" role="status">
			{notice.text} <a href={boardHref(notice.project)}>Open {notice.project}'s board</a>
		</p>
	{/if}
	<div class="actions">
		<p class="muted">{sendHint} <kbd>Ctrl</kbd>+<kbd>Enter</kbd> asks now.</p>
		<button type="submit" disabled={busy}>Save for later</button>
		<button type="button" class="primary" disabled={busy} onclick={() => submit(true)}>Ask now</button>
	</div>
</form>

<style>
	.new-task {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.grow {
		flex: 1;
		min-width: 14rem;
	}
	.field > label,
	legend {
		padding: 0;
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: none;
	}
	.efforts {
		flex-direction: row;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.efforts legend {
		float: left;
		width: 100%;
		margin-bottom: var(--space-1);
	}
	.relations {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.flags {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-4);
	}
	.flags legend {
		float: left;
		width: 100%;
	}
	.field > label.option,
	.option {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-weight: 400;
	}
	textarea {
		resize: vertical;
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
	}
	.muted,
	.error,
	.notice,
	.not-carried p,
	.not-carried ul {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error,
	.notice,
	.not-carried {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error,
	.not-carried {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.actions .muted {
		flex: 1;
		min-width: 14rem;
	}
</style>

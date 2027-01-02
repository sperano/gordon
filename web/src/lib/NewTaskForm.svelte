<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import type { Outcome } from './commands';
	import { boardHref } from './board';
	import { isBranch } from './branch';
	import { DISPATCH, opsTargetLabel } from './inbox';
	import { coresLabel, memoryLabel } from './resources';
	import { noticeOutro } from './motion';
	import NewTaskExecutionSettings from './NewTaskExecutionSettings.svelte';
	import { DEFAULT_PRIORITY, PRIORITIES, priorityLabel } from './priority';
	import RelationPicker from './RelationPicker.svelte';
	import {
		BLANK_IDEA,
		draftProblem,
		emptyDraft,
		failure,
		foldTitle,
		formDraft,
		MAX_RELATIONS,
		noticeTitle,
		PLAN_NOW,
		projectOptions,
		reproject,
		RELATION_KINDS,
		RELATION_LABELS,
		settle,
		type CreateReceipt,
		type Draft,
		type NewTaskProject,
		type RelationKind,
		type RelationTask,
		type Send
	} from './newtask';
	import {
		afterFailure,
		afterOutcome,
		confirmText,
		CREATED_NOTICE_MS,
		fades,
		keyFor,
		storedNotice,
		watchCreate,
		type HeldKey,
		type StoredTask
	} from './newtaskoutcome';
	import { taskSearch } from './relations';
	import { formatBytes } from '../run/lib/format';
	import { uploadProblem, type UploadReceipt } from './uploads';
	import { insertImage, pendingImage, settleImage, uploadImage, withoutUpload } from './descriptionimages';

	interface Props {
		options: NewTaskProject[];
		/** What the form opens with (a quick-add line's draft, or an empty one). */
		initial: Draft;
		/** What the quick-add line said that the form could not take. */
		notCarried?: string[];
		create: (draft: Draft, key: string, send: Send) => Promise<CreateReceipt>;
		/** Stores a file to attach; without it the form takes no attachment. */
		upload?: (file: File) => Promise<UploadReceipt>;
		/** Every project's recent tasks, read once for the relation pickers. */
		loadTasks: () => Promise<RelationTask[]>;
		loadTask: (id: string) => Promise<RelationTask | null>;
		newKey: () => string;
		/** The task was stored: under which key, and whether as a branch of a message. */
		oncreated?: (project: string, stored: { key: string; title: string; branch: boolean }) => void;
		/** Gordon created the stored task, of Gordon id id: its page opens. With it (and outcome), the
		 * draft stays on screen until then, and no second save is taken meanwhile. */
		onopen?: (id: string) => void;
		/** What became of a stored task (createTaskOutcome); without it the notice says only that it is stored. */
		outcome?: (project: string, key: string) => Promise<Outcome>;
	}

	let { options, initial, notCarried = [], create, upload, loadTasks, loadTask, newKey, oncreated, onopen, outcome }: Props = $props();

	const uid = $props.id();
	// The form owns its draft from here, settled so each select has its
	// option: a later initial is another form's.
	let draft = $state<Draft>(
		untrack(() =>
			foldTitle(
				formDraft(
					settle({ ...initial, relations: [...initial.relations], attachments: [...initial.attachments] }, options)
				)
			)
		)
	);
	/** The files being uploaded, and why the last ones added could not be. */
	let uploading = $state<{ id: number; name: string }[]>([]);
	let uploadErrors = $state<string[]>([]);
	let nextUpload = 0;
	/** The pasted images shown beside their uploads, as data URLs (the page's CSP admits no blob:). */
	let previews = $state<Record<string, string>>({});
	let error = $state<string | undefined>();
	/** The task stored last, what became of it, and its draft (to edit again when it was not created). */
	let notice = $state<(StoredTask & { draft: Draft; key: string }) | undefined>();
	const shown = $derived(notice ? storedNotice(notice) : undefined);
	/** A save waiting for the owner: an earlier attempt may be stored in project from. */
	let confirming = $state<{ from: string; send: Send } | undefined>();
	let busy = $state(false);
	/** Whether a stored task's page opens once it is created (the draft stays until then). */
	const opens = $derived(onopen !== undefined && outcome !== undefined);
	/** A stored task whose page opens is being created: nothing is saved meanwhile. */
	const creating = $derived(notice?.opens === true && notice.outcome.state === 'waiting');
	const locked = $derived(busy || creating);
	/** The draft takes no edit or attachment: its task is being created, or, when its page opens,
	 * being stored. An edit made then would be dropped when the page opens, or kept past a no-answer
	 * clear to be saved again under a new key. */
	const frozen = $derived(creating || (opens && busy));
	/** Whether the draft on screen is still the one the notice's task was sent with. */
	const sentDraft = $derived(notice !== undefined && sameDraft($state.snapshot(draft), notice.draft));
	/** The task's idempotency key, kept until it is stored, bound to the project it was sent for. */
	let held: HeldKey | undefined;
	let stopWatch: (() => void) | undefined;
	/** Clears the notice of a created task once CREATED_NOTICE_MS passed. */
	let fade: ReturnType<typeof setTimeout> | undefined;
	let idea: HTMLTextAreaElement;

	const project = $derived(projectOptions(options, draft.project));
	const agentName = $derived(draft.agent === '' ? (project?.defaultAgent ?? 'the default agent') : draft.agent);
	const ideaTitle = $derived(noticeTitle(draft));
	const sendHint = $derived(
		draft.mode === 'OPS' && draft.opsTarget !== ''
			? `${DISPATCH} starts ${agentName} on the ${opsTargetLabel(draft.opsTarget)} ops task.`
			: `${DISPATCH} starts ${agentName} on the task.`
	);
	/** The execution settings' summary, with the resolved defaults, shown
	 * on the collapsible's summary line. */
	const settingsSummary = $derived(
		`${agentName} · ${draft.mode === 'OPS' && draft.opsTarget !== '' ? `ops ${opsTargetLabel(draft.opsTarget)} · ` : ''}${coresLabel(project?.cores ?? [], draft.cores || null)} · ` +
			memoryLabel(project?.memory ?? [], draft.memory || null)
	);
	const saveProblem = $derived(draftProblem(draft, options, false));
	const planNowProblem = $derived(draftProblem(draft, options, PLAN_NOW));
	const startProblem = $derived(draftProblem(draft, options, true));
	const taken = $derived(draft.relations.map((r) => r.task));

	function projectChanged() {
		draft = formDraft(reproject(draft, options));
	}

	// svelte-ignore state_referenced_locally
	const find = taskSearch(loadTasks, loadTask);
	const search = (query: string) => find(query, taken);

	function relate(kind: RelationKind, task: RelationTask) {
		if (draft.relations.length < MAX_RELATIONS && !taken.includes(task.id)) {
			draft.relations = [...draft.relations, { kind, task: task.id, title: task.title }];
		}
	}

	function unrelate(task: string) {
		draft.relations = draft.relations.filter((r) => r.task !== task);
	}

	/** Uploads each file the task can still take; each stored one joins
	 * the draft. With pasteAt, the files were pasted into the description:
	 * each image holds its place there from that offset on, in paste order,
	 * until it is stored and named there, and shown. */
	function attach(files: Iterable<File>, pasteAt?: number) {
		let at = pasteAt ?? 0;
		const store = upload;
		if (!store || frozen) {
			return;
		}
		uploadErrors = [];
		for (const file of files) {
			const problem = uploadProblem(file, draft.attachments.length + uploading.length);
			if (problem !== '') {
				uploadErrors = [...uploadErrors, problem];
				continue;
			}
			const id = nextUpload++;
			uploading = [...uploading, { id, name: file.name }];
			let slot = '';
			if (pasteAt !== undefined && file.type.startsWith('image/')) {
				slot = pendingImage(file.name, id);
				const before = draft.description.length;
				draft.description = insertImage(draft.description, at, slot);
				at += draft.description.length - before;
			}
			void storeOne(store, file, id, slot);
		}
	}

	/** Stores file (upload id), and names it in place of its placeholder slot, if any. */
	async function storeOne(store: (file: File) => Promise<UploadReceipt>, file: File, id: number, slot: string) {
		let ref = '';
		try {
			const receipt = await store(file);
			draft.attachments = [...draft.attachments, receipt];
			if (slot !== '') {
				ref = uploadImage(receipt.fileName, receipt.id);
				preview(receipt.id, file);
			}
		} catch (e) {
			uploadErrors = [...uploadErrors, `Could not attach ${file.name}: ${failure(e)}`];
		} finally {
			if (slot !== '') {
				draft.description = settleImage(draft.description, slot, ref);
			}
			uploading = uploading.filter((u) => u.id !== id);
		}
	}

	/** Reads file into the preview of upload id, unless it was removed meanwhile. */
	function preview(id: string, file: File) {
		const reader = new FileReader();
		reader.onload = () => {
			if (typeof reader.result === 'string' && draft.attachments.some((a) => a.id === id)) {
				previews[id] = reader.result;
			}
		};
		reader.readAsDataURL(file);
	}

	/** Takes upload id off the draft, and the images of it pasted into the description. */
	function detach(id: string) {
		draft.attachments = draft.attachments.filter((a) => a.id !== id);
		draft.description = withoutUpload(draft.description, id);
		delete previews[id];
	}

	/** A pasted file (a screenshot) is attached, not pasted as text, and named where it was pasted. */
	function paste(e: ClipboardEvent & { currentTarget: HTMLTextAreaElement }) {
		const files = [...(e.clipboardData?.files ?? [])];
		if (upload && files.length > 0) {
			e.preventDefault();
			attach(files, e.currentTarget.selectionStart);
		}
	}

	function dragover(e: DragEvent) {
		if (upload && e.dataTransfer?.types.includes('Files')) {
			e.preventDefault();
		}
	}

	function drop(e: DragEvent) {
		const files = [...(e.dataTransfer?.files ?? [])];
		if (upload && files.length > 0) {
			e.preventDefault();
			attach(files);
		}
	}

	/** Stores the task: for later, with its first message (send), or
	 * planned now (PLAN_NOW). A retry
	 * after a failure sends the same key, so the task is created once; in
	 * another project only once the owner confirmed (confirmed), when the
	 * earlier attempt may be stored. */
	async function submit(send: Send, confirmed = false) {
		if (locked) {
			return;
		}
		confirming = undefined;
		if (uploading.length > 0) {
			error = 'Wait for the attachments to finish uploading.';
			notice = undefined;
			return;
		}
		const problem = draftProblem(draft, options, send);
		if (problem !== '') {
			error = problem === BLANK_IDEA ? undefined : problem;
			notice = undefined;
			return;
		}
		const step = keyFor(held, draft.project, send, newKey, confirmed);
		if ('confirm' in step) {
			confirming = { from: step.confirm, send };
			error = undefined;
			return;
		}
		const sending = step.send;
		held = sending;
		busy = true;
		const sent = $state.snapshot(draft);
		try {
			const receipt = await create(sent, sending.key, send);
			stored(sent, sending.key, send, receipt.duplicate);
			held = undefined;
			idea.focus();
		} catch (e) {
			held = afterFailure(sending, e);
			notice = undefined;
			error = `Could not save the task: ${failure(e)}`;
		} finally {
			busy = false;
		}
	}

	/** Whether drafts a and b are the same. */
	function sameDraft(a: Draft, b: Draft): boolean {
		return JSON.stringify(a) === JSON.stringify(b);
	}

	/** Starts a new draft, unless the draft was edited since snapshot was sent: those edits stay. */
	function clearDraft(snapshot: Draft) {
		if (sameDraft($state.snapshot(draft), snapshot)) {
			draft = emptyDraft(options, snapshot.project);
		}
	}

	/** The draft snapshot was stored under key: say so, follow what becomes of it, and start a new
	 * one (clearDraft), at once unless its page opens (opens), else as afterOutcome says. */
	function stored(snapshot: Draft, key: string, send: Send, duplicate: boolean) {
		const project = snapshot.project;
		const title = noticeTitle(snapshot);
		stopWatch?.();
		notice = { title, project, send, duplicate, outcome: { state: 'waiting' }, draft: snapshot, key, opens };
		error = undefined;
		oncreated?.(project, { key, title, branch: isBranch(snapshot) });
		if (!opens) {
			clearDraft(snapshot);
		}
		const read = outcome;
		if (read) {
			stopWatch = watchCreate(
				() => read(project, key),
				(o) => {
					if (notice?.key === key) {
						notice = { ...notice, outcome: o };
						const next = afterOutcome(notice.opens === true, o);
						if ('open' in next) {
							onopen?.(next.open);
							return;
						}
						if (next.clear) {
							clearDraft(snapshot);
						}
						if (fades(o)) {
							clearTimeout(fade);
							fade = setTimeout(() => {
								if (notice?.key === key) {
									notice = undefined;
								}
							}, CREATED_NOTICE_MS);
						}
					}
				}
			);
		}
	}

	/** The task was not created: its draft comes back, saved next under a new key. */
	function editAgain() {
		if (notice) {
			draft = { ...notice.draft, relations: [...notice.draft.relations], attachments: [...notice.draft.attachments] };
			notice = undefined;
			idea.focus();
		}
	}

	onDestroy(() => {
		stopWatch?.();
		clearTimeout(fade);
	});

	/** Ctrl/Cmd+Enter is Plan; the form's own Enter (in the idea field)
	 * stays a newline. Dispatch takes an explicit click: no shortcut. */
	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			void submit(PLAN_NOW);
		}
	}

	onMount(() => idea.focus());
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<form
	class="new-task"
	aria-label="New task"
	onkeydown={keydown}
	ondragover={dragover}
	ondrop={drop}
	onsubmit={(e) => {
		e.preventDefault();
		void submit(false);
	}}
>
	{#if notCarried.length > 0}
		<div class="not-carried" role="alert">
			<p>Some of the line's tokens are not in this form:</p>
			<ul>
				{#each notCarried as item (item)}
					<li>{item}</li>
				{/each}
			</ul>
		</div>
	{/if}
	<!-- While the task is stored and created, its draft is what its page replaces: it takes no edit. -->
	<fieldset class="draft" disabled={frozen}>
		<div class="field">
			<label for={`${uid}-project`}>Project</label>
			<select id={`${uid}-project`} bind:value={draft.project} onchange={projectChanged}>
				{#each options as o (o.project)}
					<option value={o.project}>{o.project}</option>
				{/each}
			</select>
		</div>
		<div class="field">
			<label for={`${uid}-priority`}>Priority</label>
			<select id={`${uid}-priority`} bind:value={() => draft.priority ?? DEFAULT_PRIORITY, (p) => (draft.priority = p)}>
				{#each PRIORITIES as p (p)}
					<option value={p}>{priorityLabel(p)}</option>
				{/each}
			</select>
		</div>
		<div class="field">
			<label for={`${uid}-description`}>Idea</label>
			<textarea
				bind:this={idea}
				id={`${uid}-description`}
				rows="8"
				bind:value={draft.description}
				aria-describedby={`${uid}-description-hint`}
				onpaste={paste}
			></textarea>
			<p class="muted" id={`${uid}-description-hint`}>
				One idea, no separate title: its provisional title is "{ideaTitle || '…'}", the first non-blank line.
				Markdown, saved as written: no token is read here.{upload
					? ' Paste screenshots to attach them and show them in the description, or drop files to attach them.'
					: ''}
			</p>
		</div>
		{#if upload}
			<fieldset class="attachments">
				<legend>Attachments</legend>
				{#if draft.attachments.length > 0 || uploading.length > 0}
					<ul>
						{#each draft.attachments as a (a.id)}
							<li>
								{#if previews[a.id]}<img class="preview" src={previews[a.id]} alt={a.fileName} />{/if}
								{a.fileName} <span class="muted">{formatBytes(a.size)}</span>
								<button type="button" aria-label={`Remove ${a.fileName}`} onclick={() => detach(a.id)}>×</button>
							</li>
						{/each}
						{#each uploading as u (u.id)}
							<li>{u.name} <span class="muted">uploading…</span></li>
						{/each}
					</ul>
				{/if}
				<label class="option">
					Attach files
					<input
						type="file"
						multiple
						onchange={(e) => {
							attach([...(e.currentTarget.files ?? [])]);
							e.currentTarget.value = '';
						}}
					/>
				</label>
				{#each uploadErrors as problem, i (i)}
					<p class="error" role="alert">{problem}</p>
				{/each}
			</fieldset>
		{/if}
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
		{#if draft.branchedFrom && !isBranch(draft)}
			<p class="muted" role="note">
				The message's task is no longer this task's one parent: it will be created without a link from the message.
			</p>
		{/if}
		<details class="settings" open>
			<summary>Execution settings: {settingsSummary}</summary>
			<NewTaskExecutionSettings {options} bind:draft />
			<fieldset class="flags">
				<legend>Flags</legend>
				<label class="option"><input type="checkbox" bind:checked={draft.local} /> Local</label>
				<label class="option"><input type="checkbox" bind:checked={draft.autoMerge} /> Auto merge</label>
				{#if draft.manualSteps}
					<!-- The agent sets this flag with its pull request; only a quick-add *manual-steps token puts it in a draft, so it is shown and can be cleared, never offered. -->
					<p class="muted" role="note">
						Manual steps after merge, from <code>*manual-steps</code>.
						<button type="button" onclick={() => (draft.manualSteps = false)}>Clear</button>
					</p>
				{/if}
			</fieldset>
		</details>
	</fieldset>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if confirming}
		<div class="error confirm" role="alert">
			<p>{confirmText(confirming.from, draft.project)}</p>
			<button type="button" onclick={() => confirming && submit(confirming.send, true)}>Save in {draft.project} anyway</button>
			<button type="button" onclick={() => (confirming = undefined)}>Cancel</button>
		</div>
	{/if}
	{#if notice && shown?.notCreated}
		<p class="error" role="alert">
			{shown.text}
			{#if !sentDraft}<button type="button" onclick={editAgain}>Edit it again</button>{/if}
		</p>
	{:else if notice && shown}
		<p class="notice" role="status" out:noticeOutro>
			{shown.text} <a href={boardHref(notice.project)}>Open {notice.project}'s board</a>
		</p>
	{/if}
	<div class="actions">
		<p class="muted">{sendHint}</p>
		<div class="action">
			<button type="submit" disabled={locked || uploading.length > 0 || saveProblem !== ''}>Save for later</button>
			{#if saveProblem !== '' && saveProblem !== BLANK_IDEA}
				<p class="problem">{saveProblem}</p>
			{/if}
		</div>
		<div class="action">
			<button
				type="button"
				class="primary"
				disabled={locked || uploading.length > 0 || planNowProblem !== ''}
				aria-keyshortcuts="Control+Enter Meta+Enter"
				onclick={() => submit(PLAN_NOW)}
			>
				Plan
			</button>
			{#if planNowProblem !== '' && planNowProblem !== BLANK_IDEA}
				<p class="problem">{planNowProblem}</p>
			{/if}
		</div>
		<div class="action">
			<button type="button" disabled={locked || uploading.length > 0 || startProblem !== ''} onclick={() => submit(true)}
				>{DISPATCH}</button
			>
			{#if startProblem !== '' && startProblem !== BLANK_IDEA}
				<p class="problem">{startProblem}</p>
			{/if}
		</div>
	</div>
</form>

<style>
	.new-task {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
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
	.draft {
		display: contents;
	}
	.relations {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.attachments {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.attachments ul {
		margin: 0;
		padding-left: var(--space-4);
	}
	.preview {
		display: block;
		max-width: 100%;
		max-height: 12rem;
	}
	.settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.settings summary {
		cursor: pointer;
		font-size: var(--font-size-sm);
		font-weight: 600;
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
	.confirm {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.confirm p {
		margin: 0;
		flex-basis: 100%;
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.actions .muted {
		flex: 1;
		min-width: 14rem;
		align-self: center;
	}
	.action {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		align-items: flex-end;
	}
	.action .problem {
		margin: 0;
		max-width: 16rem;
		color: var(--color-danger);
		font-size: var(--font-size-sm);
		text-align: right;
	}
</style>

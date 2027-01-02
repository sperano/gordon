<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import type { Outcome } from './commands';
	import { boardHref } from './board';
	import { isBranch } from './branch';
	import { noticeOutro } from './motion';
	import RunSettingsPanel from './RunSettingsPanel.svelte';
	import {
		DRAFT_TEXT,
		draftSettings,
		initialStart,
		newTaskSettingsOptions,
		planText,
		planUnavailable,
		RUN_SETTINGS_NOTE,
		runText,
		settingsSummary,
		START_BUTTONS,
		START_CHOICES,
		START_SEND,
		START_TITLES,
		withSettings,
		type StartAt
	} from './newtaskstart';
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
	const ideaTitle = $derived(noticeTitle(draft));
	/** Why Create waits while the run settings panel is open: what it holds is not in the draft yet. */
	const SETTINGS_OPEN = 'Apply or cancel the run settings first.';

	/** Where the task starts (Start at); Plan where the project can plan, else Draft, at first. */
	let start = $state<StartAt>(untrack(() => initialStart(projectOptions(options, draft.project))));
	/** Whether the run settings panel is open (Change). */
	let changing = $state(false);
	const send = $derived(START_SEND[start]);
	/** Why the Plan card is disabled; '' when it is offered. */
	const planReason = $derived(planUnavailable(draft, project));
	const startProblem = $derived(changing ? SETTINGS_OPEN : draftProblem(draft, options, send));
	const taken = $derived(draft.relations.map((r) => r.task));
	/** Each card's line. */
	const startTexts = $derived<Record<StartAt, string>>({
		draft: DRAFT_TEXT,
		plan: planReason || planText(project),
		run: runText(draft, project)
	});

	/** A new project settles the draft, closes the panel, and falls back from a Plan it cannot take to Draft. */
	function projectChanged() {
		draft = formDraft(reproject(draft, options));
		changing = false;
		if (start === 'plan' && planUnavailable(draft, projectOptions(options, draft.project)) !== '') {
			start = 'draft';
		}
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
		// The panel's settings are not in the draft until applied: Create (button or Ctrl+Enter) waits.
		if (locked || changing) {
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
			draft = formDraft(emptyDraft(options, snapshot.project));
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

	/** Ctrl/Cmd+Enter is the primary button, at the Start at picked (Run
	 * only once its card was picked); the form's own Enter (in the idea
	 * field) stays a newline. */
	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			void submit(send);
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
		void submit(send);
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
		<fieldset class="start">
			<legend>Start at</legend>
			<div class="cards">
				{#each START_CHOICES as choice (choice)}
					<label class="card" class:chosen={start === choice} class:unavailable={choice === 'plan' && planReason !== ''}>
						<input
							type="radio"
							name={`${uid}-start`}
							value={choice}
							aria-label={START_TITLES[choice]}
							aria-describedby={`${uid}-start-${choice}`}
							disabled={choice === 'plan' && planReason !== ''}
							bind:group={start}
						/>
						<strong>{START_TITLES[choice]}</strong>
						<span class="muted" id={`${uid}-start-${choice}`}>{startTexts[choice]}</span>
					</label>
				{/each}
			</div>
		</fieldset>
		<section class="settings" aria-labelledby={`${uid}-settings`}>
			<p class="heading"><strong id={`${uid}-settings`}>Run settings</strong> <span class="muted">{RUN_SETTINGS_NOTE}</span></p>
			{#if changing}
				<RunSettingsPanel
					embedded
					title="Change run settings"
					options={newTaskSettingsOptions(project)}
					initial={draftSettings(draft)}
					submitLabel="Apply"
					onsubmit={(s) => {
						draft = withSettings(draft, s, options);
						changing = false;
					}}
					oncancel={() => (changing = false)}
				/>
			{:else}
				<p class="summary">
					<span>{settingsSummary(draft, project)}</span>
					<button type="button" class="link" onclick={() => (changing = true)}>Change</button>
				</p>
				<div class="flags">
					<label class="option"><input type="checkbox" role="switch" bind:checked={draft.autoMerge} /> Auto merge</label>
					<label class="option"><input type="checkbox" role="switch" bind:checked={draft.local} /> Local</label>
				</div>
			{/if}
			{#if draft.manualSteps}
				<!-- The agent sets this flag with its pull request; only a quick-add *manual-steps token puts it in a draft, so it is shown and can be cleared, never offered. -->
				<p class="muted" role="note">
					Manual steps after merge, from <code>*manual-steps</code>.
					<button type="button" onclick={() => (draft.manualSteps = false)}>Clear</button>
				</p>
			{/if}
		</section>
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
		<div class="action">
			<button
				type="submit"
				class="primary"
				disabled={locked || uploading.length > 0 || startProblem !== ''}
				aria-keyshortcuts="Control+Enter Meta+Enter">{START_BUTTONS[start]}</button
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
	.start .cards {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: var(--space-3);
		margin-top: var(--space-1);
	}
	.card {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		cursor: pointer;
	}
	.card input {
		position: absolute;
		opacity: 0;
		pointer-events: none;
	}
	.card:focus-within {
		outline: 2px solid var(--color-accent);
		outline-offset: 2px;
	}
	.card.chosen {
		border: 2px solid var(--color-accent);
		background: var(--color-selected);
	}
	.card.unavailable {
		cursor: not-allowed;
		opacity: 0.6;
	}
	.settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.heading,
	.summary {
		margin: 0;
		font-size: var(--font-size-sm);
	}
	.summary {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		color: var(--color-muted);
	}
	.link {
		padding: 0;
		border: none;
		background: none;
		color: var(--color-accent);
		font-size: var(--font-size-sm);
		cursor: pointer;
	}
	.flags {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-4);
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

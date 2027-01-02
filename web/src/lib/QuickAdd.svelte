<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import type { Outcome } from './commands';
	import { modeLabel } from './inbox';
	import { noticeOutro } from './motion';
	import {
		draftOf,
		formDropsMode,
		formTakes,
		draftProblem,
		emptyDraft,
		failure,
		flagged,
		lineBytes,
		lineProblems,
		MAX_LINE_BYTES,
		PARSE_DELAY_MS,
		PLAN_NOW,
		withoutChip,
		type Chip,
		type CreateReceipt,
		type Draft,
		type NewTaskProject,
		type QuickAdd,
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

	interface Props {
		options: NewTaskProject[];
		/** The project of a line without a +project. */
		project: string | null;
		parse: (line: string, project: string | null) => Promise<QuickAdd>;
		create: (draft: Draft, key: string, send: Send) => Promise<CreateReceipt>;
		/** A fresh idempotency key for each task. */
		newKey: () => string;
		/** Tab: the full form, with the line's draft and what it could not carry. */
		onform: (draft: Draft, notCarried: string[]) => void;
		oncreated?: (project: string) => void;
		/** Gordon created the stored task, of Gordon id id: its page opens. With it (and outcome), the
		 * line stays on screen until then, and no second save is taken meanwhile. */
		onopen?: (id: string) => void;
		/** What became of a stored task (createTaskOutcome); without it the notice says only that it is stored. */
		outcome?: (project: string, key: string) => Promise<Outcome>;
		parseDelayMs?: number;
	}

	let { options, project, parse, create, newKey, onform, oncreated, onopen, outcome, parseDelayMs = PARSE_DELAY_MS }: Props = $props();

	const uid = $props.id();
	let line = $state('');
	let parsed = $state<QuickAdd | undefined>();
	let error = $state<string | undefined>();
	/** The task stored last, what became of it, and its line (to edit again when it was not created). */
	let notice = $state<(StoredTask & { line: string; key: string }) | undefined>();
	const shown = $derived(notice ? storedNotice(notice) : undefined);
	/** A save waiting for the owner: an earlier attempt may be stored in project from. */
	let confirming = $state<{ from: string; to: string; send: Send } | undefined>();
	let busy = $state(false);
	/** Whether a stored task's page opens once it is created (the line stays until then). */
	const opens = $derived(onopen !== undefined && outcome !== undefined);
	/** A stored task whose page opens is being created: nothing is saved meanwhile. */
	const creating = $derived(notice?.opens === true && notice.outcome.state === 'waiting');
	const locked = $derived(busy || creating);
	/** The line takes no edit and opens no form: its task is being created, or, when its page opens,
	 * being stored. An edit made then would be dropped when the page opens, or kept past a no-answer
	 * clear to be saved again under a new key. */
	const frozen = $derived(creating || (opens && busy));
	/** The task's idempotency key, kept until it is stored, bound to the project it was sent for. */
	let held: HeldKey | undefined;
	let stopWatch: (() => void) | undefined;
	/** Clears the notice of a created task once CREATED_NOTICE_MS passed. */
	let fade: ReturnType<typeof setTimeout> | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let input: HTMLInputElement;

	const tooLong = $derived(lineBytes(line) > MAX_LINE_BYTES);
	/** The parse of the line as it reads now; an older one is shown until the new one arrives. */
	const current = $derived(parsed?.line === line);
	const summary = $derived(parsed && parsed.project ? summaryOf(parsed) : '');
	/** The project the task goes to: the line's once read, else the panel's; null when none. */
	const target = $derived(parsed ? parsed.project : project);
	/** The line's +project token that names no project: the banner says so instead of the target. */
	const unknownProject = $derived(parsed?.chips.find((c) => c.kind === 'PROJECT' && c.error !== null));

	/** The line's fields but its project, which the target banner shows. */
	function summaryOf(p: QuickAdd): string {
		const parts = [p.agent ?? 'no agent', p.mode ? modeLabel(p.mode) : '', p.effort ?? ''];
		return parts.filter((s) => s !== '' && s !== null).join(' · ');
	}

	/** The parse of the line as it reads now, read when the one held is of
	 * an older line; undefined when it cannot be read, or the line changed
	 * while it was. */
	async function fresh(): Promise<QuickAdd | undefined> {
		clearTimeout(timer);
		const of = line;
		if (parsed?.line === of) {
			return parsed;
		}
		if (of.trim() === '' || lineBytes(of) > MAX_LINE_BYTES) {
			parsed = undefined;
			return undefined;
		}
		try {
			const p = await parse(of, project);
			if (p.line !== line) {
				return undefined;
			}
			parsed = p;
			error = undefined;
			return p;
		} catch (e) {
			error = `Could not read the line: ${failure(e)}`;
			return undefined;
		}
	}

	function edited() {
		notice = undefined;
		confirming = undefined;
		clearTimeout(timer);
		timer = setTimeout(() => void fresh(), parseDelayMs);
	}

	/** Makes the chip's token plain text again: the word stays in the title. */
	async function remove(index: number, chip: Chip) {
		const p = await fresh();
		const now = p?.chips[index];
		if (!p || !now || now.text !== chip.text) {
			return;
		}
		line = withoutChip(line, now);
		input.focus();
		await fresh();
	}

	/** The chat mode's stored name, the value of a *chat (or *ask) chip. */
	const STORED_ASK = 'ask';

	/** The mode the line's own *mode token names, not the project's default, as the owner calls
	 * it (the stored ask reads as chat); null without one.
	 * The parser flags a second mode token, so a line that can be saved has one valued MODE chip at most. */
	function modeToken(p: QuickAdd): string | null {
		const value = p.chips.find((c) => c.kind === 'MODE' && c.value !== null)?.value ?? null;
		return value === STORED_ASK ? modeLabel('ASK') : value;
	}

	/** Enter saves the line's task for later; with send, its first message follows (Dispatch),
	 * and with PLAN_NOW its project Session drafts a plan first. A retry after a failure sends
	 * the same key; in another project only once the owner confirmed. */
	async function submit(send: Send, confirmed = false) {
		if (locked || line.trim() === '') {
			return;
		}
		busy = true;
		notice = undefined;
		confirming = undefined;
		const sentLine = line;
		try {
			const p = await fresh();
			if (!p) {
				error ??= tooLong ? 'The line is too long.' : 'The line changed while it was read: try again.';
				return;
			}
			if (!p.ok) {
				error = `Not saved. ${lineProblems(p).join('; ')}`;
				return;
			}
			const draft = draftOf(p, options);
			const problem = send === PLAN_NOW ? planNowProblem(p, draft) : '';
			if (problem !== '') {
				error = `Not saved. ${problem}`;
				return;
			}
			const step = keyFor(held, draft.project, send, newKey, confirmed);
			if ('confirm' in step) {
				confirming = { from: step.confirm, to: draft.project, send };
				error = undefined;
				return;
			}
			const sending = step.send;
			held = sending;
			try {
				const receipt = await create(draft, sending.key, send);
				stored(sentLine, draft.title, draft.project, sending.key, send, receipt.duplicate);
			} catch (e) {
				held = afterFailure(sending, e);
				throw e;
			}
		} catch (e) {
			error = `Could not save the task: ${failure(e)}`;
		} finally {
			busy = false;
		}
	}

	/** The task of sentLine was stored under key: say so, follow what becomes of it, and clear the
	 * line (clearLine), at once unless its page opens (opens), else as afterOutcome says. */
	function stored(sentLine: string, title: string, to: string, key: string, send: Send, duplicate: boolean) {
		stopWatch?.();
		notice = { title, project: to, send, duplicate, outcome: { state: 'waiting' }, line: sentLine, key, opens };
		error = undefined;
		if (!opens) {
			clearLine(sentLine);
		}
		held = undefined;
		oncreated?.(to);
		const read = outcome;
		if (read) {
			stopWatch = watchCreate(
				() => read(to, key),
				(o) => {
					if (notice?.key === key) {
						notice = { ...notice, outcome: o };
						const next = afterOutcome(notice.opens === true, o);
						if ('open' in next) {
							onopen?.(next.open);
							return;
						}
						if (next.clear) {
							clearLine(sentLine);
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

	/** Clears the line unless it was edited since sentLine was sent: that text stays. */
	function clearLine(sentLine: string) {
		if (line === sentLine) {
			line = '';
			parsed = undefined;
		}
	}

	/** The task was not created: its line comes back, saved next under a new key. */
	function editAgain() {
		if (notice) {
			line = notice.line;
			notice = undefined;
			input.focus();
			void fresh();
		}
	}

	onDestroy(() => {
		stopWatch?.();
		clearTimeout(fade);
	});

	/** Why the line's draft cannot be planned now; '' when it can. Plan makes a do task and
	 * sends no mode, so a line whose *mode token names another is refused, not quietly changed. */
	function planNowProblem(p: QuickAdd, draft: Draft): string {
		const token = modeToken(p);
		if (token !== null && token !== 'do') {
			return `Plan makes a do task: remove the line's ${token} mode token, or press Enter.`;
		}
		return draftProblem(draft, options, PLAN_NOW);
	}

	/** Tab: the full form with what the line says. A token that names
	 * nothing is listed there, never carried as text nor dropped unsaid. */
	async function openForm() {
		if (frozen) {
			return;
		}
		if (line.trim() === '') {
			onform(emptyDraft(options, project), []);
			return;
		}
		const p = await fresh();
		if (p) {
			// A line's own chat token, not the project's default mode, is what the form does not carry.
			const dropped = modeToken(p) !== null && p.mode !== null && !formTakes(p.mode) ? [formDropsMode(p.mode)] : [];
			onform(draftOf(p, options), [...flagged(p), ...dropped]);
			return;
		}
		const draft = emptyDraft(options, project);
		onform({ ...draft, title: line.trim() }, ['The line could not be read: its tokens are in the title as text.']);
	}

	/** Enter saves for later, Ctrl or Cmd+Enter plans now (with Shift too), Shift+Enter starts
	 * now, Tab opens the form. While a word is composed, Enter, Shift+Enter or Tab is the input
	 * method's (an IME confirming its candidate) and left to it; Ctrl or Cmd+Enter still plans:
	 * no input method takes it, and macOS's inline predictive text holds the word being typed as
	 * a composition, so the keydown of a line ended mid-word says it is composing. */
	function keydown(e: KeyboardEvent) {
		const plans = e.key === 'Enter' && (e.ctrlKey || e.metaKey);
		if (e.isComposing && !plans) {
			return;
		}
		if (e.key === 'Enter') {
			e.preventDefault();
			void submit(plans ? PLAN_NOW : e.shiftKey);
		} else if (e.key === 'Tab' && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey) {
			e.preventDefault();
			void openForm();
		}
	}

	onMount(() => {
		input.focus();
		return () => clearTimeout(timer);
	});
</script>

<div class="quick-add">
	<p class={['target', (target === null || unknownProject) && 'missing']} id={`${uid}-target`} aria-live="polite">
		{#if unknownProject}
			<code>{unknownProject.text}</code>: {unknownProject.error}.
		{:else if target === null}
			No project yet: add <code>+project</code> to the line.
		{:else}
			Creates in <strong class="project">{target}</strong>
		{/if}
	</p>
	{#if parsed && parsed.chips.length > 0}
		<ul class="chips" aria-label="Recognized in the line">
			{#each parsed.chips as chip, i (`${chip.start}:${chip.text}`)}
				<li class={['chip', chip.error ? 'danger' : 'info']}>
					<span class="token">{chip.text}</span>
					{#if chip.detail}<span class="detail">{chip.detail}</span>{/if}
					{#if chip.error}<span class="why">{chip.error}</span>{/if}
					<button
						type="button"
						class="remove"
						aria-label={`Remove ${chip.text}: keep it as text`}
						disabled={locked}
						onclick={() => remove(i, chip)}>×</button
					>
				</li>
			{/each}
		</ul>
	{/if}
	<label class="label" for={`${uid}-line`}>Quick add</label>
	<input
		bind:this={input}
		bind:value={line}
		id={`${uid}-line`}
		class="line"
		type="text"
		autocomplete="off"
		spellcheck="false"
		placeholder="Fix the flaky retry +gordon @claude-opus *do !high #12"
		aria-describedby={`${uid}-target ${uid}-hint`}
		aria-invalid={parsed && current && !parsed.ok ? 'true' : undefined}
		readonly={frozen}
		oninput={edited}
		onkeydown={keydown}
	/>
	<div class="reading" aria-live="polite">
		{#if tooLong}
			<p class="problem">The line is over {MAX_LINE_BYTES} bytes: open the full form (Tab) for a longer text.</p>
		{:else if parsed}
			<p class="preview">
				<span class="title">{parsed.title === '' ? 'No title yet' : parsed.title}</span>
				{#if summary}<span class="fields">{summary}</span>{/if}
			</p>
			{#each parsed.problems as problem (problem)}
				<p class="problem">{problem}</p>
			{/each}
		{/if}
	</div>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if confirming}
		<p class="error" role="alert">
			{confirmText(confirming.from, confirming.to)}
			<button type="button" onclick={() => confirming && submit(confirming.send, true)}>Save in {confirming.to} anyway</button>
			<button type="button" onclick={() => (confirming = undefined)}>Cancel</button>
		</p>
	{/if}
	{#if shown?.notCreated}
		<p class="error" role="alert">
			{shown.text}
			{#if line !== notice?.line}<button type="button" onclick={editAgain}>Edit the line again</button>{/if}
		</p>
	{:else if shown}
		<p class="notice" role="status" out:noticeOutro>{shown.text}</p>
	{/if}
	<p class="hint" id={`${uid}-hint`}>
		<kbd>Enter</kbd> saves for later, <kbd>Ctrl</kbd>+<kbd>Enter</kbd> plans (the project's session drafts a plan
		for you to review, nothing starts), <kbd>Shift</kbd>+<kbd>Enter</kbd> dispatches, <kbd>Tab</kbd> opens the full form.
		Tokens: <code>+project</code> <code>@agent</code> <code>*mode</code>, <code>*local</code> or <code>*no-auto-merge</code>
		<code>!effort</code> <code>cores:choice</code> <code>mem:choice</code> <code>#task</code> (<code>#parent:12</code>, <code>#blocked:12</code>); write
		<code>\@word</code> or <code>"@word"</code> for plain text.
	</p>
</div>

<style>
	.quick-add {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.target {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
		margin: 0;
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.target.missing {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.target .project {
		font-size: var(--font-size-lg);
		font-family: var(--font-mono);
	}
	.label {
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	.line {
		padding: var(--space-2) var(--space-3);
		font-size: var(--font-size-lg);
	}
	.line[aria-invalid='true'] {
		border-color: var(--color-danger);
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-2);
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.chips li {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.token {
		font-family: var(--font-mono);
	}
	.detail,
	.why {
		font-size: var(--font-size-xs);
	}
	.why {
		font-weight: 600;
	}
	.remove {
		padding: 0 var(--space-1);
		border: none;
		border-radius: var(--radius-pill);
		background: none;
		color: inherit;
		line-height: 1;
	}
	.reading {
		min-height: var(--space-6);
	}
	.preview,
	.problem,
	.hint,
	.error,
	.notice {
		margin: 0;
	}
	.preview {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		align-items: baseline;
	}
	.title {
		font-weight: 600;
	}
	.fields,
	.hint {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.problem {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
	.error,
	.notice {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
</style>

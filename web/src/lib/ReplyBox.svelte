<script lang="ts">
	// The thread's reply box: a message to the task's responder. On a task
	// page (choose) it is design 3's composer: Note (recorded in the
	// thread, which agents read; it starts nothing) and Chat (the project's
	// read-only chat lane, an answer in seconds) always, plus the stage's
	// primary verb when the page gives one (verb: Revise, a plan proposed;
	// Send to agent, a started task, a do). Ctrl+Enter sends Chat, else
	// (no chat lane) the primary verb, and that button is the filled one;
	// Ctrl+Shift+Enter sends the primary verb (plain Shift+Enter stays a
	// new line, so a slip starts no run); the hint line says what the focused or hovered
	// button does, else the primary one. Without a choice (the global and
	// project chats, which only ask), one Send button sends every message
	// to the default mode.
	// A sent message stays listed here until the transcript holds it; once
	// its stored row says Gordon recorded it, its line shows no state, as
	// the thread is about to show the message itself.
	// Typing # at the start of a word opens the relation picker: a task and
	// how it relates are picked there and sent at once as their own command,
	// whether or not the message is sent. The text itself is never read for
	// tokens: without a pick, the # stays plain text.
	// With paste, a file pasted into the message (a screenshot), dropped on
	// it or picked with Attach is attached to the task at once, and an
	// image is named where the caret was, so the message shows it once sent
	// (pasteattach).
	import { tick } from 'svelte';
	import { defaultMode, DO_HINTS, NOTE_HINT, notDoneText, sendProblem, UNKNOWN_OUTCOME_TEXT, type MessageMode } from './commands';
	import { ACTION_LABELS, CHAT_HINT, keyShortcuts, shortcutAction, type ComposerAction, type ComposerVerb } from './composer';
	import type { RelationTask } from './newtask';
	import type { Tracked } from './outbox.svelte';
	import { PastedFiles, type PasteTarget } from './pasteattach.svelte';
	import RelationAdder from './RelationAdder.svelte';
	import { EDIT_KINDS, KIND_LABELS, type EditKind } from './relations';

	/** What the reply box's relation picker needs. */
	export interface ReplyRelations {
		search: (query: string) => Promise<RelationTask[]>;
		/** Why the page does not send this relation; undefined when it does. */
		problem: (kind: EditKind, task: RelationTask) => string | undefined;
		/** Sends the relation at once. */
		onrelate: (kind: EditKind, task: RelationTask) => void;
	}

	/** The key that opens the relation picker at the start of a word. */
	const RELATE_KEY = '#';
	/** Why a message is not sent while a pasted file is being attached. */
	const PASTING_PROBLEM = 'Wait for the pasted files to be attached.';
	/** The always-listed buttons, before the primary verb. */
	const ALWAYS: MessageMode[] = ['NOTE', 'ASK'];
	/** What the message field invites, by the primary verb (none: a note or a chat). */
	const PLACEHOLDERS: Record<ComposerVerb | 'NONE', string> = {
		REVISE: 'Say what to change in the plan…',
		DO: 'Message the agent, or chat about the run…',
		NONE: 'Write a note, or chat about the task…'
	};
	/** The single Send box's placeholder (choose false). */
	const REPLY_PLACEHOLDER = 'Reply… (Ctrl+Enter sends)';

	interface Props {
		project: string;
		/** The responders the task takes (the API's messageModes). */
		modes: MessageMode[];
		/** The messages sent and not yet in the transcript, oldest first. */
		pending: Tracked[];
		/** Sends text as action: a message in a mode, or REVISE (only when verb is REVISE). */
		onsend: (action: ComposerAction, text: string) => void;
		onretry: (key: string) => void;
		/** Gives up a failed message; its text comes back for editing. */
		ondiscard: (key: string) => void;
		/** Without it the box has no relation picker and # is plain text. */
		relate?: ReplyRelations;
		/** What a do does on this task (doHint): a follow-up of the task's agent, else why Gordon refuses one (archived). */
		doHint?: string;
		/** The stage's primary verb (composerVerb); none without it. DO is shown only where modes holds it. */
		verb?: ComposerVerb;
		/** What Revise does (reviseHint), shown with verb REVISE. */
		reviseHint?: string;
		/** Why no message can be sent when modes is empty; by default, the project is not routed. */
		offNote?: string;
		/** Whether Note, Chat and the verb are offered as buttons; false sends every message to the default mode with one Send button. */
		choose?: boolean;
		/** Whether the message field takes the focus once shown, so typing starts at once (the global chat). */
		autofocus?: boolean;
		/** Attaches the files pasted, dropped or picked into the message to the task; without it a file is ignored. */
		paste?: PasteTarget;
	}

	let {
		project,
		modes,
		pending,
		onsend,
		onretry,
		ondiscard,
		relate,
		doHint = DO_HINTS.work,
		verb,
		reviseHint = '',
		offNote,
		choose = true,
		autofocus = false,
		paste
	}: Props = $props();

	const HINTS = $derived<Record<ComposerAction, string>>({
		ASK: CHAT_HINT,
		DO: doHint,
		NOTE: NOTE_HINT,
		REVISE: reviseHint
	});
	/** The primary verb shown: DO only where the task takes one. */
	const primary = $derived<ComposerVerb | undefined>(verb === 'DO' && !modes.includes('DO') ? undefined : verb);
	/** Whether a button's action can be sent on this task. */
	function offered(action: ComposerAction): boolean {
		return action === 'REVISE' ? primary === 'REVISE' : modes.includes(action);
	}
	/** What Ctrl+Enter sends: Chat, else the verb; the one Send box, its default mode. */
	const shortcut = $derived<ComposerAction | undefined>(choose ? shortcutAction(primary, modes) : defaultMode(modes));
	/** What Ctrl+Shift+Enter sends: the verb shown; the one Send box, its default mode as Ctrl+Enter. */
	const shifted = $derived<ComposerAction | undefined>(choose ? primary : shortcut);
	/** The button under the pointer or with the focus: the hint line speaks of it. */
	let pointed = $state<ComposerAction | undefined>();
	// A button removed under the pointer or the focus (Revise, once its revision is awaited) fires no leave or blur.
	$effect(() => {
		if (pointed && !offered(pointed)) {
			pointed = undefined;
		}
	});
	/** The action the hint line describes: the pointed button, else the primary one, else Chat, else Note. */
	const described = $derived<ComposerAction | undefined>(
		pointed ?? primary ?? (modes.includes('ASK') ? 'ASK' : modes.includes('NOTE') ? 'NOTE' : undefined)
	);

	let text = $state('');
	let problem = $state<string | undefined>();
	const files = new PastedFiles({
		text: () => text,
		settext: (t) => (text = t),
		onproblem: (p) => (problem = p)
	});
	// The task's attachments read again: those pasted here and listed now count only once.
	$effect(() => files.seen(paste));
	const askOff = $derived(modes.length > 0 && !modes.includes('ASK'));

	function submit(action: ComposerAction | undefined) {
		if (!action || !offered(action)) {
			return;
		}
		if (files.pasting > 0) {
			problem = PASTING_PROBLEM;
			return;
		}
		problem = sendProblem(text);
		if (problem) {
			return;
		}
		onsend(action, text);
		text = '';
	}

	let picker = $state<HTMLInputElement | undefined>();

	/** Attaches the files picked or dropped, each image named at the caret. */
	function addFiles(list: FileList | null | undefined) {
		const picked = [...(list ?? [])];
		if (paste && picked.length > 0) {
			void files.add(picked, paste, area?.selectionStart ?? text.length);
		}
	}

	function hasFiles(e: DragEvent): boolean {
		return !!paste && !!e.dataTransfer && [...e.dataTransfer.types].includes('Files');
	}

	function dragover(e: DragEvent) {
		if (hasFiles(e)) {
			e.preventDefault();
		}
	}

	function drop(e: DragEvent) {
		if (hasFiles(e)) {
			e.preventDefault();
			addFiles(e.dataTransfer?.files);
		}
	}

	function picked(e: Event & { currentTarget: HTMLInputElement }) {
		addFiles(e.currentTarget.files);
		e.currentTarget.value = '';
	}

	/** The open picker: where the caret was, and whether a typed # opened it. */
	let picking = $state<{ at: number; typed: boolean } | undefined>();
	let related = $state<string | undefined>();
	let area = $state<HTMLTextAreaElement | undefined>();

	// Once per field: a later refresh of the page must not pull the focus back.
	let focusedOnce = false;
	$effect(() => {
		if (autofocus && area && !focusedOnce) {
			focusedOnce = true;
			area.focus();
		}
	});

	/** Whether the caret starts a word: a # typed there may name a task. */
	function atWordStart(el: HTMLTextAreaElement): boolean {
		const at = el.selectionStart;
		return el.selectionEnd === at && (at === 0 || /\s/.test(el.value[at - 1]));
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			submit(e.shiftKey ? shifted : shortcut);
		} else if (relate && !picking && e.key === RELATE_KEY && !e.ctrlKey && !e.metaKey && !e.altKey && !e.isComposing && area && atWordStart(area)) {
			e.preventDefault();
			picking = { at: area.selectionStart, typed: true };
			related = undefined;
		}
	}

	/** Closes the picker and gives the caret back, after insert put in the text where it was. */
	async function closePicker(insert: string) {
		const at = Math.min(picking?.at ?? text.length, text.length);
		picking = undefined;
		text = text.slice(0, at) + insert + text.slice(at);
		await tick();
		area?.focus();
		area?.setSelectionRange(at + insert.length, at + insert.length);
	}

	/** The picker closed without a pick: a typed # stays in the text, with what followed it. */
	function cancelPicker(query: string) {
		void closePicker(picking?.typed ? RELATE_KEY + query : '');
	}

	/** A space or a second # right after the # is Markdown, not a task: back to the text. */
	function typedInPicker(query: string): boolean {
		if (picking?.typed && /^[\s#]/.test(query)) {
			void closePicker(RELATE_KEY + query);
			return true;
		}
		return false;
	}

	function pickRelation(kind: EditKind, task: RelationTask) {
		relate?.onrelate(kind, task);
		related = `Sent: ${KIND_LABELS[kind]} #${task.id} ${task.title}. It is listed with the task's relations above; this message is not changed.`;
		void closePicker('');
	}

	function openPicker() {
		picking = { at: area?.selectionStart ?? text.length, typed: false };
		related = undefined;
	}

	function discard(item: Tracked) {
		if (text.trim() === '') {
			text = item.text;
		}
		ondiscard(item.key);
	}
</script>

<section class="reply" aria-label="Reply">
	{#if pending.length > 0}
		<ul class="pending" aria-label="Messages being sent">
			{#each pending as item (item.key)}
				<li class:failed={item.state === 'failed'}>
					<span class="chip {item.state === 'failed' ? 'danger' : 'info'}">{item.label}</span>
					<span class="text">{item.text}</span>
					{#if item.state === 'sending'}
						<span class="state" role="status">sending…</span>
					{:else if item.state === 'stored' && item.outcome.state === 'waiting'}
						<span class="state" role="status">sent · waiting for Gordon to record it</span>
					{:else if item.state === 'stored' && (item.outcome.state === 'refused' || item.outcome.state === 'failed')}
						<span class="state" role="alert">{notDoneText(item.outcome)}</span>
						<button type="button" onclick={() => discard(item)}>Edit</button>
						<button type="button" onclick={() => ondiscard(item.key)}>Dismiss</button>
					{:else if item.state === 'stored' && item.outcome.state === 'unknown'}
						<span class="state" role="status">{UNKNOWN_OUTCOME_TEXT}</span>
						<button type="button" onclick={() => ondiscard(item.key)}>Dismiss</button>
					{:else if item.state === 'stored'}
						<!-- Recorded: the message itself is the line until the thread holds it. -->
					{:else}
						<span class="state" role="alert">not sent: {item.error}</span>
						<button type="button" onclick={() => onretry(item.key)}>Retry</button>
						<button type="button" onclick={() => discard(item)}>Edit</button>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if modes.length === 0}
		<p class="off" role="note">
			{offNote ??
				`No message can be sent: project ${project} is not in Gordon's routing configuration, so no agent would read it.`}
		</p>
	{:else}
		<form
			onsubmit={(e) => {
				e.preventDefault();
				submit(shortcut);
			}}
		>
			<textarea
				aria-label="Message"
				rows="3"
				placeholder={choose ? PLACEHOLDERS[primary ?? 'NONE'] : REPLY_PLACEHOLDER}
				bind:this={area}
				bind:value={text}
				aria-describedby={relate ? 'reply-relate-hint' : undefined}
				onkeydown={keydown}
				onpaste={(e) => files.paste(e, paste)}
				ondragover={dragover}
				ondrop={drop}
				oninput={() => (problem = undefined)}
			></textarea>
			{#if relate && picking}
				<RelationAdder
					kinds={EDIT_KINDS}
					search={relate.search}
					problem={relate.problem}
					onadd={pickRelation}
					oncancel={cancelPicker}
					ontyped={typedInPicker}
				/>
			{/if}
			{#if related}
				<p class="muted" role="status">{related}</p>
			{/if}
			<div class="foot">
				<div class="tools">
					{#if paste}
						<button type="button" onclick={() => picker?.click()}>Attach</button>
						<input class="picker" type="file" multiple aria-label="Attach files" tabindex="-1" bind:this={picker} onchange={picked} />
					{/if}
					{#if relate}
						<button type="button" disabled={!!picking} onclick={openPicker}>Relate a task</button>
					{/if}
				</div>
				{#if choose}
					<p class="hint" aria-live="polite">{described ? HINTS[described] : ''}</p>
					<div class="actions" role="group" aria-label="Send">
						{#each ALWAYS as m (m)}
							<button
								type="button"
								class:primary={shortcut === m}
								disabled={!modes.includes(m)}
								aria-keyshortcuts={keyShortcuts(m, shortcut, shifted)}
								onclick={() => submit(m)}
								onfocus={() => (pointed = m)}
								onblur={() => (pointed = undefined)}
								onmouseenter={() => (pointed = m)}
								onmouseleave={() => (pointed = undefined)}>{ACTION_LABELS[m]}</button
							>
						{/each}
						{#if primary}
							<button
								type="button"
								class:primary={shortcut === primary}
								aria-keyshortcuts={keyShortcuts(primary, shortcut, shifted)}
								onclick={() => submit(primary)}
								onfocus={() => (pointed = primary)}
								onblur={() => (pointed = undefined)}
								onmouseenter={() => (pointed = primary)}
								onmouseleave={() => (pointed = undefined)}>{ACTION_LABELS[primary]}</button
							>
						{/if}
					</div>
				{:else}
					<span class="hint"></span>
					<button type="submit" class="primary" aria-keyshortcuts="Control+Enter Meta+Enter">Send</button>
				{/if}
			</div>
			<p class="muted">
				{#if askOff}<span class="ask-off">Project {project} has no chat lane, so chat is off.</span>{/if}
				{#if shortcut}<span><kbd>Ctrl</kbd>+<kbd>Enter</kbd> {choose ? `sends as ${ACTION_LABELS[shortcut]}.` : 'sends.'}</span>{/if}
				{#if choose && shifted && shifted !== shortcut}
					<span><kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>Enter</kbd> sends as {ACTION_LABELS[shifted]}.</span>
				{/if}
				{#if paste}
					<span>Paste, drop or attach files; images show in the message.{files.pasting > 0 ? ' Attaching…' : ''}</span>
				{/if}
				{#if relate}
					<span id="reply-relate-hint"><kbd>#</kbd> at the start of a word relates a task, at once.</span>
				{/if}
			</p>
			{#if problem}
				<p class="problem" role="alert">{problem}</p>
			{/if}
		</form>
	{/if}
</section>

<style>
	.reply {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding-top: var(--space-4);
		border-top: 1px solid var(--color-border);
	}
	.pending {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.pending li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	.pending li.failed {
		background: var(--color-danger-bg);
	}
	.pending .text {
		flex: 1 1 12rem;
		min-width: 0;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.pending .state {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.pending .failed .state {
		color: var(--color-danger);
	}
	form {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
	}
	.foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.tools,
	.actions {
		display: flex;
		gap: var(--space-2);
	}
	.hint {
		flex: 1;
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.actions {
		justify-content: flex-end;
	}
	.picker {
		display: none;
	}
	.muted {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.muted,
	.off {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.ask-off {
		color: var(--color-warning);
	}
	.problem {
		margin: 0;
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>

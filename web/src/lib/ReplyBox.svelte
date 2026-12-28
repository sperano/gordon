<script lang="ts">
	// The thread's reply box: a message to the task's responder. Chat (the
	// project's read-only chat lane, an answer in seconds) is the default;
	// do is work on the task, as a `/gordon` comment is: on a started task
	// a follow-up run of its agent; a task that takes none (not started or
	// closed) does not list it at all, where chat and note stay listed;
	// note only records the text in the thread, and no model reads it.
	// Without a choice (the global chat, which only asks), the modes are
	// not listed and the message goes to the default one.
	// A sent message stays listed here until the transcript holds it; once
	// its stored row says Gordon recorded it, its line shows no state, as
	// the thread is about to show the message itself.
	// Typing # at the start of a word opens the relation picker: a task and
	// how it relates are picked there and sent at once as their own command,
	// whether or not the message is sent. The text itself is never read for
	// tokens: without a pick, the # stays plain text.
	// With paste, a file pasted into the message (a screenshot) is attached
	// to the task at once, and an image is named where it was pasted, so
	// the message shows it once sent (pasteattach).
	import { tick } from 'svelte';
	import { defaultMode, DO_HINTS, MODE_LABELS, NOTE_HINT, notDoneText, sendProblem, UNKNOWN_OUTCOME_TEXT, type MessageMode } from './commands';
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


	interface Props {
		project: string;
		/** The responders the task takes (the API's messageModes). */
		modes: MessageMode[];
		/** The messages sent and not yet in the transcript, oldest first. */
		pending: Tracked[];
		onsend: (mode: MessageMode, text: string) => void;
		onretry: (key: string) => void;
		/** Gives up a failed message; its text comes back for editing. */
		ondiscard: (key: string) => void;
		/** Without it the box has no relation picker and # is plain text. */
		relate?: ReplyRelations;
		/** What a do does on this task (doHint): a follow-up of the task's agent, else why Gordon refuses one (archived). */
		doHint?: string;
		/** Why no message can be sent when modes is empty; by default, the project is not routed. */
		offNote?: string;
		/** Whether the modes are listed to pick from; false sends every message to the default mode. */
		choose?: boolean;
		/** Whether the message field takes the focus once shown, so typing starts at once (the global chat). */
		autofocus?: boolean;
		/** Attaches the files pasted into the message to the task; without it a pasted file is ignored. */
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
		offNote,
		choose = true,
		autofocus = false,
		paste
	}: Props = $props();

	const MODE_HINTS = $derived<Record<MessageMode, string>>({
		ASK: 'Chat: the chat lane answers in seconds and changes nothing.',
		DO: doHint,
		NOTE: NOTE_HINT
	});
	const ALL_MODES: MessageMode[] = ['ASK', 'DO', 'NOTE'];
	// Do is listed only where the task takes one; ask and note stay, disabled, where they are off.
	const listed = $derived(ALL_MODES.filter((m) => m !== 'DO' || modes.includes(m)));

	let text = $state('');
	let chosen = $state<MessageMode | undefined>();
	let problem = $state<string | undefined>();
	const files = new PastedFiles({
		text: () => text,
		settext: (t) => (text = t),
		onproblem: (p) => (problem = p)
	});
	// The task's attachments read again: those pasted here and listed now count only once.
	$effect(() => files.seen(paste));
	const mode = $derived(chosen && modes.includes(chosen) ? chosen : defaultMode(modes));
	const askOff = $derived(modes.length > 0 && !modes.includes('ASK'));

	function submit() {
		if (!mode) {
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
		onsend(mode, text);
		text = '';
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
			submit();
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
				submit();
			}}
		>
			{#if choose}
				<fieldset class="modes">
					<legend>Send as</legend>
					{#each listed as m (m)}
						<label title={MODE_HINTS[m]}>
							<input type="radio" name="reply-mode" value={m} checked={mode === m} disabled={!modes.includes(m)} onchange={() => (chosen = m)} />
							{MODE_LABELS[m]}
						</label>
					{/each}
				</fieldset>
			{/if}
			<textarea
				aria-label="Message"
				rows="3"
				placeholder="Reply… (Ctrl+Enter sends)"
				bind:this={area}
				bind:value={text}
				aria-describedby={relate ? 'reply-relate-hint' : undefined}
				onkeydown={keydown}
				onpaste={(e) => files.paste(e, paste)}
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
				<p class="muted">
					{mode ? MODE_HINTS[mode] : ''}
					{#if askOff}<span class="ask-off">Project {project} has no chat lane, so chat is off.</span>{/if}
					<kbd>Ctrl</kbd>+<kbd>Enter</kbd> sends.
					{#if paste}
						<span>Paste a screenshot to attach it and show it in the message.{files.pasting > 0 ? ' Attaching…' : ''}</span>
					{/if}
					{#if relate}
						<span id="reply-relate-hint"><kbd>#</kbd> at the start of a word relates a task, at once.</span>
					{/if}
				</p>
				{#if relate}
					<button type="button" disabled={!!picking} onclick={openPicker}>Relate a task</button>
				{/if}
				<button type="submit" class="primary" aria-keyshortcuts="Control+Enter Meta+Enter">Send</button>
			</div>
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
	.modes {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		margin: 0;
		padding: 0;
		border: none;
	}
	.modes legend {
		float: left;
		padding: 0;
		margin-right: var(--space-4);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
	}
	.foot {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.foot .muted {
		flex: 1;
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

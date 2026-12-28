<script lang="ts">
	// The task's description under its header, in its format: an imported
	// one's (HTML made safe, or Markdown when it holds no HTML: EntryBody) or the Markdown of an edit in Gordon. With an editor
	// (onsave), Edit opens it as Markdown (an HTML one converted) and Save
	// writes it at once, Gordon's from then on. A Markdown description shows the
	// task's attached images it names (descriptionimages); a screenshot
	// pasted into the editor is attached to the task at once and named
	// where it was pasted.
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
		import { byteLength } from './commands';
	import { editableText, MAX_DESCRIPTION_BYTES, type DescriptionFormat } from './description';
	import { attachmentSources, withImages } from './descriptionimages';
	import EntryBody from './EntryBody.svelte';
	import { PastedFiles, type PasteTarget } from './pasteattach.svelte';
	import type { Attachment } from './thread';

	interface Props {
		description: string | null;
		format: DescriptionFormat;
		/** The task's attachments: the images a Markdown description names among them are shown. */
		attachments?: Attachment[];
		/** Writes the edited Markdown; without it the description is only read (an archived task, no API). */
		onsave?: (text: string) => Promise<void>;
		/** Attaches the files pasted into the editor to task; without it a pasted file is ignored. */
		paste?: PasteTarget;
		/** Whether an empty description offers "Add a description" (descriptionAddable); an existing one stays editable. */
		addable?: boolean;
	}

	let { description, format, attachments = [], onsave, paste, addable = true }: Props = $props();

	let editing = $state(false);
	let saving = $state(false);
	let text = $state('');
	let problem = $state<string | undefined>();
	const files = new PastedFiles({
		text: () => text,
		settext: (t) => (text = t),
		onproblem: (p) => (problem = p)
	});
	// The task's attachments read again: those pasted here and listed now count only once.
	$effect(() => files.seen(paste));
	const shown = $derived(description !== null && description.trim() !== '');
	const editable = $derived(onsave !== undefined && (shown || addable));
	const blocks = $derived(
		format === 'MARKDOWN' && description !== null
			? withImages(parseMarkdown(description), attachmentSources(attachments))
			: []
	);

	function open() {
		text = editableText(description, format);
		problem = undefined;
		editing = true;
	}

	async function save() {
		if (!onsave || saving) {
			return;
		}
		if (files.pasting > 0) {
			problem = 'Wait for the pasted files to be attached.';
			return;
		}
		if (byteLength(text) > MAX_DESCRIPTION_BYTES) {
			problem = `The description is over ${MAX_DESCRIPTION_BYTES / 1024} KiB.`;
			return;
		}
		saving = true;
		problem = undefined;
		try {
			await onsave(text);
			editing = false;
		} catch (e) {
			problem = `Not saved: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			saving = false;
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			void save();
		} else if (e.key === 'Escape') {
			editing = false;
		}
	}
</script>

{#if editing}
	<form
		class="description"
		aria-label="Edit the description"
		onsubmit={(e) => {
			e.preventDefault();
			void save();
		}}
	>
		<textarea
			aria-label="Description (Markdown)"
			rows="8"
			bind:value={text}
			onkeydown={keydown}
			onpaste={(e) => files.paste(e, paste)}
			disabled={saving}
		></textarea>
		<div class="foot">
			<span class="hint"
				>Markdown. Saved in Gordon.{paste
					? ' Paste a screenshot to attach it and show it here.'
					: ''}{files.pasting > 0 ? ' Attaching…' : ''}</span
			>
			<button type="button" onclick={() => (editing = false)} disabled={saving}>Cancel</button>
			<button type="submit" class="primary" disabled={saving} aria-keyshortcuts="Control+Enter Meta+Enter">
				{saving ? 'Saving…' : 'Save'}
			</button>
		</div>
		{#if problem}
			<p class="problem" role="alert">{problem}</p>
		{/if}
	</form>
{:else if shown || editable}
	<section class="description" aria-label="Description">
		{#if shown && description !== null}
			<div class="body">
				{#if format === 'MARKDOWN'}
					<Markdown {blocks} />
				{:else}
					<EntryBody entry={{ source: 'vikunja', body: description }} />
				{/if}
			</div>
		{/if}
		{#if editable}
			<button type="button" class="edit" onclick={open}>{shown ? 'Edit description' : 'Add a description'}</button>
		{/if}
	</section>
{/if}

<style>
	.description {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding-top: var(--space-3);
		border-top: 1px solid var(--color-border);
	}
	.body {
		overflow-wrap: anywhere;
	}
	.body :global(p) {
		margin: 0 0 var(--space-2);
	}
	.body :global(p:last-child) {
		margin-bottom: 0;
	}
	.edit {
		align-self: flex-start;
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
	}
	.foot {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.hint {
		flex: 1;
		color: var(--color-muted);
	}
	.problem {
		margin: 0;
		color: var(--color-danger);
	}
</style>

<script lang="ts">
	// The task's description under its header, in its format: Vikunja's
	// (HTML made safe, or Markdown when it holds no HTML: EntryBody) or the Markdown of an edit in Gordon. With an editor
	// (onsave), Edit opens it as Markdown (an HTML one converted) and Save
	// writes it at once, Gordon's from then on: the task sync and the
	// import no longer overwrite it. A Markdown description shows the
	// task's attached images it names (descriptionimages); a screenshot
	// pasted into the editor is attached to the task at once and named
	// where it was pasted.
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import type { AttachApi } from './attachments';
	import { byteLength } from './commands';
	import { editableText, MAX_DESCRIPTION_BYTES, type DescriptionFormat } from './description';
	import { attachmentImage, attachmentSources, insertImage, withImages } from './descriptionimages';
	import EntryBody from './EntryBody.svelte';
	import { failure } from './newtask';
	import type { Attachment } from './thread';
	import { uploadProblem } from './uploads';

	interface Props {
		description: string | null;
		format: DescriptionFormat;
		/** The task's attachments: the images a Markdown description names among them are shown. */
		attachments?: Attachment[];
		/** Writes the edited Markdown; without it the description is only read (an archived task, no API). */
		onsave?: (text: string) => Promise<void>;
		/** Attaches the files pasted into the editor to task; without it a pasted file is ignored. */
		paste?: { task: string; api: AttachApi; onattached?: () => void };
	}

	let { description, format, attachments = [], onsave, paste }: Props = $props();

	let editing = $state(false);
	let saving = $state(false);
	let text = $state('');
	let problem = $state<string | undefined>();
	/** How many pasted files are being attached. */
	let pasting = $state(0);
	const shown = $derived(description !== null && description.trim() !== '');
	const blocks = $derived(
		format === 'MARKDOWN' && description !== null
			? withImages(parseMarkdown(description), attachmentSources(attachments))
			: []
	);

	/** Attaches the pasted files; each image is named in the text where it was pasted. */
	async function pasted(e: ClipboardEvent & { currentTarget: HTMLTextAreaElement }) {
		const files = [...(e.clipboardData?.files ?? [])];
		if (!paste || files.length === 0) {
			return;
		}
		e.preventDefault();
		let at = e.currentTarget.selectionStart;
		problem = undefined;
		for (const file of files) {
			const refused = uploadProblem(file, 0);
			if (refused !== '') {
				problem = refused;
				continue;
			}
			pasting++;
			let sent = false;
			try {
				const receipt = await paste.api.upload(file);
				sent = true;
				const [stored] = await paste.api.attach(paste.task, [receipt.id]);
				if (stored && file.type.startsWith('image/')) {
					const before = text.length;
					text = insertImage(text, at, attachmentImage(stored.fileName, stored.id));
					at += text.length - before;
				}
			} catch (err) {
				problem = `Could not attach ${file.name}: ${failure(err)}`;
			} finally {
				pasting--;
				// A failed answer may follow a committed attach: read the attachments again all the same.
				if (sent) {
					paste.onattached?.();
				}
			}
		}
	}

	function open() {
		text = editableText(description, format);
		problem = undefined;
		editing = true;
	}

	async function save() {
		if (!onsave || saving) {
			return;
		}
		if (pasting > 0) {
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
			onpaste={pasted}
			disabled={saving}
		></textarea>
		<div class="foot">
			<span class="hint"
				>Markdown. Saved in Gordon: Vikunja's copy is left as it is.{paste
					? ' Paste a screenshot to attach it and show it here.'
					: ''}{pasting > 0 ? ' Attaching…' : ''}</span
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
{:else if shown || onsave}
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
		{#if onsave}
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

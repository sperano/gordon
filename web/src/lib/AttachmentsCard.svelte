<script lang="ts">
	// The task's attachments beside its thread, and, with api, the files
	// the owner attaches to it: each picked file is stored as an upload,
	// then the stored ones are copied into the task at once. An archived
	// task takes none.
	import { attachmentNote, type AttachApi } from './attachments';
	import { failure } from './newtask';
	import type { Attachment } from './thread';
	import { uploadProblem } from './uploads';

	let {
		task,
		attachments,
		api,
		archived = false,
		onattached
	}: {
		task: string;
		attachments: Attachment[];
		/** Attaches files; without it the attachments are only listed. */
		api?: AttachApi;
		archived?: boolean;
		/** Called once files were sent to attach, whatever the answer, to read the task's attachments again. */
		onattached?: () => void;
	} = $props();

	/** The names of the files being attached, and why the last ones could not be. */
	let uploading = $state<string[]>([]);
	let errors = $state<string[]>([]);
	const canAttach = $derived(api !== undefined && !archived);

	/** Uploads each file one attach takes, then attaches the stored ones. */
	async function attach(files: File[]) {
		const store = api;
		if (!store || files.length === 0) {
			return;
		}
		errors = [];
		const accepted: File[] = [];
		for (const file of files) {
			const problem = uploadProblem(file, accepted.length);
			if (problem === '') {
				accepted.push(file);
			} else {
				errors = [...errors, problem];
			}
		}
		uploading = accepted.map((f) => f.name);
		let sent = false;
		try {
			const results = await Promise.allSettled(accepted.map((f) => store.upload(f)));
			const ids: string[] = [];
			results.forEach((r, i) => {
				if (r.status === 'fulfilled') {
					ids.push(r.value.id);
				} else {
					errors = [...errors, `Could not attach ${accepted[i].name}: ${failure(r.reason)}`];
				}
			});
			if (ids.length > 0) {
				sent = true;
				await store.attach(task, ids);
			}
		} catch (e) {
			errors = [...errors, `Could not attach the files: ${failure(e)}`];
		} finally {
			uploading = [];
			// A failed answer may follow a committed attach (a lost
			// response): read the attachments again all the same.
			if (sent) {
				onattached?.();
			}
		}
	}
</script>

{#if attachments.length > 0 || canAttach}
	<section class="surface" aria-label="Attachments">
		<h3>Attachments</h3>
		{#if attachments.length > 0 || uploading.length > 0}
			<ul>
				{#each attachments as a (a.id)}
					<li>
						{#if a.url}
							<a href={a.url}>{a.fileName}</a>
						{:else}
							{a.fileName}
						{/if}
						<span class="meta">{attachmentNote(a)}</span>
					</li>
				{/each}
				{#each uploading as name, i (i)}
					<li>{name} <span class="meta">uploading…</span></li>
				{/each}
			</ul>
		{:else}
			<p class="empty">None.</p>
		{/if}
		{#if canAttach}
			<label class="attach">
				Attach files
				<input
					type="file"
					multiple
					disabled={uploading.length > 0}
					onchange={(e) => {
						attach([...(e.currentTarget.files ?? [])]);
						e.currentTarget.value = '';
					}}
				/>
			</label>
		{/if}
		{#each errors as problem, i (i)}
			<p class="error" role="alert">{problem}</p>
		{/each}
	</section>
{/if}

<style>
	.surface {
		padding: var(--space-4);
	}
	h3 {
		margin: 0 0 var(--space-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	li {
		overflow-wrap: anywhere;
	}
	.meta {
		display: block;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.empty {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		margin: var(--space-2) 0 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
		font-size: var(--font-size-sm);
	}
	.attach {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin-top: var(--space-2);
	}
</style>

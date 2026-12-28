<script lang="ts">
	// The read-only rendering of description-shaped text, in its format: an
	// imported HTML body (made safe, EntryBody) or Markdown, the attached
	// images it names shown (descriptionimages). Shared by TaskDescription
	// (the task's own description) and PlanPanel (the plan's recorded
	// original idea), so both render exactly as the task description does.
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import type { DescriptionFormat } from './description';
	import { attachmentSources, withImages } from './descriptionimages';
	import EntryBody from './EntryBody.svelte';
	import type { Attachment } from './thread';

	interface Props {
		text: string;
		format: DescriptionFormat;
		/** The attachments a Markdown body's image references name among them are shown. */
		attachments?: Attachment[];
	}

	let { text, format, attachments = [] }: Props = $props();

	const blocks = $derived(format === 'MARKDOWN' ? withImages(parseMarkdown(text), attachmentSources(attachments)) : []);
</script>

<div class="body">
	{#if format === 'MARKDOWN'}
		<Markdown {blocks} />
	{:else}
		<EntryBody entry={{ source: 'vikunja', body: text }} />
	{/if}
</div>

<style>
	.body {
		overflow-wrap: anywhere;
	}
	.body :global(p) {
		margin: 0 0 var(--space-2);
	}
	.body :global(p:last-child) {
		margin-bottom: 0;
	}
</style>

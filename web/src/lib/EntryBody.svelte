<script lang="ts">
	// An entry's body in its source's format: imported (source vikunja)
	// HTML and the notices Gordon recorded in HTML (made safe, isHtml),
	// Markdown for GitHub's, imported bodies that are not HTML and Gordon's own (the
	// owner's messages, the agents' replies, its notices; HTML comments
	// hidden), and plain text otherwise (a step's command and log).
	// With images, a Markdown or HTML body shows the image references it
	// answers (the task's attachments, descriptionimages) as the images.
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import { withImages, type ImageSource } from './descriptionimages';
	import HtmlNodes from './HtmlNodes.svelte';
	import { isHtml, isMarkdown, sanitize, withoutComments } from './html';
	import type { Entry } from './thread';

	interface Props {
		entry: Pick<Entry, 'source' | 'body'> & Partial<Pick<Entry, 'kind'>>;
		/** Where the image references of a body are served; with it a body shows only those (any other image stays text); without it a Markdown body's stay text and an HTML body shows only copied attachments. */
		images?: ImageSource;
	}

	let { entry, images }: Props = $props();

	const blocks = $derived.by(() => {
		const parsed = parseMarkdown(withoutComments(entry.body));
		return images ? withImages(parsed, images) : parsed;
	});

</script>

{#if entry.body !== ''}
	<div class="body">
		{#if isHtml(entry)}
			<HtmlNodes nodes={sanitize(entry.body, images)} />
		{:else if isMarkdown(entry)}
			<Markdown {blocks} />
		{:else}
			<pre>{entry.body}</pre>
		{/if}
	</div>
{/if}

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
	.body :global(blockquote) {
		margin: 0 0 var(--space-2);
		padding-left: var(--space-3);
		border-left: 3px solid var(--color-border);
		color: var(--color-muted);
	}
	pre {
		margin: 0;
		white-space: pre-wrap;
	}
</style>

<script lang="ts">
	// An entry's body in its source's format: imported (source vikunja)
	// HTML and the notices Gordon recorded in HTML (made safe, isHtml),
	// Markdown for GitHub's, imported bodies that are not HTML and Gordon's own (the
	// owner's messages, the agents' replies, its notices; HTML comments
	// hidden), and plain text otherwise (a step's command and log).
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import HtmlNodes from './HtmlNodes.svelte';
	import { isHtml, isMarkdown, sanitize, withoutComments } from './html';
	import type { Entry } from './thread';

	let { entry }: { entry: Pick<Entry, 'source' | 'body'> & Partial<Pick<Entry, 'kind'>> } = $props();

</script>

{#if entry.body !== ''}
	<div class="body">
		{#if isHtml(entry)}
			<HtmlNodes nodes={sanitize(entry.body)} />
		{:else if isMarkdown(entry)}
			<Markdown blocks={parseMarkdown(withoutComments(entry.body))} />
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

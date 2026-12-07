<script lang="ts">
	// An entry's body in its source's format: Vikunja's HTML (made safe),
	// GitHub's Markdown, Gordon's plain text (a step's command and log).
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import HtmlNodes from './HtmlNodes.svelte';
	import { sanitize } from './html';
	import type { Entry } from './thread';

	let { entry }: { entry: Pick<Entry, 'source' | 'body'> } = $props();
</script>

{#if entry.body !== ''}
	<div class="body">
		{#if entry.source === 'vikunja'}
			<HtmlNodes nodes={sanitize(entry.body)} />
		{:else if entry.source === 'github'}
			<Markdown blocks={parseMarkdown(entry.body)} />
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

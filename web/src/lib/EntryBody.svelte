<script lang="ts">
	// An entry's body in its source's format: Vikunja's HTML and Gordon's
	// notices (made safe), GitHub's Markdown, Gordon's Markdown for a
	// message sent through it (the owner's, an agent's reply) and plain
	// text otherwise (a step's command and log).
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import HtmlNodes from './HtmlNodes.svelte';
	import { isHtml, sanitize } from './html';
	import type { Entry } from './thread';

	let { entry }: { entry: Pick<Entry, 'source' | 'body'> & Partial<Pick<Entry, 'kind'>> } = $props();

	const GORDON_MARKDOWN = new Set(['owner_message', 'agent_reply']);
	const markdown = $derived(entry.source === 'github' || (entry.source === 'gordon' && GORDON_MARKDOWN.has(entry.kind ?? '')));
</script>

{#if entry.body !== ''}
	<div class="body">
		{#if isHtml(entry)}
			<HtmlNodes nodes={sanitize(entry.body)} />
		{:else if markdown}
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

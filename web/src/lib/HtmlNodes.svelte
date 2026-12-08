<script lang="ts">
	import HtmlNodes from './HtmlNodes.svelte';
	import type { HtmlNode } from './html';

	let { nodes }: { nodes: HtmlNode[] } = $props();
</script>

{#each nodes as node, i (i)}
	{#if node.type === 'text'}{node.text}{:else if node.tag === 'a'}<a
			href={node.href}
			target="_blank"
			rel="noopener noreferrer"><HtmlNodes nodes={node.children} /></a
		>{:else if node.tag === 'img'}<img src={node.src} alt={node.alt} loading="lazy" />{:else if node.tag === 'br' || node.tag === 'hr'}<svelte:element
			this={node.tag}
		/>{:else}<svelte:element this={node.tag}><HtmlNodes nodes={node.children} /></svelte:element>{/if}
{/each}

<style>
	img {
		max-width: 100%;
		height: auto;
	}
</style>

<script lang="ts">
	import { projectHref } from './projectchrome';

	interface Props {
		heading: string;
		project: string | null;
		/** The project's chat page, linked beside the heading; none without it. */
		chat?: string;
	}

	let { heading, project, chat }: Props = $props();
</script>

<div class="masthead">
	<h1>{#if project}<a href={projectHref(project)}>{project}</a><span class="separator" aria-hidden="true"> / </span>{/if}<span>{heading}</span></h1>
	{#if chat && project}
		<a class="chat" href={chat} title={`Chat with ${project}'s chat Session`}>Project chat</a>
	{/if}
</div>

<style>
	.masthead {
		display: flex;
		align-items: baseline;
		gap: var(--space-4);
	}
	.chat {
		font-size: var(--font-size-sm);
		font-weight: 400;
	}
	h1 {
		display: flex;
		align-items: baseline;
		margin: 0;
		font-size: var(--font-size-md);
	}
	h1 a {
		color: var(--color-fg);
		font-weight: 800;
		text-decoration: none;
	}
	h1 a:hover {
		text-decoration: underline;
	}
	.separator {
		margin: 0 var(--space-2);
		color: var(--color-muted);
	}
</style>

<script lang="ts">
	import { projectHref } from './projectchrome';

	interface Props {
		heading: string;
		project: string | null;
	}

	let { heading, project }: Props = $props();
</script>

<h1>{#if project}<a href={projectHref(project)}>{project}</a><span class="separator" aria-hidden="true"> / </span>{/if}<span>{heading}</span></h1>

<style>
	h1 {
		display: flex;
		align-items: baseline;
		margin: 0;
		font-size: var(--font-size-md);
	}
	a {
		color: var(--color-fg);
		font-weight: 800;
		text-decoration: none;
	}
	a:hover {
		text-decoration: underline;
	}
	.separator {
		margin: 0 var(--space-2);
		color: var(--color-muted);
	}
</style>

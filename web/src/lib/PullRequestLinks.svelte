<script lang="ts">
	// A task's agent pull requests as chips, each a link to it on GitHub
	// (a new tab): what the board's cards and the list's rows show.
	import type { PullRequest } from './thread';

	interface Props {
		pullRequests: PullRequest[];
	}

	let { pullRequests }: Props = $props();
</script>

{#each pullRequests as pr (pr.url)}
	<a class="chip merged pr" href={pr.url} target="_blank" rel="noopener noreferrer" draggable="false"
		>{pr.repository}#{pr.number}</a
	>
{/each}

<style>
	.pr {
		text-decoration: none;
	}
</style>

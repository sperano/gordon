<script lang="ts">
	// A task's origin as a chip: what filed it, when it is not the owner
	// or an agent; nothing for none.
	import { originLabel, type TaskOrigin } from './inbox';

	let { origin }: { origin: TaskOrigin | null | undefined } = $props();
</script>

{#if origin}
	<span class="chip info" title="Filed by the {originLabel(origin)} agent">{originLabel(origin)}</span>
{/if}

<script lang="ts">
	// A tag as a chip: its colour as a swatch, then its name.
	import type { TaskTag } from './tags';

	interface Props {
		tag: TaskTag;
	}

	let { tag }: Props = $props();
</script>

<span class="chip tag" title="Tag {tag.name}"
	><span class="swatch" style:background={tag.color} aria-hidden="true"></span>{tag.name}</span
>

<style>
	.tag {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.swatch {
		display: inline-block;
		width: 0.6rem;
		height: 0.6rem;
		flex: 0 0 auto;
		border-radius: 50%;
	}
</style>

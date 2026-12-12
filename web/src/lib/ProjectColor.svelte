<script lang="ts">
	import { isRgbColor } from './settings';

	interface Props {
		/** A #rrggbb or one of settings.PROJECT_COLORS; empty renders nothing. */
		color: string;
	}

	let { color }: Props = $props();
</script>

{#if isRgbColor(color)}
	<span class="swatch" style:background={color} aria-hidden="true"></span>
{:else if color}
	<span class="swatch {color}" aria-hidden="true"></span>
{/if}

<style>
	.swatch {
		display: inline-block;
		width: 0.75rem;
		height: 0.75rem;
		flex: 0 0 auto;
		border-radius: 50%;
		background: var(--color-muted);
	}
	.violet {
		background: var(--color-parent-1);
	}
	.teal {
		background: var(--color-parent-2);
	}
	.orange {
		background: var(--color-parent-3);
	}
	.pink {
		background: var(--color-parent-4);
	}
	.blue {
		background: var(--color-parent-5);
	}
	.green {
		background: var(--color-parent-6);
	}
</style>

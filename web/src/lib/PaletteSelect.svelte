<script lang="ts">
	import { onMount } from 'svelte';
	import { applyPalette, PALETTE_LABELS, PALETTES, readPalette, storePalette, toPalette, watchPalette, type Palette } from './palette';
	import { localStore } from './theme';

	let palette = $state<Palette>(readPalette(localStore()));

	function choose(value: string) {
		palette = toPalette(value);
		storePalette(localStore(), palette);
		applyPalette(document.documentElement, palette);
	}

	onMount(() =>
		watchPalette(window, (next) => {
			palette = next;
			applyPalette(document.documentElement, next);
		})
	);
</script>

<label class="palette-select">
	Colours
	<select value={palette} onchange={(e) => choose(e.currentTarget.value)}>
		{#each PALETTES as value (value)}
			<option {value}>{PALETTE_LABELS[value]}</option>
		{/each}
	</select>
</label>

<style>
	.palette-select {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin-top: var(--space-2);
		font-size: var(--font-size-xs);
		color: var(--color-nav-muted);
	}
	select {
		font-size: var(--font-size-xs);
		padding: 0 var(--space-1);
	}
</style>

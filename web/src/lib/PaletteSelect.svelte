<script lang="ts">
	import { onMount } from 'svelte';
	import {
		applyPalette,
		PALETTE_CHOICE_LABELS,
		PALETTE_CHOICES,
		readPaletteChoice,
		resolvePalette,
		storePaletteChoice,
		toPaletteChoice,
		watchPaletteChoice,
		type PaletteChoice
	} from './palette';
	import { localStore } from './theme';

	// A random choice's palette for this page load is theme-init.js's draw;
	// only a new choice, here or in another tab, draws again.
	let choice = $state<PaletteChoice>(readPaletteChoice(localStore()));

	function show(next: PaletteChoice) {
		choice = next;
		applyPalette(document.documentElement, resolvePalette(next));
	}

	function choose(value: string) {
		const next = toPaletteChoice(value);
		storePaletteChoice(localStore(), next);
		show(next);
	}

	onMount(() => watchPaletteChoice(window, show));
</script>

<label class="palette-select">
	Colors
	<select value={choice} onchange={(e) => choose(e.currentTarget.value)}>
		{#each PALETTE_CHOICES as value (value)}
			<option {value}>{PALETTE_CHOICE_LABELS[value]}</option>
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

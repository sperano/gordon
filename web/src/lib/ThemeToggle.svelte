<script lang="ts">
	import { onMount } from 'svelte';
	import { applyTheme, localStore, readTheme, storeTheme, THEMES, watchTheme, type Theme } from './theme';

	const labels: Record<Theme, string> = { system: 'System', light: 'Light', dark: 'Dark' };

	let theme = $state<Theme>(readTheme(localStore()));

	function choose(next: Theme) {
		theme = next;
		storeTheme(localStore(), next);
		applyTheme(document.documentElement, next);
	}

	onMount(() =>
		watchTheme(window, (next) => {
			theme = next;
			applyTheme(document.documentElement, next);
		})
	);
</script>

<fieldset class="theme-toggle">
	<legend>Theme</legend>
	{#each THEMES as value (value)}
		<label class:checked={theme === value}>
			<input type="radio" name="theme" {value} checked={theme === value} onchange={() => choose(value)} />
			{labels[value]}
		</label>
	{/each}
</fieldset>

<style>
	.theme-toggle {
		display: inline-flex;
		gap: 0;
		margin: 0;
		padding: 0;
		border: 1px solid var(--color-nav-muted);
		border-radius: var(--radius-pill);
		overflow: hidden;
	}
	legend {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
	label {
		padding: 0 var(--space-2);
		font-size: var(--font-size-xs);
		color: var(--color-nav-muted);
		cursor: pointer;
	}
	label.checked {
		background: var(--color-nav-current);
		color: var(--color-nav-fg);
	}
	label:focus-within {
		outline: 2px solid var(--color-nav-focus);
		outline-offset: -2px;
	}
	input {
		position: absolute;
		opacity: 0;
		width: 1px;
		height: 1px;
	}
</style>

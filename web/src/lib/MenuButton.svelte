<script lang="ts" module>
	/** One item of a MenuButton's menu. */
	export interface MenuItem {
		/** Unique among the menu's items. */
		id: string;
		label: string;
		/** The item's title: what it does, or why it is disabled. */
		hint?: string;
		/** Why it cannot be chosen now: the item shows disabled. */
		disabled?: string;
		danger?: boolean;
		/** The menu stays open once chosen (an item that swaps the menu's items, as Move to project… does). */
		keepOpen?: boolean;
		onselect: () => void;
	}
</script>

<script lang="ts">
	// A button that opens a menu of items under it (the stage's More ▾,
	// the header's Task ▾). Choosing an item closes it, as do Escape and a
	// click anywhere else; the focus goes back to the button, but for a
	// click elsewhere, which leaves it where that click put it.
	import { tick } from 'svelte';

	interface Props {
		label: string;
		items: MenuItem[];
		/** The menu's own name; the button's label by default. */
		menuLabel?: string;
		/** Called whenever the menu closes (its items may be swapped back). */
		onclose?: () => void;
	}

	let { label, items, menuLabel, onclose }: Props = $props();

	let open = $state(false);
	let root = $state<HTMLElement>();
	let button = $state<HTMLButtonElement>();

	/** Closes the menu; refocus puts the focus back on the button (a choice, Escape, the button itself). */
	async function close(refocus = true) {
		if (!open) {
			return;
		}
		open = false;
		onclose?.();
		if (refocus) {
			await tick();
			button?.focus();
		}
	}

	function choose(item: MenuItem) {
		if (item.disabled) {
			return;
		}
		item.onselect();
		if (!item.keepOpen) {
			void close();
		}
	}

	/** A click outside the menu closes it. The event's path is read, not its target's place in the
	 * page: an item that swaps the menu's items (Move to project…) is gone from the page by the
	 * time the click reaches the window, yet was inside the menu when clicked. */
	function outside(e: MouseEvent) {
		if (open && root && !e.composedPath().includes(root)) {
			void close(false);
		}
	}
</script>

<svelte:window onclick={outside} onkeydown={(e) => e.key === 'Escape' && void close()} />

<div class="menu-button" bind:this={root}>
	<button
		type="button"
		bind:this={button}
		aria-haspopup="menu"
		aria-expanded={open}
		onclick={() => (open ? void close() : (open = true))}>{label}</button
	>
	{#if open}
		<div class="menu" role="menu" aria-label={menuLabel ?? label}>
			{#each items as item (item.id)}
				<button
					type="button"
					role="menuitem"
					class:danger={item.danger}
					title={item.disabled ?? item.hint}
					aria-disabled={item.disabled ? 'true' : undefined}
					onclick={() => choose(item)}>{item.label}</button
				>
			{/each}
		</div>
	{/if}
</div>

<style>
	.menu-button {
		position: relative;
		display: inline-block;
	}
	.menu-button > button {
		white-space: nowrap;
	}
	.menu {
		position: absolute;
		right: 0;
		top: calc(100% + var(--space-1));
		z-index: 10;
		display: flex;
		flex-direction: column;
		min-width: 12rem;
		padding: var(--space-1) 0;
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
		box-shadow: 0 4px 12px var(--color-shadow);
	}
	.menu button {
		text-align: left;
		border: 0;
		border-radius: 0;
		background: transparent;
		color: var(--color-fg);
		padding: var(--space-2) var(--space-3);
		font-size: var(--font-size-sm);
	}
	.menu button:hover:not([aria-disabled='true']) {
		background: var(--color-hover);
	}
	.menu button[aria-disabled='true'] {
		color: var(--color-muted);
		cursor: default;
	}
	.menu button.danger {
		color: var(--color-danger);
	}
</style>

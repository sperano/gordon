<script lang="ts">
	// A build's cancel: the Cancel button, then Confirm or Keep (Escape
	// keeps), then "Cancelling…" until Gordon says what became of it.
	import type { CancelControls } from './buildsview';

	let { id, cancel }: { id: string; cancel: CancelControls } = $props();

	const focus = (el: HTMLElement) => el.focus();
	/** Set by Keep, so the Cancel button it brings back takes the focus. */
	let refocus = false;
	const focusAfterKeep = (el: HTMLElement) => {
		if (refocus) {
			refocus = false;
			el.focus();
		}
	};

	function keep() {
		refocus = true;
		cancel.onkeep();
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			keep();
		}
	}
</script>

{#if cancel.cancelling}
	<span class="note" role="status">Cancelling…</span>
{:else if cancel.confirming}
	<span class="confirm" role="group" aria-label="Cancel build {id}?">
		<span>Cancel build <code>{id}</code>?</span>
		<button type="button" class="danger" {@attach focus} onclick={cancel.onconfirm} onkeydown={keydown}>Confirm</button>
		<button type="button" onclick={keep} onkeydown={keydown}>Keep</button>
	</span>
{:else}
	<button type="button" aria-label="Cancel build {id}" {@attach focusAfterKeep} onclick={cancel.onask}>Cancel</button>
{/if}

<style>
	.note {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.confirm {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.danger {
		border-color: var(--color-danger);
		color: var(--color-danger);
	}
</style>

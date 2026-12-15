<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { taskHref } from './inbox';
	import { kindLabel, type Notification } from './notifications';
	import { TOAST_MS } from './toasts';

	interface Props {
		/** The toasts on screen, oldest first. */
		toasts: Notification[];
		dismiss: (id: string) => void;
		visibleMs?: number;
		/** The viewport offset, in pixels, the stack starts below (the
		 * bell's bottom edge, so no toast covers it). */
		top?: number;
	}

	let { toasts, dismiss, visibleMs = TOAST_MS, top = 0 }: Props = $props();

	/** Pointer or focus in the stack: no toast leaves under the reader.
	 * Each is tracked apart, so one leaving keeps the other's hold. */
	let pointed = $state(false);
	let focused = $state(false);
	const held = $derived(pointed || focused);
	const timers = new Map<string, ReturnType<typeof setTimeout>>();
	let stack: HTMLElement | undefined = $state();

	function clear(id: string) {
		clearTimeout(timers.get(id));
		timers.delete(id);
	}

	$effect(() => {
		const ids = new Set(toasts.map((n) => n.id));
		for (const id of [...timers.keys()]) {
			if (held || !ids.has(id)) {
				clear(id);
			}
		}
		if (held) {
			return;
		}
		// Each toast left alone gets its whole time again.
		for (const n of toasts) {
			if (!timers.has(n.id)) {
				timers.set(
					n.id,
					setTimeout(() => {
						timers.delete(n.id);
						dismiss(n.id);
					}, visibleMs)
				);
			}
		}
	});

	// Removing the focused toast need not fire focusout (browsers differ),
	// so once the list changes the hold is checked against the page.
	$effect(() => {
		void toasts;
		untrack(() => {
			if (focused && !stack?.contains(document.activeElement)) {
				focused = false;
			}
		});
	});

	onDestroy(() => [...timers.keys()].forEach(clear));

	function release(e: FocusEvent) {
		const to = e.relatedTarget;
		if (!(to instanceof Node && (e.currentTarget as Node).contains(to))) {
			focused = false;
		}
	}
</script>

<section
	bind:this={stack}
	class="toasts"
	style:--toasts-top={`${top}px`}
	aria-label="New notifications"
	aria-live="polite"
	onmouseenter={() => (pointed = true)}
	onmouseleave={() => (pointed = false)}
	onfocusin={() => (focused = true)}
	onfocusout={release}
>
	{#each toasts as n (n.id)}
		<div class="surface toast" role="status">
			<div class="text">
				<span class="meta">{kindLabel(n.kind)} · {n.project}</span>
				<a href={taskHref({ id: n.task })} onclick={() => dismiss(n.id)}>{n.title}</a>
			</div>
			<button type="button" aria-label={`Dismiss ${n.title}`} onclick={() => dismiss(n.id)}>✕</button>
		</div>
	{/each}
</section>

<style>
	.toasts {
		position: fixed;
		top: calc(var(--toasts-top) + var(--space-2));
		right: var(--space-4);
		z-index: 20;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		width: var(--toast-width);
		max-width: calc(100vw - 2 * var(--space-4));
		pointer-events: none;
	}
	.toast {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-4);
		background: var(--color-toast-bg);
		border-color: var(--color-toast-border);
		border-left-width: var(--space-1);
		box-shadow: 0 var(--space-1) var(--space-3) var(--color-shadow);
		pointer-events: auto;
	}
	.text {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

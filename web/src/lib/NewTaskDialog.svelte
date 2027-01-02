<script lang="ts">
	import { onMount } from 'svelte';
	import { trapTab } from './dialog';
	import NewTaskPanel from './NewTaskPanel.svelte';
	import type { NewTaskApi } from './newtask';

	interface Props {
		api: NewTaskApi;
		project?: string | null;
		newKey?: () => string;
		storage?: Pick<Storage, 'getItem' | 'setItem'> | undefined;
		onclose: () => void;
		/** A task was stored for creation in project. */
		oncreated?: (project: string) => void;
		/** Gordon created the stored task, of Gordon id id: the caller closes the dialog and opens its page. */
		onopen?: (id: string) => void;
	}

	let { api, project = null, newKey, storage, onclose, oncreated, onopen }: Props = $props();

	const uid = $props.id();
	let view = $state<'line' | 'form'>('line');
	let dialog: HTMLDivElement;

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			onclose();
			return;
		}
		trapTab(e, dialog);
	}

	// Closing gives the focus back to what opened the dialog.
	onMount(() => {
		const opener = document.activeElement;
		return () => {
			if (opener instanceof HTMLElement) {
				opener.focus();
			}
		};
	});
</script>

<div class="backdrop" role="presentation" onclick={onclose}></div>
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
	bind:this={dialog}
	class={['dialog', 'surface', view]}
	role="dialog"
	aria-modal="true"
	aria-labelledby={`${uid}-title`}
	tabindex="-1"
	onkeydown={keydown}
>
	<header class="head">
		<h2 id={`${uid}-title`}>New task</h2>
		<button type="button" class="close" aria-label="Close" onclick={onclose}>×</button>
	</header>
	<NewTaskPanel {api} start="line" {project} {newKey} {storage} onview={(v) => (view = v)} {oncreated} {onopen} />
</div>

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 10;
		background: var(--color-shadow);
		opacity: 0.6;
	}
	.dialog {
		position: fixed;
		top: 10vh;
		left: 50%;
		z-index: 11;
		box-sizing: border-box;
		width: min(44rem, calc(100vw - var(--space-8)));
		max-height: 85vh;
		overflow-y: auto;
		transform: translateX(-50%);
	}
	.dialog.form {
		top: 5vh;
		max-height: 90vh;
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: var(--space-3);
	}
	.head h2 {
		margin: 0;
		font-size: var(--font-size-md);
	}
	.close {
		border: none;
		background: none;
		font-size: var(--font-size-lg);
		line-height: 1;
	}
</style>

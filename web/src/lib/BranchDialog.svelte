<script lang="ts">
	// Branch a message into a subtask: the new-task form in a dialog, its
	// project, title, description and parent taken from the message and the
	// task. Nothing is created before the form is sent.
	import { onMount } from 'svelte';
	import { branchDraft } from './branch';
	import { trapTab } from './dialog';
	import NewTaskForm from './NewTaskForm.svelte';
	import { failure, type NewTaskApi, type NewTaskProject } from './newtask';
	import { isGlobalChat, type Entry, type TaskSummary } from './thread';

	interface Props {
		api: NewTaskApi;
		task: TaskSummary;
		/** The message being branched. */
		entry: Entry;
		newKey: () => string;
		/** The subtask was stored under key, as a branch of the message or not. */
		onbranched: (stored: { project: string; key: string; title: string; branch: boolean }) => void;
		onclose: () => void;
	}

	let { api, task, entry, newKey, onbranched, onclose }: Props = $props();

	const uid = $props.id();
	let options = $state<NewTaskProject[] | undefined>();
	let error = $state<string | undefined>();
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
		dialog.focus();
		api.options().then(
			(o) => (options = o),
			(e: unknown) => (error = `Could not read the projects: ${failure(e)}`)
		);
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
	class="dialog surface"
	role="dialog"
	aria-modal="true"
	aria-labelledby={`${uid}-title`}
	tabindex="-1"
	onkeydown={keydown}
>
	<header class="head">
		<h2 id={`${uid}-title`}>{isGlobalChat(task) ? 'Branch into a new task' : 'Branch into a subtask'}</h2>
		<button type="button" class="close" aria-label="Close" onclick={onclose}>×</button>
	</header>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{:else if options === undefined}
		<p class="muted">Reading the projects…</p>
	{:else if options.length === 0}
		<p class="error" role="alert">No project is configured: no task can be created.</p>
	{:else}
		<NewTaskForm
			{options}
			initial={branchDraft(options, task, entry)}
			create={api.create}
			upload={api.upload}
			loadTasks={api.tasks}
			loadTask={api.task}
			{newKey}
			oncreated={(project, stored) => {
				onbranched({ project, ...stored });
				onclose();
			}}
		/>
	{/if}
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
		top: 5vh;
		left: 50%;
		z-index: 11;
		box-sizing: border-box;
		width: min(44rem, calc(100vw - var(--space-8)));
		max-height: 90vh;
		overflow-y: auto;
		transform: translateX(-50%);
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
	.muted,
	.error {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
	}
	.error {
		color: var(--color-danger);
	}
</style>

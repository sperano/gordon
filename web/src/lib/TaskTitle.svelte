<script lang="ts">
	// The task header's title. With an editor (api), clicking it opens it
	// in a one-line field: Enter or leaving the field saves it at once (a
	// title left unchanged writes nothing), Escape puts it back.
	import { titleProblem, type TitleApi, type TitleState } from './title';
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		/** Sets the task's title; without it the title is only shown. */
		api?: TitleApi;
		/** The task's title as the write answered it. */
		onchange?: (state: TitleState) => void;
	}

	let { task, api, onchange = () => {} }: Props = $props();

	let editing = $state(false);
	let saving = $state(false);
	let text = $state('');
	let problem = $state<string | undefined>();

	function open() {
		text = task.title;
		problem = undefined;
		editing = true;
	}

	function close() {
		editing = false;
		problem = undefined;
	}

	async function save() {
		// A field closed by Escape, or already being saved, blurs as it goes: that is no save.
		if (!api || !editing || saving) {
			return;
		}
		if (text.trim() === task.title) {
			close();
			return;
		}
		problem = titleProblem(text);
		if (problem) {
			return;
		}
		saving = true;
		try {
			onchange(await api.edit(task.id, text.trim()));
			close();
		} catch (e) {
			problem = `Not saved: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			saving = false;
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			close();
		}
	}

	/** Focuses and selects the field once it is drawn. */
	function focus(input: HTMLInputElement) {
		input.focus();
		input.select();
	}
</script>

{#if editing}
	<form
		class="edit"
		aria-label="Edit the title"
		onsubmit={(e) => {
			e.preventDefault();
			void save();
		}}
	>
		<input
			aria-label="Title"
			bind:value={text}
			onkeydown={keydown}
			onblur={() => void save()}
			disabled={saving}
			use:focus
		/>
		{#if problem}<p class="problem" role="alert">{problem}</p>{/if}
	</form>
{:else if api && !task.archived}
	<h2><button type="button" class="title-button" title="Edit the title" onclick={open}>{task.title}</button></h2>
{:else}
	<h2>{task.title}</h2>
{/if}

<style>
	h2 {
		margin: 0;
	}
	.title-button {
		padding: 0;
		border: none;
		background: none;
		color: inherit;
		font: inherit;
		text-align: start;
		cursor: text;
	}
	.title-button:hover {
		text-decoration: underline dotted;
	}
	.edit {
		display: flex;
		flex: 1;
		flex-direction: column;
		gap: var(--space-1);
	}
	input {
		width: 100%;
		box-sizing: border-box;
		font-size: var(--font-size-xl);
		font-weight: bold;
	}
	.problem {
		margin: 0;
		color: var(--color-danger);
	}
</style>

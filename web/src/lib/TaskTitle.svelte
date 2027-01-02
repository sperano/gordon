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

	/** The field's own width, in characters: one, so the sizer's text,
	 * not the browser's default of twenty, sets how wide it is drawn. */
	const INTRINSIC_SIZE = 1;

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
		<!-- The sizer draws the text a second time, hidden, in the field's
		     grid cell: the field is as wide as its text, never the whole row. -->
		<span class="sizer" data-value={text}>
			<input
				class="title-field"
				aria-label="Title"
				size={INTRINSIC_SIZE}
				bind:value={text}
				onkeydown={keydown}
				onblur={() => void save()}
				disabled={saving}
				use:focus
			/>
		</span>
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
	/* The field sits where the heading is, at its size: the heading's
	   font and line height, a thin border the negative margins take back,
	   so opening it moves neither the row nor the text. */
	.edit {
		flex: 0 1 auto;
		min-width: 0;
		margin: calc(-1 * var(--title-field-border))
			calc(-1 * (var(--title-field-pad) + var(--title-field-border)));
	}
	.sizer {
		display: grid;
		max-width: 100%;
	}
	.sizer::after,
	.title-field {
		grid-area: 1 / 1;
		box-sizing: border-box;
		height: calc(var(--font-size-lg) * var(--line-height-tight) + 2 * var(--title-field-border));
		margin: 0;
		padding: 0 calc(var(--title-field-pad) + var(--title-field-room)) 0 var(--title-field-pad);
		border: var(--title-field-border) solid transparent;
		font-family: inherit;
		font-size: var(--font-size-lg);
		font-weight: bold;
		line-height: var(--line-height-tight);
	}
	.sizer::after {
		content: attr(data-value) ' ';
		visibility: hidden;
		overflow: hidden;
		white-space: pre;
	}
	.title-field {
		width: 100%;
		min-width: 0;
		padding-inline-end: var(--title-field-pad);
		border-color: var(--color-control-border);
		outline-offset: 0;
	}
	/* Under the title row, over what follows: the header keeps its height.
	   Placed against the row (TaskHeader's positioned .title), not the
	   field: the row spans the page, the field starts past the badge. As
	   wide as its text, up to a cap and never past the row, then it wraps:
	   a long message stays inside the page. */
	.problem {
		position: absolute;
		top: 100%;
		left: 0;
		z-index: 1;
		margin: var(--space-1) 0 0;
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		background: var(--color-surface);
		color: var(--color-danger);
		width: max-content;
		max-width: min(var(--title-problem-width), 100%);
		overflow-wrap: anywhere;
	}
</style>

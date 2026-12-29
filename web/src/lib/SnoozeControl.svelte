<script lang="ts">
	// The task header's snooze: for five days, until a chosen date (its
	// button shows once a date is picked, and focus goes back to the date
	// once its snooze clears the date and takes the button away, unless the
	// user moved focus out of the control meanwhile) or until
	// the blockers settle, and its end (the header shows the snooze in
	// force). A snooze only takes the task out of the inbox; its status
	// stays.
	import {
		DEFAULT_SNOOZE_DAYS,
		dateStart,
		snoozeLabel,
		type SnoozeApi,
		type SnoozeChoice,
		type SnoozeState
	} from './snooze';
	import { tick } from 'svelte';
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		api: SnoozeApi;
		/** The task's snooze as the write answered it. */
		onchange: (state: SnoozeState) => void;
	}

	let { task, api, onchange }: Props = $props();

	let date = $state('');
	let dateField = $state<HTMLInputElement | undefined>();
	let group = $state<HTMLDivElement | undefined>();
	let busy = $state(false);
	let error = $state<string | undefined>();

	const label = $derived(snoozeLabel(task));
	const until = $derived(dateStart(date));

	/** Sends a write; true once its answer is passed on. */
	async function write(send: () => Promise<SnoozeState>): Promise<boolean> {
		busy = true;
		error = undefined;
		try {
			onchange(await send());
			date = '';
			return true;
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
			return false;
		} finally {
			busy = false;
		}
	}

	const snooze = (choice: SnoozeChoice) => write(() => api.snooze(task.id, choice));

	/** Whether focus is still on the control (or lost to the page) rather than moved elsewhere. */
	function focusStayed(): boolean {
		const active = document.activeElement;
		return !active || active === document.body || (group?.contains(active) ?? false);
	}

	// The button that was clicked is gone once the date clears, so focus
	// goes to the date field (enabled again once the update lands), unless
	// the user moved it elsewhere while the snooze was under way.
	async function snoozeUntil(until: string) {
		if (!(await snooze({ until })) || !focusStayed()) return;
		await tick();
		dateField?.focus();
	}
</script>

<div class="snooze" bind:this={group} role="group" aria-label="Snooze">
	{#if label}
		<button type="button" disabled={busy} onclick={() => write(() => api.unsnooze(task.id))}>Unsnooze</button>
	{/if}
	<button type="button" disabled={busy} onclick={() => snooze({ days: DEFAULT_SNOOZE_DAYS })}
		>Snooze {DEFAULT_SNOOZE_DAYS} days</button
	>
	<label>
		<span class="visually-hidden">Snooze until</span>
		<input type="date" bind:this={dateField} bind:value={date} disabled={busy} />
	</label>
	{#if until}
		<button type="button" disabled={busy} onclick={() => until && snoozeUntil(until)}>Snooze until</button>
	{/if}
	{#if (task.openBlockers ?? 0) > 0 && !task.snoozedUntilUnblocked}
		<button type="button" disabled={busy} onclick={() => snooze({ untilUnblocked: true })}>Snooze until unblocked</button>
	{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</div>

<style>
	/* Its pieces lay out in the header's row. */
	.snooze {
		display: contents;
	}
	/* Under the header's row, on a line of its own. */
	.error {
		flex-basis: 100%;
		order: 1;
		margin: 0;
		color: var(--color-danger);
	}
	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
</style>

<script lang="ts">
	// The task header's snooze: for five days, until a chosen date (its
	// button shows once a date is picked) or until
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
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		api: SnoozeApi;
		/** The task's snooze as the write answered it. */
		onchange: (state: SnoozeState) => void;
	}

	let { task, api, onchange }: Props = $props();

	let date = $state('');
	let busy = $state(false);
	let error = $state<string | undefined>();

	const label = $derived(snoozeLabel(task));
	const until = $derived(dateStart(date));

	async function write(send: () => Promise<SnoozeState>) {
		busy = true;
		error = undefined;
		try {
			onchange(await send());
			date = '';
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
		} finally {
			busy = false;
		}
	}

	const snooze = (choice: SnoozeChoice) => write(() => api.snooze(task.id, choice));
</script>

<div class="snooze" role="group" aria-label="Snooze">
	{#if label}
		<button type="button" disabled={busy} onclick={() => write(() => api.unsnooze(task.id))}>Unsnooze</button>
	{/if}
	<button type="button" disabled={busy} onclick={() => snooze({ days: DEFAULT_SNOOZE_DAYS })}
		>Snooze {DEFAULT_SNOOZE_DAYS} days</button
	>
	<label>
		<span class="visually-hidden">Snooze until</span>
		<input type="date" bind:value={date} disabled={busy} />
	</label>
	{#if until}
		<button type="button" disabled={busy} onclick={() => until && snooze({ until })}>Snooze until</button>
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

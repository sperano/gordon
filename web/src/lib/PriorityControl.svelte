<script lang="ts">
	// The task header's priority select: low, normal, high or urgent,
	// written at once (the header shows the priority in force). Every task
	// has one: there is no choice clearing it.
	import {
		DEFAULT_PRIORITY,
		PRIORITIES,
		priorityLabel,
		type PriorityApi,
		type PriorityState,
		type TaskPriority
	} from './priority';
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		api: PriorityApi;
		/** The task's priority as the write answered it. */
		onchange: (state: PriorityState) => void;
	}

	let { task, api, onchange }: Props = $props();

	let busy = $state(false);
	let error = $state<string | undefined>();

	async function choose(e: Event & { currentTarget: HTMLSelectElement }) {
		const priority = e.currentTarget.value as TaskPriority;
		e.currentTarget.value = task.priority ?? DEFAULT_PRIORITY;
		busy = true;
		error = undefined;
		try {
			onchange(await api.set(task.id, priority));
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}
</script>

<div class="priority" role="group" aria-label="Priority">
	<label>
		Priority
		<select value={task.priority ?? DEFAULT_PRIORITY} disabled={busy} onchange={choose}>
			{#each PRIORITIES as p (p)}
				<option value={p}>{priorityLabel(p)}</option>
			{/each}
		</select>
	</label>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</div>

<style>
	/* Its pieces lay out in the header's row. */
	.priority {
		display: contents;
	}
	label {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--font-size-sm);
	}
	/* Under the header's row, on a line of its own. */
	.error {
		flex-basis: 100%;
		order: 1;
		margin: 0;
		color: var(--color-danger);
	}
</style>

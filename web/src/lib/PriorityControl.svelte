<script lang="ts">
	// The task header's priority select: none, low, medium, high or
	// urgent, written at once (the header shows the priority in force).
	import { PRIORITIES, priorityLabel, type PriorityApi, type PriorityState, type TaskPriority } from './priority';
	import type { TaskSummary } from './thread';

	interface Props {
		task: TaskSummary;
		api: PriorityApi;
		/** The task's priority as the write answered it. */
		onchange: (state: PriorityState) => void;
	}

	let { task, api, onchange }: Props = $props();

	/** The select's value for no priority. */
	const NONE = '';

	let busy = $state(false);
	let error = $state<string | undefined>();

	async function choose(e: Event & { currentTarget: HTMLSelectElement }) {
		const picked = e.currentTarget.value;
		const priority = picked === NONE ? null : (picked as TaskPriority);
		e.currentTarget.value = task.priority ?? NONE;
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
		<select value={task.priority ?? NONE} disabled={busy} onchange={choose}>
			<option value={NONE}>none</option>
			{#each PRIORITIES as p (p)}
				<option value={p}>{priorityLabel(p)}</option>
			{/each}
		</select>
	</label>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</div>

<style>
	.priority {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
	}
	label {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--font-size-sm);
	}
	.error {
		flex-basis: 100%;
		margin: 0;
		color: var(--color-danger);
	}
</style>

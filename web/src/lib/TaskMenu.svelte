<script lang="ts">
	// The header's Task ▾ menu: Move to project… (its items become the
	// projects the task can move to), Relate a task… (the header's
	// relation picker), Close as done, Close as won't do and Delete (red).
	// Each shows only where it applies (commands.ts rowCommands,
	// moveTargets); a command that asks first shows its question under the
	// header before it is sent.
	import MenuButton, { type MenuItem } from './MenuButton.svelte';
	import { MOVE_SLOT, type RowCommandSpec } from './commands';

	interface Props {
		/** The projects the task can move to; none: no Move. */
		projects: string[];
		/** The closes and the delete that apply (TASK_MENU_COMMANDS among the row's). */
		commands: RowCommandSpec[];
		/** Opens the header's relation picker; without it no Relate. */
		onrelate?: () => void;
		/** The menu's slots still on their way: their items wait. */
		busy?: ReadonlySet<string>;
		onmove: (project: string) => void;
		onsend: (spec: RowCommandSpec) => void;
	}

	let { projects, commands, onrelate, busy = new Set(), onmove, onsend }: Props = $props();

	const DANGER = new Set<RowCommandSpec['command']>(['deleteTask']);

	let moving = $state(false);
	let confirming = $state<RowCommandSpec | undefined>();

	function send(spec: RowCommandSpec) {
		if (spec.confirm) {
			confirming = spec;
		} else {
			onsend(spec);
		}
	}

	function confirm() {
		const spec = confirming;
		confirming = undefined;
		if (spec) {
			onsend(spec);
		}
	}

	const items = $derived.by((): MenuItem[] => {
		if (moving) {
			return [
				{ id: 'back', label: '◂ Back', keepOpen: true, onselect: () => (moving = false) },
				...projects.map((p) => ({ id: `move:${p}`, label: p, hint: `Move the task to ${p}`, onselect: () => onmove(p) }))
			];
		}
		const out: MenuItem[] = [];
		if (projects.length > 0) {
			out.push({
				id: 'move',
				label: 'Move to project…',
				hint: 'Move the task to another project',
				disabled: busy.has(MOVE_SLOT) ? 'A move is on its way.' : undefined,
				keepOpen: true,
				onselect: () => (moving = true)
			});
		}
		if (onrelate) {
			out.push({ id: 'relate', label: 'Relate a task…', hint: 'Relate another task to this one', onselect: onrelate });
		}
		for (const spec of commands) {
			out.push({
				id: spec.command,
				label: spec.label,
				hint: spec.hint,
				danger: DANGER.has(spec.command),
				disabled: busy.has(spec.command) ? 'On its way.' : undefined,
				onselect: () => send(spec)
			});
		}
		return out;
	});
</script>

{#if items.length > 0}
	<MenuButton label="Task ▾" menuLabel="Task" {items} onclose={() => (moving = false)} />
{/if}
{#if confirming}
	<div class="confirm" role="group" aria-label="Confirm">
		<span role="alert">{confirming.confirm}</span>
		<button type="button" class="primary" onclick={confirm}>{confirming.label}</button>
		<button type="button" onclick={() => (confirming = undefined)}>Keep as is</button>
	</div>
{/if}

<style>
	.confirm {
		flex-basis: 100%;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.confirm button {
		color: var(--color-fg);
	}
	.confirm button.primary {
		color: var(--color-on-accent);
	}
</style>

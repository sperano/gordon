<script lang="ts">
	// The commands no model answers, one click each: only those that apply
	// to the task as shown. A command hard to undo asks first. Each one's
	// result stays in the row until dismissed: sent, done, or why Gordon
	// refused it. The move select sends what the board's drag to its column
	// would: a start, or a close. The agent select changes the agent (the
	// model) the task's next runs take.
	import { AGENT_SLOT, notDoneText, UNKNOWN_OUTCOME_TEXT, type MoveSpec, type RowCommandSpec } from './commands';
	import type { Tracked } from './outbox.svelte';

	interface Props {
		commands: RowCommandSpec[];
		/** The board columns the task can be moved to. */
		moves?: MoveSpec[];
		/** The agents the task can be set to. */
		agents?: string[];
		/** The row's commands sent, oldest first, with what the transcript says of each. */
		sent: Tracked[];
		/** The commands still on their way: their buttons wait. */
		busy: ReadonlySet<string>;
		onsend: (spec: RowCommandSpec) => void;
		onretry: (key: string) => void;
		ondismiss: (key: string) => void;
		/** Sets the task's agent. */
		onagent?: (agent: string) => void;
	}

	let { commands, moves = [], agents = [], sent, busy, onsend, onretry, ondismiss, onagent }: Props = $props();

	let confirming = $state<RowCommandSpec | undefined>();

	function click(spec: RowCommandSpec) {
		if (spec.confirm) {
			confirming = spec;
		} else {
			onsend(spec);
		}
	}

	function move(e: Event & { currentTarget: HTMLSelectElement }) {
		const spec = moves.find((m) => m.to === e.currentTarget.value);
		// The select always shows its prompt: a move is a command, not a field.
		e.currentTarget.value = '';
		if (spec) {
			click(spec);
		}
	}

	function setAgent(e: Event & { currentTarget: HTMLSelectElement }) {
		const agent = e.currentTarget.value;
		// Like the move select, it always shows its prompt: the header shows the task's agent.
		e.currentTarget.value = '';
		if (agent) {
			onagent?.(agent);
		}
	}

	function confirm() {
		const spec = confirming;
		confirming = undefined;
		if (spec) {
			onsend(spec);
		}
	}
</script>

{#if commands.length > 0 || moves.length > 0 || agents.length > 0 || sent.length > 0}
	<section class="commands" aria-label="Commands">
		{#if commands.length > 0 || moves.length > 0 || agents.length > 0}
			<div class="row" role="group" aria-label="No-model commands">
				<span class="lead">Commands</span>
				{#if moves.length > 0}
					<select aria-label="Move to" title="Move the task to another board column" value="" onchange={move}>
						<option value="" disabled>Move to…</option>
						{#each moves as m (m.to)}
							<option value={m.to} title={m.hint} disabled={busy.has(m.command)}>{m.label}</option>
						{/each}
					</select>
				{/if}
				{#if agents.length > 0}
					<select
						aria-label="Change agent"
						title="Change the agent (the model) the task's next runs take"
						value=""
						disabled={busy.has(AGENT_SLOT)}
						onchange={setAgent}
					>
						<option value="" disabled>Change agent…</option>
						{#each agents as a (a)}
							<option value={a}>{a}</option>
						{/each}
					</select>
				{/if}
				{#each commands as spec (spec.command)}
					<button type="button" title={spec.hint} disabled={busy.has(spec.command)} onclick={() => click(spec)}>
						{spec.label}
					</button>
				{/each}
			</div>
		{/if}
		{#if confirming}
			<div class="confirm" role="group" aria-label="Confirm">
				<span role="alert">{confirming.confirm}</span>
				<button type="button" class="primary" onclick={confirm}>{confirming.label}</button>
				<button type="button" onclick={() => (confirming = undefined)}>Keep as is</button>
			</div>
		{/if}
		{#if sent.length > 0}
			<ul class="results" aria-label="Commands sent">
				{#each sent as item (item.key)}
					<li>
						<strong>{item.label}</strong>
						{#if item.state === 'sending'}
							<span class="chip info" role="status">sending…</span>
						{:else if item.state === 'failed'}
							<span class="chip danger" role="alert">not sent: {item.error}</span>
							<button type="button" onclick={() => onretry(item.key)}>Retry</button>
							<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
						{:else if item.outcome.state === 'waiting'}
							<span class="chip info" role="status">sent · waiting for Gordon to decide</span>
						{:else if item.outcome.state === 'recorded'}
							<span class="chip success" role="status">done</span>
							<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
						{:else if item.outcome.state === 'unknown'}
							<span class="chip" role="status">{UNKNOWN_OUTCOME_TEXT}</span>
							<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
						{:else}
							<span class="chip {item.outcome.state === 'refused' && item.outcome.unchanged ? '' : 'danger'}" role="alert"
								>{notDoneText(item.outcome)}</span
							>
							<button type="button" onclick={() => ondismiss(item.key)}>Dismiss</button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</section>
{/if}

<style>
	.commands {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.row,
	.confirm,
	.results li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.lead {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.row button,
	.row select,
	.results button {
		font-size: var(--font-size-sm);
	}
	.confirm {
		margin: 0;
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
	.results {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--font-size-sm);
	}
</style>

<script lang="ts">
	// The commands no model answers, one click each: only those that apply
	// to the task as shown. A command hard to undo asks first; Start sends
	// at once. Each one's result stays in the row until dismissed: sent,
	// done, or why Gordon refused it. Start, highlighted, sends what the
	// board's drag to running would. The agent select changes the agent (the
	// model) the task's next runs take, the cores and memory selects the
	// resources they request; the project select moves a misfiled task to
	// another routed project, once confirmed. A command that turns a
	// setting on (auto merge) shows pressed, and sends nothing, while the
	// setting is on.
	import {
		AGENT_SLOT,
		MOVE_SLOT,
		notDoneText,
		RESOURCES_SLOT,
		UNKNOWN_OUTCOME_TEXT,
		type ResourceChoice,
		type ResourceOptions,
		type RowCommandSpec
	} from './commands';
	import type { Tracked } from './outbox.svelte';
	import ResourceSelects from './ResourceSelects.svelte';

	interface Props {
		commands: RowCommandSpec[];
		/** The agents the task can be set to. */
		agents?: string[];
		/** The projects the task can be moved to. */
		projects?: string[];
		/** The cores and memory the task can be set to; none when it cannot change. */
		resources?: ResourceOptions;
		/** The row's commands sent, oldest first, with what the transcript says of each. */
		sent: Tracked[];
		/** The commands still on their way: their buttons wait. */
		busy: ReadonlySet<string>;
		onsend: (spec: RowCommandSpec) => void;
		onretry: (key: string) => void;
		ondismiss: (key: string) => void;
		/** Sets the task's agent. */
		onagent?: (agent: string) => void;
		/** Moves the task to a project. */
		onmove?: (project: string) => void;
		/** Sets the task's cores and memory. */
		onresources?: (choice: ResourceChoice) => void;
	}

	let {
		commands,
		agents = [],
		projects = [],
		resources,
		sent,
		busy,
		onsend,
		onretry,
		ondismiss,
		onagent,
		onmove,
		onresources
	}: Props = $props();

	const hasResources = $derived(!!resources && (resources.cores.length > 0 || resources.memory.length > 0));
	const offers = $derived(commands.length > 0 || agents.length > 0 || projects.length > 0 || hasResources);

	let confirming = $state<RowCommandSpec | undefined>();
	/** The project a move waits for its confirmation to. */
	let moving = $state<string | undefined>();

	function click(spec: RowCommandSpec) {
		if (spec.on) {
			return;
		}
		if (spec.confirm) {
			moving = undefined;
			confirming = spec;
		} else {
			onsend(spec);
		}
	}

	function setAgent(e: Event & { currentTarget: HTMLSelectElement }) {
		const agent = e.currentTarget.value;
		// The select always shows its prompt: the header shows the task's agent.
		e.currentTarget.value = '';
		if (agent) {
			onagent?.(agent);
		}
	}

	function pickProject(e: Event & { currentTarget: HTMLSelectElement }) {
		const project = e.currentTarget.value;
		// The select always shows its prompt: the header shows the task's project.
		e.currentTarget.value = '';
		if (project) {
			confirming = undefined;
			moving = project;
		}
	}

	function confirmMove() {
		const project = moving;
		moving = undefined;
		if (project) {
			onmove?.(project);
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

{#if offers || sent.length > 0}
	<section class="commands" aria-label="Commands">
		{#if offers}
			<div class="row" role="group" aria-label="No-model commands">
				<span class="lead">Commands</span>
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
				{#if resources && hasResources}
					<ResourceSelects
						cores={resources.cores}
						memory={resources.memory}
						current={resources.current}
						labels={resources.labels}
						live={resources.live}
						disabled={busy.has(RESOURCES_SLOT)}
						onchoose={(choice) => onresources?.(choice)}
					/>
				{/if}
				{#if projects.length > 0}
					<select
						aria-label="Move to project"
						title="Move the task to another project"
						value=""
						disabled={busy.has(MOVE_SLOT)}
						onchange={pickProject}
					>
						<option value="" disabled>Move to…</option>
						{#each projects as p (p)}
							<option value={p}>{p}</option>
						{/each}
					</select>
				{/if}
				{#each commands as spec (spec.command)}
					<button
						type="button"
						class:primary={spec.command === 'startTask'}
						class:on={spec.on}
						title={spec.hint}
						aria-pressed={spec.on}
						disabled={spec.on || busy.has(spec.command)}
						onclick={() => click(spec)}
					>
						{#if spec.on}<span aria-hidden="true">✓</span>{/if}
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
		{#if moving}
			<div class="confirm" role="group" aria-label="Confirm move">
				<span role="alert">Move this task to {moving}?</span>
				<button type="button" class="primary" onclick={confirmMove}>Move</button>
				<button type="button" onclick={() => (moving = undefined)}>Keep as is</button>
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
	.row button.on:disabled {
		opacity: 1;
		cursor: default;
		color: var(--color-success);
		background: var(--color-success-bg);
		border-color: var(--color-success);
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

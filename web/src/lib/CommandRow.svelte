<script lang="ts">
	// The commands no model answers, one click each: only those that apply
	// to the task as shown. A command hard to undo asks first; Dispatch sends
	// at once. Each one's result shows in the row for a while: sent, done,
	// or why Gordon refused it (a plan command's refusal in its own words:
	// planRefusalText). Plan (a saved idea's, before Dispatch) asks
	// for a plan, starting nothing. Dispatch, highlighted, sends what the
	// board's drag to running would. The agent select changes the agent (the
	// model) the task's next runs take, the mode select between do and an
	// ops target (the owner's alone), the cores and memory selects the
	// resources they request; the agent, cores and memory selects show the
	// task's own. The project select moves a misfiled task to
	// another routed project at once. A toggle (auto merge) shows
	// pressed while its setting is on, and a click then turns it off.
	// Results have no Dismiss: the page clears each on its own
	// (commandFadeMs).
	import { MODE_SLOT, type ModeChoice } from './taskmode';
	import {
		ACCOUNT_SLOT,
		AGENT_SLOT,
		type AccountOptions,
		MOVE_SLOT,
		notDoneText,
		RESOURCES_SLOT,
		UNKNOWN_OUTCOME_TEXT,
		type ResourceChoice,
		type ResourceOptions,
		type RowCommandSpec
	} from './commands';
	import type { Tracked } from './outbox.svelte';
	import { planRefusalText } from './plan';
	import { PLAN_SLOTS } from './stageactions';
	import ResourceSelects from './ResourceSelects.svelte';
	import AccountSelect from './AccountSelect.svelte';

	// How the agent select shows a task without an agent of its own.
	const DEFAULT_AGENT_LABEL = 'default agent';
	const FINISH_COMMANDS = new Set<RowCommandSpec['command']>([
		'completeTask',
		'closeTask',
		'cancelTask',
		'deleteTask'
	]);
	const DANGER_COMMANDS = new Set<RowCommandSpec['command']>(['closeTask', 'deleteTask']);

	interface Props {
		commands: RowCommandSpec[];
		/** The agents the task can be set to. */
		agents?: string[];
		/** The task's agent, null for the project's default: the agent select shows it. */
		agent?: string | null;
		/** The modes the task can be set to. */
		modes?: ModeChoice[];
		/** The projects the task can be moved to. */
		projects?: string[];
		/** The cores and memory the task can be set to; none when it cannot change. */
		resources?: ResourceOptions;
		/** The accounts the task can be set to; none when it cannot change. */
		accounts?: AccountOptions;
		/** The row's commands sent, oldest first, with what the transcript says of each. */
		sent: Tracked[];
		/** The commands still on their way: their buttons wait. */
		busy: ReadonlySet<string>;
		onsend: (spec: RowCommandSpec) => void;
		onretry: (key: string) => void;
		/** Sets the task's agent. */
		onagent?: (agent: string) => void;
		/** Sets the task's mode. */
		onmode?: (choice: ModeChoice) => void;
		/** Moves the task to a project. */
		onmove?: (project: string) => void;
		/** Sets the task's cores and memory. */
		onresources?: (choice: ResourceChoice) => void;
		/** Sets the task's account choice ('' for none). */
		onaccount?: (account: string) => void;
	}

	let {
		commands,
		agents = [],
		agent = null,
		modes = [],
		projects = [],
		resources,
		accounts,
		sent,
		busy,
		onsend,
		onretry,
		onagent,
		onmode,
		onmove,
		onresources,
		onaccount
	}: Props = $props();

	const hasAccounts = $derived(!!accounts && accounts.choices.length > 0);
	const hasResources = $derived(!!resources && (resources.cores.length > 0 || resources.memory.length > 0));
	const offers = $derived(
		commands.length > 0 || agents.length > 0 || modes.length > 0 || projects.length > 0 || hasResources || hasAccounts
	);
	const actions = $derived(commands.filter((command) => !FINISH_COMMANDS.has(command.command)));
	const finishes = $derived(commands.filter((command) => FINISH_COMMANDS.has(command.command)));

	let confirming = $state<RowCommandSpec | undefined>();

	function click(spec: RowCommandSpec) {
		if (spec.confirm) {
			confirming = spec;
		} else {
			onsend(spec);
		}
	}

	function setAgent(e: Event & { currentTarget: HTMLSelectElement }) {
		const agent = e.currentTarget.value;
		// The select always shows the task's agent until the change lands.
		e.currentTarget.value = '';
		if (agent) {
			onagent?.(agent);
		}
	}

	function pickMode(e: Event & { currentTarget: HTMLSelectElement }) {
		const choice = modes.find((m) => m.value === e.currentTarget.value);
		// The select always shows its prompt: the header shows the task's mode.
		e.currentTarget.value = '';
		if (choice) {
			onmode?.(choice);
		}
	}

	function pickProject(e: Event & { currentTarget: HTMLSelectElement }) {
		const project = e.currentTarget.value;
		// The select always shows its prompt: the header shows the task's project.
		e.currentTarget.value = '';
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

	function commandButton(spec: RowCommandSpec) {
		return {
			primary: spec.command === 'startTask',
			on: !!spec.on,
			danger: DANGER_COMMANDS.has(spec.command)
		};
	}
</script>

{#if offers || sent.length > 0}
	<section class="commands" aria-label="Commands">
		{#if offers}
			<div class="command-grid" role="group" aria-label="No-model commands">
				{#if agents.length > 0 || modes.length > 0 || hasResources || hasAccounts}
					<div class="command-group" role="group" aria-label="Run setup">
						<strong class="group-title">Run setup</strong>
						<div class="controls">
							{#if agents.length > 0}
								<label class="field">
									<span>Agent</span>
									<select
										aria-label="Change agent"
										title="Change the agent (the model) the task's next runs take"
										value=""
										disabled={busy.has(AGENT_SLOT)}
										onchange={setAgent}
									>
										<option value="" disabled>{agent ?? DEFAULT_AGENT_LABEL}</option>
										{#each agents as a (a)}<option value={a}>{a}</option>{/each}
									</select>
								</label>
							{/if}
							{#if modes.length > 0}
								<label class="field">
									<span>Mode</span>
									<select
										aria-label="Change mode"
										title="Change the task's mode: do, or ops with the target its run may change"
										value=""
										disabled={busy.has(MODE_SLOT)}
										onchange={pickMode}
									>
										<option value="" disabled>Change mode…</option>
										{#each modes as m (m.value)}<option value={m.value}>{m.label}</option>{/each}
									</select>
								</label>
							{/if}
							{#if resources && hasResources}
								<ResourceSelects
									cores={resources.cores}
									memory={resources.memory}
									current={resources.current}
									live={resources.live}
									disabled={busy.has(RESOURCES_SLOT)}
									onchoose={(choice) => onresources?.(choice)}
								/>
							{/if}
							{#if accounts && hasAccounts}
								<label class="field">
									<span>Account</span>
									<AccountSelect
										choices={accounts.choices}
										current={accounts.current}
										live={accounts.live}
										disabled={busy.has(ACCOUNT_SLOT)}
										onchoose={(account) => onaccount?.(account)}
									/>
								</label>
							{/if}
						</div>
					</div>
				{/if}
				{#if projects.length > 0 || actions.length > 0}
					<div class="command-group" role="group" aria-label="Actions">
						<strong class="group-title">Actions</strong>
						<div class="controls">
							{#if projects.length > 0}
								<label class="field">
									<span>Project</span>
									<select
										aria-label="Move to project"
										title="Move the task to another project"
										value=""
										disabled={busy.has(MOVE_SLOT)}
										onchange={pickProject}
									>
										<option value="" disabled>Move to…</option>
										{#each projects as p (p)}<option value={p}>{p}</option>{/each}
									</select>
								</label>
							{/if}
							{#each actions as spec (spec.command)}
								{@const classes = commandButton(spec)}
								<button
									type="button"
									class:primary={classes.primary}
									class:on={classes.on}
									title={spec.hint}
									aria-pressed={spec.on}
									disabled={busy.has(spec.command)}
									onclick={() => click(spec)}
								>
									{#if spec.on}<span aria-hidden="true">✓</span>{' '}{/if}{spec.label}
								</button>
							{/each}
						</div>
					</div>
				{/if}
				{#if finishes.length > 0}
					<div class="command-group" role="group" aria-label="Finish or stop">
						<strong class="group-title">Finish or stop</strong>
						<div class="controls">
							{#each finishes as spec (spec.command)}
								{@const classes = commandButton(spec)}
								<button
									type="button"
									class:danger={classes.danger}
									title={spec.hint}
									disabled={busy.has(spec.command)}
									onclick={() => click(spec)}
								>{spec.label}</button
								>
							{/each}
						</div>
					</div>
				{/if}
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
						{:else if item.outcome.state === 'waiting'}
							<span class="chip info" role="status">sent · waiting for Gordon to decide</span>
						{:else if item.outcome.state === 'recorded'}
							<span class="chip success" role="status">done</span>
						{:else if item.outcome.state === 'unknown'}
							<span class="chip" role="status">{UNKNOWN_OUTCOME_TEXT}</span>
						{:else}
							<span class="chip {item.outcome.state === 'refused' && item.outcome.unchanged ? '' : 'danger'}" role="alert"
								>{PLAN_SLOTS.includes(item.slot) ? planRefusalText(item.outcome) : notDoneText(item.outcome)}</span
							>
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
	.confirm,
	.results li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.command-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
		gap: var(--space-3);
	}
	.command-group {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface-sunken);
	}
	.group-title {
		font-size: var(--font-size-sm);
	}
	.controls {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: var(--space-2);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.controls button,
	.controls select,
	.results button {
		font-size: var(--font-size-sm);
	}
	.controls button.on {
		color: var(--color-success);
		background: var(--color-success-bg);
		border-color: var(--color-success);
	}
	.controls button.danger {
		color: var(--color-danger);
		background: var(--color-danger-bg);
		border-color: var(--color-danger);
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

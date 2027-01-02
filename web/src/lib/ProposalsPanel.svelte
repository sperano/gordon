<script lang="ts">
	// The subtasks an agent created on its task: a row per proposal with
	// its state or outcome, Approve subtask (Approve task, for a task an
	// ask filed) and Reject on each one still waiting for the owner's go
	// and on them all, Approve all and start (one go that also starts the
	// parent's chain), and the wake the agent waits for. Approve all and
	// start is offered only when it starts something, a subtask waiting
	// (an approved task an ask filed stays in its backlog), and not while
	// the task's own plan waits for its decision: the stage stepper's Approve
	// is then the page's one start.
	// A waiting proposal the owner just decided (decided) offers no button,
	// and "all" decides only the proposals still offering one. Past the
	// most one decision names, Approve and Reject decide the first ones
	// shown in a batch and Approve all and start, which must name them all,
	// is not offered. An archived
	// task's proposals are decided too: their subtasks are live tasks.
	// Each row names its cores and memory; with onresources, a proposal
	// waiting for the go whose task exists offers their selects instead.
	// So does its agent, named once its task has one: with onagent and
	// agents to choose, that proposal offers the agent select.
	import ResourceSelects from './ResourceSelects.svelte';
	import { modeLabel } from './inbox';
	import type { ResourceChoice } from './commands';
	import { coresLabel, memoryLabel } from './resources';
	import { threadHref, type CoreChoice, type MemoryChoice } from './thread';
	import {
		MAX_PROPOSALS_PER_DECISION,
		awaitsGo,
		proposalStatus,
		rejectable,
		resourcesEditable,
		waiting,
		wakeText,
		type AgentSubtasks,
		type Decision
	} from './subtasks';

	interface Props {
		subtasks: AgentSubtasks;
		/** Sends the owner's decision on proposals: ids the panel shows, never
		 * an empty list, so a proposal made since the page read is not decided
		 * unseen. */
		ondecide: (decision: Decision, proposals: string[]) => void;
		/** A decision is under way: the buttons wait. */
		busy?: boolean;
		/** The parent's chain can start: Approve all and start is offered (not on a closed or archived task,
		 * whose start Gordon refuses). */
		startable?: boolean;
		/** The task's own plan revision waits for the owner's decision: no start is offered here. */
		planPending?: boolean;
		/** Proposals the owner just decided: their buttons are gone. */
		decided?: ReadonlySet<string>;
		/** The configured choices the rows' resources read by and are changed to. */
		coreChoices?: CoreChoice[];
		memoryChoices?: MemoryChoice[];
		/** Sets a proposal's task's cores and memory; without it they are only shown. */
		onresources?: (task: string, choice: ResourceChoice) => void;
		/** The agents a proposal's task may be set to. */
		agents?: string[];
		/** Sets a proposal's task's agent; without it the agent is only shown. */
		onagent?: (task: string, agent: string) => void;
		/** A resources or agent change is under way: the selects wait. */
		resourcesBusy?: boolean;
	}

	let {
		subtasks,
		ondecide,
		busy = false,
		startable = true,
		planPending = false,
		decided = new Set<string>(),
		coreChoices = [],
		memoryChoices = [],
		onresources,
		agents = [],
		onagent,
		resourcesBusy = false
	}: Props = $props();

	/** Sends the agent picked on the task's select; the select keeps showing the task's own until the page reads it changed. */
	function pickAgent(task: string, e: Event & { currentTarget: HTMLSelectElement }) {
		const agent = e.currentTarget.value;
		e.currentTarget.value = '';
		if (agent) {
			onagent?.(task, agent);
		}
	}

	/** The proposals still waiting for a decision the owner has not given. */
	const open = $derived(waiting(subtasks).filter((p) => !decided.has(p.id)));
	/** The ids of the proposals waiting that the panel shows: what "all" decides. */
	const shown = $derived(open.map((p) => p.id));
	/** Whether the proposals waiting are more than one decision names. */
	const batched = $derived(shown.length > MAX_PROPOSALS_PER_DECISION);
	/** The ids the bulk Approve and Reject decide: all of shown, or its first batch. */
	const batch = $derived(shown.slice(0, MAX_PROPOSALS_PER_DECISION));
	/** What the bulk Approve and Reject say they decide. */
	const batchLabel = $derived(batched ? `next ${batch.length} of ${open.length}` : `all ${open.length}`);
	const wake = $derived(wakeText(subtasks));
	const titles = $derived(new Map(subtasks.proposals.map((p) => [p.id, p.title])));
	/** Whether an ask filed a standalone task from the task. */
	const anyStandalone = $derived(subtasks.proposals.some((p) => p.standalone));
	/** Whether a subtask (no task an ask filed) waits: only its approval starts anything. */
	const subtaskWaits = $derived(open.some((p) => !p.standalone));
	/** Approve all and start is offered: it starts a waiting subtask, and no plan of the task waits. */
	const startOffered = $derived(startable && !planPending && subtaskWaits && !batched);
	/** What the agent select shows for a task without an agent of its own. */
	const DEFAULT_AGENT_LABEL = 'default agent';
</script>

<section class="surface" aria-labelledby="proposals-heading">
	<div class="heading">
		<h3 id="proposals-heading">Agent subtasks</h3>
		<span class="chip count">{open.length} awaiting approval</span>
	</div>
	{#if wake}
		<p class="wake" role="status">{wake}</p>
	{/if}
	<ul class="proposals">
		{#each subtasks.proposals as p (p.id)}
			<li class="proposal" data-state={p.state}>
				<div class="description">
					<span class="title">
						{#if p.task}
							<a href={threadHref(p.task)}>{p.title}</a>
						{:else}
							{p.title}
						{/if}
					</span>
					<div class="meta">{p.standalone ? 'task · ' : ''}{modeLabel(p.mode)} · <span class="chip" class:warning={awaitsGo(p)}>{proposalStatus(p)}</span></div>
					{#if p.blockedBy.length > 0}
						<div class="meta dependency">after {p.blockedBy.map((b) => `“${titles.get(b) ?? b}”`).join(', ')}</div>
					{/if}
					{#if onagent && p.task && resourcesEditable(p) && agents.some((a) => a !== p.agent)}
						{@const task = p.task}
						<label class="field agent-field">
							<span>Agent</span>
							<select
								aria-label="Change agent"
								title="Change the agent (the model) the subtask's runs take"
								value=""
								disabled={resourcesBusy}
								onchange={(e) => pickAgent(task, e)}
							>
								<option value="" disabled>{p.agent ?? DEFAULT_AGENT_LABEL}</option>
								{#each agents.filter((a) => a !== p.agent) as a (a)}<option value={a}>{a}</option>{/each}
							</select>
						</label>
					{:else if p.agent}
						<div class="meta agent">agent {p.agent}</div>
					{/if}
				</div>
				{#if onresources && p.task && resourcesEditable(p) && (coreChoices.length > 0 || memoryChoices.length > 0)}
					{@const task = p.task}
					<div class="resource-fields">
						<ResourceSelects
							cores={coreChoices}
							memory={memoryChoices}
							current={{ cores: p.cores ?? '', memory: p.memory ?? '' }}
							live={false}
							disabled={resourcesBusy}
							onchoose={(choice) => onresources(task, choice)}
						/>
					</div>
				{:else}
					<div class="resource-fields resources">
						<span><span class="meta">Cores</span><span>{coresLabel(coreChoices, p.cores)}</span></span>
						<span><span class="meta">Memory</span><span>{memoryLabel(memoryChoices, p.memory)}</span></span>
					</div>
				{/if}
				<div class="actions">
					{#if awaitsGo(p) && !decided.has(p.id)}
						<button type="button" disabled={busy} onclick={() => ondecide('approve', [p.id])}>
							{p.standalone ? 'Approve task' : 'Approve subtask'}
						</button>
						<button type="button" disabled={busy} onclick={() => ondecide('reject', [p.id])}>Reject</button>
					{:else if rejectable(p)}
						<button type="button" disabled={busy} onclick={() => ondecide('reject', [p.id])}>Reject</button>
					{/if}
				</div>
			</li>
		{/each}
	</ul>
	{#if startOffered || open.length > 1}
		<p class="actions all">
			{#if startOffered}
				<button class="primary" type="button" disabled={busy} onclick={() => ondecide('start', shown)}>Approve all and start</button>
			{/if}
			{#if open.length > 1}
				<button type="button" disabled={busy} onclick={() => ondecide('approve', batch)}>Approve {batchLabel}</button>
				<button type="button" disabled={busy} onclick={() => ondecide('reject', batch)}>Reject {batchLabel}</button>
			{/if}
		</p>
		{#if batched && startable && !planPending && subtaskWaits}
			<p class="hint batched">
				One decision names at most {MAX_PROPOSALS_PER_DECISION} proposals, so they are decided in batches; Approve all
				and start comes back once {MAX_PROPOSALS_PER_DECISION} or fewer wait.
			</p>
		{/if}
	{/if}
	<p class="hint">
		{#if planPending}
			This task's plan waits for your decision above: only the stage stepper's Approve approves it. The buttons here
			decide these proposals, never the plan.
		{/if}
		A do subtask the agent creates waits for your go; approved, the scheduler starts it in its turn. Approve all and
		start also starts the parent's chain, so they run in their blocked-by order. A rejected one never starts.
		{#if anyStandalone}
			A task a chat message filed from this task waits for your go too; approved, it stays in its project's backlog until
			you start it, so its go starts nothing. A rejected one is closed as won't do.
		{/if}
	</p>
</section>

<style>
	.surface {
		container-type: inline-size;
		padding: var(--space-4);
	}
	.heading {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin-bottom: var(--space-4);
	}
	h3 { margin: 0; }
	.count { font-size: var(--font-size-xs); }
	.proposals {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.proposal {
		display: grid;
		grid-template-columns: minmax(0, 1fr) calc(2 * var(--proposal-resource-column) + var(--space-3)) var(--proposal-actions-column);
		align-items: center;
		gap: var(--space-4);
		padding: var(--space-4) 0;
		border-top: 1px solid var(--color-border);
	}
	.description, .resource-fields { min-width: 0; }
	.description { overflow-wrap: anywhere; }
	.title { font-weight: 600; }
	.title a { text-decoration: none; }
	.title a:hover { text-decoration: underline; }
	.meta, .hint {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.description .meta { margin-top: var(--space-2); }
	.meta .chip { font-size: inherit; }
	.dependency { line-height: var(--line-height); }
	.resource-fields {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-3);
	}
	.resource-fields :global(.field), .resources > span {
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.resource-fields :global(select) {
		width: 100%;
		min-width: 0;
		box-sizing: border-box;
	}
	.resources { font-size: var(--font-size-sm); overflow-wrap: anywhere; }
	.agent-field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin-top: var(--space-2);
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.agent-field select {
		font-size: var(--font-size-sm);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.actions button { font-size: var(--font-size-sm); }
	.actions.all {
		justify-content: flex-start;
		border-top: 1px solid var(--color-border);
		padding-top: var(--space-4);
		margin: 0;
	}
	.wake {
		margin: 0 0 var(--space-2);
		color: var(--color-info);
		overflow-wrap: anywhere;
	}
	.hint { margin: var(--space-3) 0 0; }
	@container (max-width: 48rem) {
		.proposal { grid-template-columns: minmax(0, 1fr); gap: var(--space-3); }
		.actions { justify-content: flex-start; }
		.actions.all button { flex: 1 1 auto; }
	}
</style>

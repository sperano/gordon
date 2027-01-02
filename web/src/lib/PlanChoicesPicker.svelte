<script lang="ts">
	// A one-task plan's execution choices, each a select the owner picks
	// from before approving: the agents and the picked agent's efforts the
	// project configures, and the cores and memory choices. Each select
	// shows what the plan takes with the picks applied (pickedChoices):
	// no cores or memory choice shows the configured default's, and an
	// agent or effort none is configured for (or no longer offered) has an
	// option of its own, read as its resolved label (resolveChoices). Picking sends
	// nothing: the picks go with the approval (approvalChoices). Without
	// the project's options a choice reads as text, as before the picks.
	import type { NewTaskProject } from './newtask';
	import { effortsOf } from './newtask';
	import { resolveChoices, type PlanChoices } from './plan';
	import { pickAgent, pickedAgent, pickedChoices } from './planpicks';
	import { coresValue, defaultChoice } from './resources';
	import type { CoreChoice, MemoryChoice } from './thread';

	interface Props {
		/** The choices the plan takes without picks: the revision's, else the task's own (null: the configured default). */
		choices: PlanChoices;
		picks: PlanChoices;
		project?: NewTaskProject;
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		disabled: boolean;
		onpick: (picks: PlanChoices) => void;
	}

	let { choices, picks, project, coreChoices, memoryChoices, disabled, onpick }: Props = $props();

	interface Option {
		value: string;
		label: string;
	}

	const picked = $derived(pickedChoices(choices, picks));
	const agent = $derived(pickedAgent(choices, picks, project));
	const resolved = $derived(resolveChoices({ ...picked, agent: agent || null }, project, coreChoices, memoryChoices));
	const agentOptions = $derived((project?.agents ?? []).map((a) => ({ value: a.name, label: a.name })));
	const effortOptions = $derived(
		effortsOf(project, agent)
			.filter((e) => e !== '')
			.map((e) => ({ value: e, label: e }))
	);
	const coreOptions = $derived(coreChoices.map((c) => ({ value: c.name, label: coresValue(c) })));
	const memoryOptions = $derived(memoryChoices.map((m) => ({ value: m.name, label: m.memory })));

	/** Whether value, the select's, needs an option of its own: the inherited default (''), or a name no longer offered. */
	function unlisted(options: Option[], value: string): boolean {
		return !options.some((o) => o.value === value);
	}

	function pick(field: keyof PlanChoices, value: string) {
		if (value === '') {
			return;
		}
		onpick(field === 'agent' ? pickAgent(choices, picks, project, value) : { ...picks, [field]: value });
	}
</script>

{#snippet choice(label: string, field: keyof PlanChoices, options: Option[], value: string, shown: string, title: string)}
	<div class="field">
		<span class="meta">{label}</span>
		{#if options.length > 0}
			<select
				aria-label={label}
				{title}
				{value}
				{disabled}
				onchange={(e) => pick(field, e.currentTarget.value)}
			>
				{#if unlisted(options, value)}<option {value} disabled>{shown}</option>{/if}
				{#each options as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
			</select>
		{:else}
			<span>{shown}</span>
		{/if}
	</div>
{/snippet}

{@render choice('Agent', 'agent', agentOptions, agent, resolved.agent, 'The agent (the model) the approved run takes')}
{@render choice('Effort', 'effort', effortOptions, picked.effort ?? '', resolved.effort, 'The effort the approved run takes')}
{@render choice('Cores', 'cores', coreOptions, picked.cores ?? defaultChoice(coreChoices)?.name ?? '', resolved.cores, 'The cores the approved run requests')}
{@render choice('Memory', 'memory', memoryOptions, picked.memory ?? defaultChoice(memoryChoices)?.name ?? '', resolved.memory, 'The memory limit of the approved run')}

<style>
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	select {
		font-size: var(--font-size-sm);
	}
</style>

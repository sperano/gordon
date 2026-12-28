<script lang="ts">
	// The global settings' default agents: implementation, chat and
	// planning, each a configured agent or none. A pick is saved at once
	// (onpick), with every other default agent as stored.
	import { globalAgentLabel, globalAgentNames, type AgentDefaults } from './agentdefaults';

	interface Props {
		defaults: AgentDefaults;
		/** Every configured agent, by name. */
		agents: string[];
		busy: boolean;
		/** Saves defaults; restore puts the select back when it fails. */
		onpick: (defaults: AgentDefaults, restore: () => void) => void;
	}

	let { defaults, agents, busy, onpick }: Props = $props();

	const uid = $props.id();

	/** The selects, in the page's order, with what their none means. */
	const FIELDS: { key: keyof AgentDefaults; label: string; none: string }[] = [
		{ key: 'implementation', label: 'Global implementation agent', none: "The configuration's default" },
		{ key: 'chat', label: 'Global chat agent', none: "Each project's ask Session" },
		{ key: 'plan', label: 'Global planning agent', none: "Each project's ask Session" }
	];

	function pick(key: keyof AgentDefaults, e: Event & { currentTarget: HTMLSelectElement }) {
		const select = e.currentTarget;
		const stored = defaults[key];
		onpick({ ...defaults, [key]: select.value === '' ? null : select.value }, () => (select.value = stored ?? ''));
	}
</script>

<h3 id={`${uid}-title`}>Default agents</h3>
{#each FIELDS as f (f.key)}
	<label for={`${uid}-${f.key}`}>{f.label}</label>
	<select
		id={`${uid}-${f.key}`}
		value={defaults[f.key] ?? ''}
		disabled={busy}
		aria-describedby={`${uid}-hint`}
		onchange={(e) => pick(f.key, e)}
	>
		<option value="">{f.none}</option>
		{#each globalAgentNames(defaults[f.key], agents) as name (name)}
			<option value={name}>{globalAgentLabel(name, agents)}</option>
		{/each}
	</select>
{/each}
<p class="muted" id={`${uid}-hint`}>
	The implementation agent is what a new task takes in a project without settings, and what a new project's settings
	start with: an existing project keeps its own. The chat agent answers a task's asks and the project chat, the planning
	agent Plan Now and ask-first, in every project whose own follows this one and one of whose Sessions runs it; elsewhere
	the project's ask Session answers.
</p>

<style>
	h3 {
		margin: 0;
		font-size: var(--font-size-md);
	}
	label {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
	}
	.muted {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

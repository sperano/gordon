<script lang="ts">
	// The global settings' default agents: implementation, chat and
	// planning, each a configured agent or none, each with its own help
	// line. A pick is saved at once (onpick), with every other default
	// agent as stored.
	import { globalAgentLabel, globalAgentNames, type AgentDefaults } from './agentdefaults';

	interface Props {
		defaults: AgentDefaults;
		/** Every configured agent, by name. */
		agents: string[];
		/** The routing configuration's default agent, what an
		 * implementation of none falls back to. */
		defaultVariant: string;
		busy: boolean;
		/** Saves defaults; restore puts the select back when it fails. */
		onpick: (defaults: AgentDefaults, restore: () => void) => void;
	}

	let { defaults, agents, defaultVariant, busy, onpick }: Props = $props();

	const uid = $props.id();

	/** What a chat or planning agent of none answers with. */
	const ASK_SESSION_NONE = "None: each project's ask Session";

	/** Where a chat or planning default reaches, and what answers elsewhere. */
	const SESSION_REACH =
		'in every project whose own setting follows this one and that has a Session running this agent; ' +
		"elsewhere the project's ask Session answers.";

	/** The selects, in the page's order: their label, what none means and
	 * their help line. */
	const fields = $derived<{ key: keyof AgentDefaults; label: string; none: string; help: string }[]>([
		{
			key: 'implementation',
			label: 'Global implementation agent',
			none: `Configuration default (${defaultVariant})`,
			help:
				"The agent a new task takes in a project without settings, and the one a new project's settings start " +
				"with. A project with settings keeps its own default agent. None: the project's auto-assign agent, " +
				`else ${defaultVariant}.`
		},
		{
			key: 'chat',
			label: 'Global chat agent',
			none: ASK_SESSION_NONE,
			help: `Answers a task's asks and the project chat, ${SESSION_REACH}`
		},
		{
			key: 'plan',
			label: 'Global planning agent',
			none: ASK_SESSION_NONE,
			help: `Answers Plan and ask-first, ${SESSION_REACH}`
		}
	]);

	function pick(key: keyof AgentDefaults, e: Event & { currentTarget: HTMLSelectElement }) {
		const select = e.currentTarget;
		const stored = defaults[key];
		onpick({ ...defaults, [key]: select.value === '' ? null : select.value }, () => (select.value = stored ?? ''));
	}
</script>

<h3 id={`${uid}-title`}>Default agents</h3>
{#each fields as f (f.key)}
	<label for={`${uid}-${f.key}`}>{f.label}</label>
	<select
		id={`${uid}-${f.key}`}
		value={defaults[f.key] ?? ''}
		disabled={busy}
		aria-describedby={`${uid}-${f.key}-hint`}
		onchange={(e) => pick(f.key, e)}
	>
		<option value="">{f.none}</option>
		{#each globalAgentNames(defaults[f.key], agents) as name (name)}
			<option value={name}>{globalAgentLabel(name, agents)}</option>
		{/each}
	</select>
	<p class="muted" id={`${uid}-${f.key}-hint`}>{f.help}</p>
{/each}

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

<script lang="ts">
	// The command row's cores and memory selects: each lists the choices
	// the task is not set to, none among them (its labels' choice or their
	// conflict, else
	// "default" with the configured default's value),
	// and sends the task's whole choice with the picked one changed. Each
	// select shows its prompt: the header shows the task's choices. A
	// change applies from the task's next run, which the row says while
	// one is live.
	import type { ResourceChoice } from './commands';
	import { coresValue, unsetCoresLabel, unsetMemoryLabel } from './resources';
	import type { CoreChoice, LabelChoices, MemoryChoice } from './thread';

	interface Props {
		cores: CoreChoice[];
		memory: MemoryChoice[];
		/** The task's choices, '' for none. */
		current: ResourceChoice;
		/** The choices the task's labels select: what none reads as when they select one. */
		labels?: LabelChoices | null;
		/** Whether a run of the task is live: it keeps what it started with. */
		live: boolean;
		/** While a change is on its way: the selects wait. */
		disabled: boolean;
		onchoose: (choice: ResourceChoice) => void;
	}

	let { cores, memory, current, labels, live, disabled, onchoose }: Props = $props();

	const coreOptions = $derived(
		[{ value: '', label: unsetCoresLabel(cores, labels) }, ...cores.map((c) => ({ value: c.name, label: `${c.name} (${coresValue(c)})` }))].filter(
			(o) => o.value !== current.cores
		)
	);
	const memoryOptions = $derived(
		[{ value: '', label: unsetMemoryLabel(memory, labels) }, ...memory.map((m) => ({ value: m.name, label: `${m.name} (${m.memory})` }))].filter(
			(o) => o.value !== current.memory
		)
	);

	// An option's value is its index, so any choice name (none: '') fits;
	// the prompt's is ''.
	function pick(field: keyof ResourceChoice, options: { value: string }[], e: Event & { currentTarget: HTMLSelectElement }) {
		const picked = options[Number(e.currentTarget.value)];
		e.currentTarget.value = '';
		if (picked) {
			onchoose({ ...current, [field]: picked.value });
		}
	}
</script>

{#if cores.length > 0}
	<select
		aria-label="Change cores"
		title="Change the cores the task's next runs request"
		value=""
		{disabled}
		onchange={(e) => pick('cores', coreOptions, e)}
	>
		<option value="" disabled>Cores…</option>
		{#each coreOptions as o, i (o.value)}
			<option value={String(i)}>{o.label}</option>
		{/each}
	</select>
{/if}
{#if memory.length > 0}
	<select
		aria-label="Change memory"
		title="Change the memory limit of the task's next runs"
		value=""
		{disabled}
		onchange={(e) => pick('memory', memoryOptions, e)}
	>
		<option value="" disabled>Memory…</option>
		{#each memoryOptions as o, i (o.value)}
			<option value={String(i)}>{o.label}</option>
		{/each}
	</select>
{/if}
{#if live && (cores.length > 0 || memory.length > 0)}
	<span class="note" role="note">Cores and memory apply from the next run: the live one keeps its own.</span>
{/if}

<style>
	select {
		font-size: var(--font-size-sm);
	}
	.note {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

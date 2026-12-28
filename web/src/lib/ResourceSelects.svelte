<script lang="ts">
	// The command row's cores and memory selects: each lists the choices
	// the task is not set to by their values ("8 cores", "16Gi"), none
	// among them (read as the configured default's value, which has no
	// option of its own), and
	// sends the task's whole choice with the picked one changed. Each
	// select shows the task's own choice (the default's value without one). A
	// change applies from the task's next run, which the row says while
	// one is live.
	import type { ResourceChoice } from './commands';
	import { asChoice, choiceOptions, coresLabel, coresValue, memoryLabel, noCoresLabel, noMemoryLabel } from './resources';
	import type { CoreChoice, MemoryChoice } from './thread';

	interface Props {
		cores: CoreChoice[];
		memory: MemoryChoice[];
		/** The task's choices, '' for none. */
		current: ResourceChoice;
		/** Whether a run of the task is live: it keeps what it started with. */
		live: boolean;
		/** While a change is on its way: the selects wait. */
		disabled: boolean;
		onchoose: (choice: ResourceChoice) => void;
	}

	let { cores, memory, current, live, disabled, onchoose }: Props = $props();

	const coreOptions = $derived(
		choiceOptions(cores, noCoresLabel(cores), coresValue).filter((o) => o.value !== asChoice(cores, current.cores))
	);
	const memoryOptions = $derived(
		choiceOptions(memory, noMemoryLabel(memory), (m) => m.memory).filter(
			(o) => o.value !== asChoice(memory, current.memory)
		)
	);

	// An option's value is its index, so any choice name (none: '') fits;
	// the task's own, shown, is ''.
	function pick(field: keyof ResourceChoice, options: { value: string }[], e: Event & { currentTarget: HTMLSelectElement }) {
		const picked = options[Number(e.currentTarget.value)];
		e.currentTarget.value = '';
		if (picked) {
			onchoose({ ...current, [field]: picked.value });
		}
	}
</script>

{#if cores.length > 0}
	<label class="field">
		<span>Cores</span>
		<select
			aria-label="Change cores"
			title="Change the cores the task's next runs request"
			value=""
			{disabled}
			onchange={(e) => pick('cores', coreOptions, e)}
		>
			<option value="" disabled>{coresLabel(cores, current.cores)}</option>
			{#each coreOptions as o, i (o.value)}
				<option value={String(i)}>{o.label}</option>
			{/each}
		</select>
	</label>
{/if}
{#if memory.length > 0}
	<label class="field">
		<span>Memory</span>
		<select
			aria-label="Change memory"
			title="Change the memory limit of the task's next runs"
			value=""
			{disabled}
			onchange={(e) => pick('memory', memoryOptions, e)}
		>
			<option value="" disabled>{memoryLabel(memory, current.memory)}</option>
			{#each memoryOptions as o, i (o.value)}
				<option value={String(i)}>{o.label}</option>
			{/each}
		</select>
	</label>
{/if}
{#if live && (cores.length > 0 || memory.length > 0)}
	<span class="note" role="note">Cores and memory apply from the next run: the live one keeps its own.</span>
{/if}

<style>
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	select {
		font-size: var(--font-size-sm);
	}
	.note {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

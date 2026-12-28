<script lang="ts">
	// The command row's account select: lists the accounts the task is
	// not set to by name, none among them (read as the runner's default
	// account's name, which has no option of its own), and shows the task's own choice. A change
	// applies from the task's next run, which the select says while one
	// is live.
	import type { AccountChoice } from './thread';
	import { accountChoiceLabel, asChoice, choiceOptions, noAccountLabel } from './resources';

	interface Props {
		choices: AccountChoice[];
		/** The task's choice, '' for none. */
		current: string;
		/** Whether a run of the task is live: it keeps what it started with. */
		live: boolean;
		/** While a change is on its way: the select waits. */
		disabled: boolean;
		onchoose: (account: string) => void;
	}

	let { choices, current, live, disabled, onchoose }: Props = $props();

	const options = $derived(
		choiceOptions(choices, noAccountLabel(choices), (c) => c.name).filter((o) => o.value !== asChoice(choices, current))
	);

	// An option's value is its index, so the empty name fits; the task's
	// own, shown, is ''.
	function pick(e: Event & { currentTarget: HTMLSelectElement }) {
		const picked = options[Number(e.currentTarget.value)];
		e.currentTarget.value = '';
		if (picked) {
			onchoose(picked.value);
		}
	}
</script>

{#if choices.length > 0}
	<select
		aria-label="Change account"
		title="Change the subscription account the task's next runs use"
		value=""
		{disabled}
		onchange={pick}
	>
		<option value="" disabled>{accountChoiceLabel(choices, current)}</option>
		{#each options as o, i (o.value)}
			<option value={String(i)}>{o.label}</option>
		{/each}
	</select>
	{#if live}
		<span class="note" role="note">The account applies from the next run: the live one keeps its own.</span>
	{/if}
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

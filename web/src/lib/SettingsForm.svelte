<script lang="ts">
	import { untrack } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import { age, modeLabel } from './inbox';
	import {
		agentEfforts,
		autoMergeLabel,
		changed,
		choiceLabel,
		choiceNames,
		coreOptions,
		globalDefaultLabel,
		memoryOptions,
		sameDraft,
		draftOf,
		draftProblems,
		isConflict,
		isRgbColor,
		isThemeColor,
		refusedField,
		settle,
		type Settings,
		type SettingsDraft,
		type SettingsField,
		type SettingsPage
	} from './settings';
	import { failure } from './newtask';
	import ProjectColor from './ProjectColor.svelte';
	import SessionAgentFields from './SessionAgentFields.svelte';

	interface Props {
		/** The page the settings were read with: the choices an edit takes. */
		page: SettingsPage;
		/** The settings as read: what the form edits. */
		settings: Settings;
		/** Replaces the settings, if they are still as read at readAt. */
		save: (draft: SettingsDraft, readAt: string) => Promise<Settings>;
		/** Reads the page again (after an edit made elsewhere). */
		onreload: () => void;
		now: () => number;
	}

	let { page, settings, save, onreload, now }: Props = $props();

	const uid = $props.id();
	// The form owns what it shows from here: saved settings replace them.
	let current = $state<Settings>(untrack(() => settings));
	let draft = $state<SettingsDraft>(untrack(() => draftOf(settings)));
	let errors = $state<Partial<Record<SettingsField, string>>>({});
	let error = $state<string | undefined>();
	let conflict = $state(false);
	let notice = $state<string | undefined>();
	/** A save is on its way: a change made meanwhile is saved after it. */
	let busy = $state(false);
	let queued = false;

	const efforts = $derived(agentEfforts(page, draft.defaultAgent));
	/** The agents on offer: the configured ones, and the stored one when
	 * the configuration no longer has it, so the form shows what is set. */
	const agents = $derived(
		page.agents.some((a) => a.name === draft.defaultAgent)
			? page.agents.map((a) => a.name)
			: [draft.defaultAgent, ...page.agents.map((a) => a.name)]
	);
	const cores = $derived(coreOptions(page.global));
	const memory = $derived(memoryOptions(page.global));
	const reviewers = $derived([...page.reviewers, ...draft.reviewers.filter((r) => !page.reviewers.includes(r))]);
	const askOff = $derived(page.askLane === null);
	/** A free pick: an RGB color the presets lack. */
	const customColor = $derived(isRgbColor(draft.color) && !page.colorPresets.includes(draft.color));
	/** The named theme color the project still has: kept as a choice, no
	 * longer offered once changed. */
	const themeColor = $derived(isThemeColor(current.color) ? current.color : undefined);

	function pickColor(e: Event & { currentTarget: HTMLInputElement }) {
		draft.color = e.currentTarget.value.toLowerCase();
	}

	function agentChanged() {
		draft = settle(draft, page);
	}

	/** Saves the draft when it differs from the saved settings: every
	 * committed change (a pick, a tick, the slots once left) calls it. */
	async function submit() {
		if (busy) {
			queued = true;
			return;
		}
		notice = undefined;
		error = undefined;
		conflict = false;
		errors = draftProblems(draft, page);
		if (Object.keys(errors).length > 0 || !changed(draft, current)) {
			return;
		}
		// The fields stay editable: a change made during the request is
		// kept, and saved against the settings this one returns.
		const sent = $state.snapshot(draft);
		busy = true;
		let saved = false;
		try {
			current = await save(sent, current.updatedAt);
			saved = true;
			if (sameDraft(draft, sent)) {
				draft = draftOf(current);
			}
			notice = `Saved ${page.project} settings.`;
		} catch (e) {
			const message = failure(e);
			const refused = refusedField(message);
			if (refused) {
				errors = { [refused.field]: refused.text };
			} else {
				conflict = isConflict(message);
				error = `Could not save the settings: ${message}`;
			}
		} finally {
			busy = false;
		}
		const again = queued;
		queued = false;
		if (saved && again) {
			await submit();
		}
	}

	/** The id of a field's error, for aria-describedby. */
	function errorId(field: SettingsField): string {
		return `${uid}-${field}-error`;
	}
</script>

<form
	class="settings"
	aria-label={`${page.project} settings`}
	novalidate
	onchange={() => void submit()}
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	<div class="row">
		<div class="field">
			<label for={`${uid}-agent`}>Implementation agent</label>
			<select
				id={`${uid}-agent`}
				bind:value={draft.defaultAgent}
				onchange={agentChanged}
				aria-invalid={errors.defaultAgent ? 'true' : undefined}
				aria-describedby={errors.defaultAgent ? errorId('defaultAgent') : undefined}
			>
				{#each agents as a (a)}
					<option value={a}>{a}</option>
				{/each}
			</select>
			{#if errors.defaultAgent}
				<p class="field-error" id={errorId('defaultAgent')} role="alert">{errors.defaultAgent}</p>
			{/if}
		</div>
		<div class="field">
			<label for={`${uid}-mode`}>Mode</label>
			<select
				id={`${uid}-mode`}
				bind:value={draft.defaultMode}
				aria-invalid={errors.defaultMode ? 'true' : undefined}
				aria-describedby={errors.defaultMode ? errorId('defaultMode') : askOff ? `${uid}-mode-hint` : undefined}
			>
				{#each page.modes as m (m)}
					<option value={m}>{modeLabel(m)}</option>
				{/each}
			</select>
			{#if errors.defaultMode}
				<p class="field-error" id={errorId('defaultMode')} role="alert">{errors.defaultMode}</p>
			{:else if askOff}
				<p class="muted" id={`${uid}-mode-hint`}>No chat lane here: with chat, a new task takes do.</p>
			{/if}
		</div>
		<div class="field slots">
			<label for={`${uid}-slots`}>Parallel slots</label>
			<input
				id={`${uid}-slots`}
				type="number"
				inputmode="numeric"
				min="0"
				max={page.maxConcurrencySlots}
				step="1"
				bind:value={draft.concurrencySlots}
				aria-invalid={errors.concurrencySlots ? 'true' : undefined}
				aria-describedby={errors.concurrencySlots ? errorId('concurrencySlots') : `${uid}-slots-hint`}
			/>
			{#if errors.concurrencySlots}
				<p class="field-error" id={errorId('concurrencySlots')} role="alert">{errors.concurrencySlots}</p>
			{:else}
				<p class="muted" id={`${uid}-slots-hint`}>
					0 is unbounded. Caps the subtasks a parent runs side by side, where the project's subtasks run in parallel; other limits still follow the dispatch configuration.
				</p>
			{/if}
		</div>
	</div>
	<SessionAgentFields
		sessions={page.sessions}
		global={page.global.agentDefaults}
		bind:chatAgent={draft.chatAgent}
		bind:planAgent={draft.planAgent}
		{errors}
	/>
	<fieldset class="field colors" aria-describedby={errors.color ? errorId('color') : undefined}>
		<legend>Project color</legend>
		<label class="option">
			<input type="radio" name={`${uid}-color`} value="" bind:group={draft.color} />
			None
		</label>
		{#if themeColor}
			<label class="option">
				<input type="radio" name={`${uid}-color`} value={themeColor} bind:group={draft.color} />
				<ProjectColor color={themeColor} />{themeColor}
			</label>
		{/if}
		{#each page.colorPresets as color (color)}
			<label class="option preset" title={color}>
				<input type="radio" name={`${uid}-color`} value={color} bind:group={draft.color} aria-label={color} />
				<ProjectColor {color} />
			</label>
		{/each}
		<label class="option" class:chosen={customColor}>
			<input type="color" value={isRgbColor(draft.color) ? draft.color : undefined} oninput={pickColor} />
			Custom{#if customColor}&nbsp;<code>{draft.color}</code>{/if}
		</label>
		{#if errors.color}
			<p class="field-error" id={errorId('color')} role="alert">{errors.color}</p>
		{/if}
	</fieldset>
	<fieldset
		class="field efforts"
		aria-describedby={errors.defaultEffort ? errorId('defaultEffort') : undefined}
	>
		<legend>Effort</legend>
		{#if efforts.length === 0}
			<p class="muted">{draft.defaultAgent} takes no effort setting.</p>
		{:else}
			<label class="option">
				<input type="radio" name={`${uid}-effort`} value="" bind:group={draft.defaultEffort} />
				The agent's own
			</label>
			{#each efforts as e (e)}
				<label class="option">
					<input type="radio" name={`${uid}-effort`} value={e} bind:group={draft.defaultEffort} />
					{e}
				</label>
			{/each}
		{/if}
		{#if errors.defaultEffort}
			<p class="field-error" id={errorId('defaultEffort')} role="alert">{errors.defaultEffort}</p>
		{/if}
	</fieldset>
	<fieldset class="field reviewers" aria-describedby={errors.reviewers ? errorId('reviewers') : `${uid}-reviewers-hint`}>
		<legend>Reviewers on every pull request</legend>
		{#each reviewers as r (r)}
			<label class="option">
				<input type="checkbox" value={r} bind:group={draft.reviewers} />
				{r}
			</label>
		{:else}
			<p class="muted">No reviewer is configured.</p>
		{/each}
		{#if errors.reviewers}
			<p class="field-error" id={errorId('reviewers')} role="alert">{errors.reviewers}</p>
		{:else}
			<p class="muted" id={`${uid}-reviewers-hint`}>
				Stored only for now: reviews still follow the routing configuration.
			</p>
		{/if}
	</fieldset>
	<div class="field">
		<label class="option">
			<input type="checkbox" bind:checked={draft.fixSuggestions} aria-describedby={`${uid}-fix-hint`} />
			Fix review suggestions
		</label>
		<p class="muted" id={`${uid}-fix-hint`}>
			A new task's flag: review bots' suggestions, not only their blocking findings, start follow-ups on its pull
			requests. An existing task keeps its own.
		</p>
	</div>
	<div class="field">
		<label for={`${uid}-auto-merge`}>Auto merge</label>
		<select id={`${uid}-auto-merge`} bind:value={draft.autoMerge} aria-describedby={`${uid}-auto-merge-hint`}>
			{#each [null, true, false] as value (String(value))}
				<option {value}>{autoMergeLabel(value, page.global.autoMerge)}</option>
			{/each}
		</select>
		<p class="muted" id={`${uid}-auto-merge-hint`}>
			Whether a new task takes auto merge when its creation does not say: from the new-task form, quick add or an
			agent alike. An existing task keeps its own.
		</p>
	</div>
	{#if cores.length > 0}
		<div class="field">
			<label for={`${uid}-cores`}>Default cores</label>
			<select
				id={`${uid}-cores`}
				bind:value={draft.defaultCores}
				aria-invalid={errors.defaultCores ? 'true' : undefined}
				aria-describedby={errors.defaultCores ? errorId('defaultCores') : `${uid}-resources-hint`}
			>
				<option value={null}>Global setting ({globalDefaultLabel(page.global.resourceDefaults.cores, cores)})</option>
				{#each choiceNames(draft.defaultCores, cores) as name (name)}
					<option value={name}>{choiceLabel(name, cores)}</option>
				{/each}
			</select>
			{#if errors.defaultCores}
				<p class="field-error" id={errorId('defaultCores')} role="alert">{errors.defaultCores}</p>
			{/if}
		</div>
	{/if}
	{#if memory.length > 0}
		<div class="field">
			<label for={`${uid}-memory`}>Default memory</label>
			<select
				id={`${uid}-memory`}
				bind:value={draft.defaultMemory}
				aria-invalid={errors.defaultMemory ? 'true' : undefined}
				aria-describedby={errors.defaultMemory ? errorId('defaultMemory') : `${uid}-resources-hint`}
			>
				<option value={null}>Global setting ({globalDefaultLabel(page.global.resourceDefaults.memory, memory)})</option>
				{#each choiceNames(draft.defaultMemory, memory) as name (name)}
					<option value={name}>{choiceLabel(name, memory)}</option>
				{/each}
			</select>
			{#if errors.defaultMemory}
				<p class="field-error" id={errorId('defaultMemory')} role="alert">{errors.defaultMemory}</p>
			{/if}
		</div>
	{/if}
	{#if cores.length > 0 || memory.length > 0}
		<p class="muted" id={`${uid}-resources-hint`}>
			What this project's tasks' runs take when the task chooses none. A live run keeps what it started with.
		</p>
	{/if}
	{#if error}
		<div class="error" role="alert">
			<p>{error}</p>
			{#if conflict}
				<button type="button" onclick={onreload}>Reload the settings</button>
			{:else}
				<button type="button" onclick={() => void submit()}>Retry the save</button>
			{/if}
		</div>
	{/if}
	<div class="actions">
		<p class="muted">
			{#if current.updatedBy}
				Last edited by {current.updatedBy},
				<time datetime={current.updatedAt} title={formatTime(current.updatedAt)}>{age(current.updatedAt, now())}</time>.
			{:else}
				Never edited: these are the defaults the worker seeded
				<time datetime={current.updatedAt} title={formatTime(current.updatedAt)}>{age(current.updatedAt, now())}</time>.
			{/if}
			Every change is saved as you make it, replacing every setting at once; if they were edited elsewhere since this
			page read them, the save is refused and nothing is written.
		</p>
		<p class="notice" role="status">{busy ? 'Saving…' : (notice ?? '')}</p>
	</div>
</form>

<style>
	.settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.slots {
		flex: 1;
		min-width: min(100%, 12rem);
	}
	.slots input {
		width: 6rem;
	}
	.field > label,
	legend {
		padding: 0;
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: none;
	}
	.efforts,
	.reviewers,
	.colors {
		flex-direction: row;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.efforts legend,
	.reviewers legend,
	.colors legend {
		float: left;
		width: 100%;
		margin-bottom: var(--space-1);
	}
	.efforts .muted,
	.reviewers .muted,
	.efforts .field-error,
	.reviewers .field-error,
	.colors .field-error {
		width: 100%;
	}
	.preset :global(.swatch) {
		width: 1.25rem;
		height: 1.25rem;
	}
	input[type='color'] {
		width: 2rem;
		height: 1.5rem;
		padding: 0;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		background: none;
	}
	.chosen input[type='color'] {
		outline: var(--focus-ring);
		outline-offset: 1px;
	}
	.field > label.option,
	.option {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-weight: 400;
	}
	[aria-invalid='true'] {
		border-color: var(--color-danger);
	}
	.muted,
	.field-error,
	.notice,
	.error p {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.field-error {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
	.error {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-info);
		background: var(--color-info-bg);
		font-size: var(--font-size-sm);
	}
	/* The live region stays in the page, so a later status is announced. */
	.notice:empty {
		padding: 0;
		background: none;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.actions .muted {
		flex: 1;
		min-width: 14rem;
	}
</style>

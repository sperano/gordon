<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { boardHref } from './board';
	import { failure, type CreateReceipt } from './newtask';
	import {
		configsOf,
		draftProblems,
		emptyDraft,
		MAX_DESCRIPTION,
		MAX_NAME,
		MAX_TITLE,
		onboardedMessage,
		refusedField,
		toggleConfig,
		withExisting,
		type NewProjectOptions,
		type ProjectDraft,
		type ProjectField
	} from './newproject';

	interface Props {
		options: NewProjectOptions;
		/** The project the onboarding task is created in. */
		project: string;
		onboard: (draft: ProjectDraft, key: string, start: boolean) => Promise<CreateReceipt>;
		newKey: () => string;
	}

	let { options, project, onboard, newKey }: Props = $props();

	const uid = $props.id();
	let draft = $state<ProjectDraft>(emptyDraft());
	let errors = $state<Partial<Record<ProjectField, string>>>({});
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();
	let busy = $state(false);
	/** The onboarding's idempotency key, kept until it is stored. */
	let key: string | undefined;
	let name: HTMLInputElement;

	const repository = $derived(`${options.owner}/${draft.name.trim() || '…'}`);
	const layered = $derived(configsOf(draft));
	const parents = $derived(options.parents.filter((p) => p !== draft.name.trim()));

	/** The id of a field's error, for aria-describedby. */
	function errorId(field: ProjectField): string {
		return `${uid}-${field}-error`;
	}

	/** What describes a field: its error when it has one, else its hint. */
	function describedBy(field: ProjectField, hint?: string): string | undefined {
		return errors[field] ? errorId(field) : hint ? `${uid}-${hint}` : undefined;
	}

	/** Stores the onboarding task: started (start) or for later. A retry
	 * after a failure sends the same key, so the task is created once. */
	async function submit(start: boolean) {
		if (busy) {
			return;
		}
		notice = undefined;
		error = undefined;
		errors = draftProblems(draft, options);
		if (Object.keys(errors).length > 0) {
			return;
		}
		// The fields are disabled while busy, so the draft reset on success
		// is the one sent: no edit lands during the request.
		busy = true;
		let stored = false;
		try {
			key ??= newKey();
			const sent = `${options.owner}/${draft.name.trim()}`;
			const receipt = await onboard($state.snapshot(draft), key, start);
			notice = onboardedMessage(sent, receipt.project, start, receipt.duplicate);
			key = undefined;
			draft = emptyDraft();
			stored = true;
		} catch (e) {
			const message = failure(e);
			const refused = refusedField(message);
			if (refused) {
				errors = { [refused.field]: refused.text };
			} else {
				error = `Could not start the onboarding: ${message}`;
			}
		} finally {
			busy = false;
		}
		if (stored) {
			// Enabled again only once the update is applied.
			await tick();
			name.focus();
		}
	}

	onMount(() => name.focus());
</script>

{#snippet fieldError(field: ProjectField)}
	{#if errors[field]}
		<p class="field-error" id={errorId(field)} role="alert">{errors[field]}</p>
	{/if}
{/snippet}

<form
	class="new-project"
	aria-label="New project"
	novalidate
	onsubmit={(e) => {
		e.preventDefault();
		void submit(true);
	}}
>
	<div class="row">
		<div class="field grow">
			<label for={`${uid}-name`}>Repository name</label>
			<input disabled={busy}
				bind:this={name}
				id={`${uid}-name`}
				type="text"
				autocomplete="off"
				autocapitalize="none"
				spellcheck="false"
				maxlength={MAX_NAME}
				aria-required="true"
				bind:value={draft.name}
				aria-invalid={errors.name ? 'true' : undefined}
				aria-describedby={describedBy('name', 'name-hint')}
			/>
			{@render fieldError('name')}
			{#if !errors.name}
				<p class="muted" id={`${uid}-name-hint`}>
					<code>{repository}</code> on GitHub. The name is also the project's and its Kelos Workspace's: lowercase
					letters, digits and hyphens.
				</p>
			{/if}
		</div>
		<fieldset class="field options">
			<legend>Repository</legend>
			<label class="option">
				<input disabled={busy}
					type="radio"
					name={`${uid}-existing`}
					checked={!draft.existing}
					onchange={() => (draft = withExisting(draft, false))}
				/>
				New: create it
			</label>
			<label class="option">
				<input disabled={busy}
					type="radio"
					name={`${uid}-existing`}
					checked={draft.existing}
					onchange={() => (draft = withExisting(draft, true))}
				/>
				Existing: adopt it as it is
			</label>
		</fieldset>
	</div>
	{#if draft.existing}
		<p class="muted">
			An existing repository keeps its visibility, license and description: the onboarding reads them from GitHub.
			Gordon cannot tell from here whether <code>{repository}</code> exists; the onboarding refuses a wrong answer.
		</p>
	{:else}
		<div class="row">
			<fieldset class="field options" aria-describedby={describedBy('visibility')}>
				<legend>Visibility</legend>
				{#each options.visibilities as v (v)}
					<label class="option">
						<input disabled={busy} type="radio" name={`${uid}-visibility`} value={v} bind:group={draft.visibility} />
						{v}
					</label>
				{/each}
				{@render fieldError('visibility')}
			</fieldset>
			<div class="field">
				<label for={`${uid}-license`}>License</label>
				<select disabled={busy}
					id={`${uid}-license`}
					bind:value={draft.license}
					aria-invalid={errors.license ? 'true' : undefined}
					aria-describedby={describedBy('license')}
				>
					<option value="" disabled>Pick one</option>
					{#each options.licenses as l (l)}
						<option value={l}>{l}</option>
					{/each}
				</select>
				{@render fieldError('license')}
			</div>
		</div>
		<div class="field">
			<label for={`${uid}-description`}>Description</label>
			<input disabled={busy}
				id={`${uid}-description`}
				type="text"
				autocomplete="off"
				maxlength={MAX_DESCRIPTION}
				bind:value={draft.description}
				aria-invalid={errors.description ? 'true' : undefined}
				aria-describedby={describedBy('description', 'description-hint')}
			/>
			{@render fieldError('description')}
			{#if !errors.description}
				<p class="muted" id={`${uid}-description-hint`}>One line, the repository's on GitHub. Optional.</p>
			{/if}
		</div>
	{/if}
	<div class="row">
		<div class="field grow">
			<label for={`${uid}-title`}>Project title</label>
			<input disabled={busy}
				id={`${uid}-title`}
				type="text"
				autocomplete="off"
				maxlength={MAX_TITLE}
				placeholder={draft.name.trim()}
				bind:value={draft.title}
				aria-invalid={errors.title ? 'true' : undefined}
				aria-describedby={describedBy('title', 'title-hint')}
			/>
			{@render fieldError('title')}
			{#if !errors.title}
				<p class="muted" id={`${uid}-title-hint`}>The project's display name. Empty: the repository's name.</p>
			{/if}
		</div>
		<div class="field">
			<label for={`${uid}-parent`}>Parent project</label>
			<select disabled={busy}
				id={`${uid}-parent`}
				bind:value={draft.parent}
				aria-invalid={errors.parent ? 'true' : undefined}
				aria-describedby={describedBy('parent', 'parent-hint')}
			>
				<option value="">None: a top-level project</option>
				{#each parents as p (p)}
					<option value={p}>{p}</option>
				{/each}
			</select>
			{@render fieldError('parent')}
			{#if !errors.parent}
				<p class="muted" id={`${uid}-parent-hint`}>Only a top-level project can be a parent; the onboarding checks it.</p>
			{/if}
		</div>
	</div>
	<fieldset class="field" aria-describedby={describedBy('agentConfigs', 'configs-hint')}>
		<legend>AgentConfigs</legend>
		{#if draft.existing}
			<label class="option">
				<input disabled={busy} type="checkbox" bind:checked={draft.detectConfigs} />
				Detect them from the repository's files
			</label>
		{/if}
		{#if !(draft.existing && draft.detectConfigs)}
			<div class="choices">
				{#each options.agentConfigs as c (c)}
					<label class="option">
						<input disabled={busy} type="checkbox" checked={draft.agentConfigs.includes(c)} onchange={() => (draft = toggleConfig(draft, c))} />
						{c}
					</label>
				{/each}
			</div>
			<label class="sub" for={`${uid}-other-configs`}>Others, not checked here</label>
			<input disabled={busy}
				id={`${uid}-other-configs`}
				type="text"
				autocomplete="off"
				autocapitalize="none"
				spellcheck="false"
				bind:value={draft.otherConfigs}
				aria-invalid={errors.agentConfigs ? 'true' : undefined}
				aria-describedby={describedBy('agentConfigs', 'configs-hint')}
			/>
			{@render fieldError('agentConfigs')}
			<p class="muted" id={`${uid}-configs-hint`}>
				{layered.length === 0 ? 'None: the base instructions only.' : `They layer in this order: ${layered.join(', ')}.`}
				Gordon lists the AgentConfigs its configured projects use; write any other the deployment has, separated by
				spaces. The onboarding refuses a name the deployment lacks.
			</p>
		{/if}
	</fieldset>
	<fieldset class="field" aria-describedby={describedBy('ciChecks', 'checks-hint')}>
		<legend>CI checks a pull request must pass</legend>
		{#if draft.existing}
			<label class="option">
				<input disabled={busy} type="checkbox" bind:checked={draft.detectChecks} />
				Take the checks of the repository's latest pull request
			</label>
		{/if}
		{#if !(draft.existing && draft.detectChecks)}
			<label class="sub" for={`${uid}-checks`}>Check names, one a line</label>
			<textarea disabled={busy}
				id={`${uid}-checks`}
				rows="3"
				spellcheck="false"
				bind:value={draft.ciChecks}
				aria-invalid={errors.ciChecks ? 'true' : undefined}
				aria-describedby={describedBy('ciChecks', 'checks-hint')}
			></textarea>
			{@render fieldError('ciChecks')}
			<p class="muted" id={`${uid}-checks-hint`}>
				Free text, not checked here: the names GitHub gives the checks (a workflow's job names). Empty: none.
			</p>
		{/if}
	</fieldset>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if notice}
		<p class="notice" role="status">
			{notice} <a href={boardHref(project)}>Open {project}'s board</a>
		</p>
	{/if}
	<div class="actions">
		<p class="muted">
			This creates a task in {project}, whose agent declares the project in the deployment's repository and opens a
			pull request for you to review. Nothing is created on GitHub or in the cluster before you merge it.
		</p>
		<button type="button" disabled={busy} onclick={() => submit(false)}>Save for later</button>
		<button type="submit" class="primary" disabled={busy}>Start onboarding</button>
	</div>
</form>

<style>
	.new-project {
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
	.grow {
		flex: 1;
		min-width: min(100%, 14rem);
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
	.options {
		align-self: flex-start;
		flex-direction: row;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.options legend {
		float: left;
		width: 100%;
		margin-bottom: var(--space-1);
	}
	.options .field-error {
		width: 100%;
	}
	.choices {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.field > label.option,
	.option {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-weight: 400;
	}
	.field > label.sub {
		font-weight: 400;
	}
	textarea {
		resize: vertical;
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
	}
	[aria-invalid='true'] {
		border-color: var(--color-danger);
	}
	.muted,
	.field-error,
	.error,
	.notice {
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
	.error,
	.notice {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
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
		min-width: min(100%, 14rem);
	}
</style>

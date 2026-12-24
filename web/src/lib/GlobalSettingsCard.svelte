<script lang="ts">
	// The settings page's section of the settings that are no project's:
	// a change is saved at once.
	import { failure } from './newtask';
	import type { GlobalSettings } from './settings';

	interface Props {
		settings: GlobalSettings;
		/** Replaces the settings; answers the stored ones. */
		save: (autoMerge: boolean) => Promise<GlobalSettings>;
		/** Reports the stored settings to the page. */
		onsaved: (settings: GlobalSettings) => void;
	}

	let { settings, save, onsaved }: Props = $props();

	const uid = $props.id();
	let busy = $state(false);
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();

	async function toggle(e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		busy = true;
		error = notice = undefined;
		try {
			onsaved(await save(box.checked));
			notice = 'Saved the global settings.';
		} catch (err) {
			box.checked = settings.autoMerge;
			error = `Could not save the global settings: ${failure(err)}`;
		} finally {
			busy = false;
		}
	}
</script>

<section class="surface global-settings" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Global settings</h2>
	<label>
		<input
			type="checkbox"
			checked={settings.autoMerge}
			disabled={busy}
			aria-describedby={`${uid}-auto-merge-hint`}
			onchange={toggle}
		/>
		Auto merge new tasks
	</label>
	<p class="muted" id={`${uid}-auto-merge-hint`}>
		What a new task takes when its creation does not say, in every project whose own auto-merge setting follows this
		one: from the new-task form, quick add or an agent alike.
		{#if !settings.autoMergeConfigured}
			No auto-merge label is configured: no task takes auto merge until one is.
		{/if}
	</p>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{:else if notice}
		<p class="muted" role="status">{notice}</p>
	{/if}
</section>

<style>
	.global-settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--page-wide);
		box-sizing: border-box;
	}
	h2,
	p {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		color: var(--color-danger);
	}
	label {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
	}
</style>

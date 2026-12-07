<script lang="ts">
	import { onMount } from 'svelte';
	import NewProjectForm from './NewProjectForm.svelte';
	import { failure } from './newtask';
	import type { NewProjectApi, NewProjectOptions } from './newproject';
	import { settingsHref } from './settings';

	interface Props {
		api: NewProjectApi;
		newKey?: () => string;
	}

	let { api, newKey = () => crypto.randomUUID() }: Props = $props();

	let options = $state<NewProjectOptions | undefined>();
	let error = $state<string | undefined>();

	async function read() {
		error = undefined;
		try {
			options = await api.options();
		} catch (e) {
			error = `Could not read what a new project takes: ${failure(e)}`;
		}
	}

	onMount(() => void read());
</script>

{#if error}
	<p class="error" role="alert">{error}</p>
	<button type="button" onclick={read}>Try again</button>
{:else if !options}
	<p class="muted">Reading what a new project takes…</p>
{:else if options.project === null}
	<p class="muted">
		The new-project form is off: this deployment names no onboarding project (<code>GORDON_ONBOARD_PROJECT</code> on
		the web mode), so there is nowhere to create the onboarding task. <a href={settingsHref(null)}>Back to the settings</a>
	</p>
{:else}
	<NewProjectForm {options} project={options.project} onboard={api.onboard} {newKey} />
{/if}

<style>
	.muted,
	.error {
		margin: 0 0 var(--space-2);
	}
	.muted {
		color: var(--color-muted);
	}
	.error {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

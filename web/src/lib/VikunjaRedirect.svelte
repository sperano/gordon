<script lang="ts">
	// An old Vikunja task link: reads which Gordon task the Vikunja task
	// became and replaces the location with that task's page.
	import { onMount } from 'svelte';
	import { threadHref } from './thread';

	interface Props {
		vikunjaId: number;
		/** Reads the Gordon task id of a Vikunja task (loadGordonId bound to fetch); null for none. */
		load: (vikunjaId: number) => Promise<string | null>;
		/** Replaces the location with href (history.replaceState). */
		replace: (href: string) => void;
	}

	let { vikunjaId, load, replace }: Props = $props();

	let missing = $state(false);
	let error = $state<string | undefined>();

	onMount(() => {
		let stopped = false;
		load(vikunjaId)
			.then((id) => {
				if (stopped) {
					return;
				}
				if (id === null) {
					missing = true;
				} else {
					replace(threadHref(id));
				}
			})
			.catch((e: unknown) => {
				error = e instanceof Error ? e.message : String(e);
			});
		return () => {
			stopped = true;
		};
	});
</script>

{#if missing}
	<section class="surface">
		<h2>No such task</h2>
		<p>No Gordon task for Vikunja task {vikunjaId}. <a href="/">Back to the inbox</a></p>
	</section>
{:else if error}
	<p class="error" role="alert">Could not look up the task: {error}</p>
{:else}
	<p class="loading">Looking up Vikunja task {vikunjaId}…</p>
{/if}

<style>
	.loading {
		color: var(--color-muted);
	}
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>

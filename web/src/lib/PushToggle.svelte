<script lang="ts">
	import { onMount } from 'svelte';
	import { disablePush, enablePush, pushState, type PushApi, type PushDevice, type PushState } from './webpush';

	interface Props {
		api: PushApi;
		device: PushDevice;
	}

	let { api, device }: Props = $props();

	/** Undefined until read. */
	let status = $state<PushState | undefined>();
	let key: string | null = null;
	let busy = $state(false);
	/** What failed last, cleared by the next success. */
	let failure = $state('');

	async function read() {
		try {
			key = await api.key();
			status = await pushState(key, device);
			failure = '';
		} catch {
			failure = 'push state not read';
		}
	}

	async function toggle(on: boolean) {
		busy = true;
		try {
			if (on && key !== null) {
				await enablePush(api, device, key);
			} else {
				await disablePush(api, device);
			}
			failure = '';
		} catch {
			failure = on ? 'push not turned on' : 'push not turned off';
		} finally {
			busy = false;
		}
		await read();
	}

	onMount(() => {
		read();
	});
</script>

{#if failure}
	<p class="chip warning">{failure}</p>
{/if}
{#if status === 'unsubscribed'}
	<button type="button" disabled={busy} onclick={() => toggle(true)}>Push notifications to this device</button>
{:else if status === 'subscribed'}
	<button type="button" disabled={busy} onclick={() => toggle(false)}>Stop pushing to this device</button>
{:else if status === 'denied'}
	<p class="meta">Notifications are blocked in this browser, so nothing can be pushed to it.</p>
{:else if status === 'unsupported'}
	<p class="meta">This browser cannot receive pushes. On an iPhone or iPad, add Gordon to the Home Screen and open it from there.</p>
{/if}

<style>
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>

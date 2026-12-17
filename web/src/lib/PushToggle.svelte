<script lang="ts">
	import { onMount } from 'svelte';
	import {
		disablePush,
		enablePush,
		pushState,
		restorePush,
		type PushApi,
		type PushDevice,
		type PushState
	} from './webpush';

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
	/** The read under way, which a toggle waits for: a read's restorePush
	 * finishing after the toggle would store a subscription it ended. */
	let reading: Promise<void> = Promise.resolve();

	/** Starts a read once the one under way is done. */
	function startRead(): Promise<void> {
		reading = reading.then(read);
		return reading;
	}

	/** Reads the state, and stores a subscribed device's subscription
	 * again (restorePush); never throws. */
	async function read() {
		try {
			key = await api.key();
			status = await pushState(key, device);
			failure = '';
		} catch {
			failure = 'push state not read';
			return;
		}
		if (status === 'subscribed') {
			await restorePush(api, device).catch(() => {
				failure = 'push subscription not stored';
			});
		}
	}

	async function toggle(on: boolean) {
		busy = true;
		await reading;
		let failed = '';
		try {
			if (on && key !== null) {
				await enablePush(api, device, key);
			} else {
				await disablePush(api, device);
			}
		} catch {
			failed = on ? 'push not turned on' : 'push not turned off';
		}
		await startRead();
		// Set after the read, whose success clears the failure shown.
		if (failed !== '') {
			failure = failed;
		}
		busy = false;
	}

	onMount(() => {
		startRead();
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

import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import PushToggle from './PushToggle.svelte';
import { fakeDevice, fakePushApi, KEYS } from './webpush.fixture';

const ON = 'Push notifications to this device';
const OFF = 'Stop pushing to this device';

/** Runs every pending promise callback: a macrotask starts only once the
 * microtask queue is empty. No time is waited for. */
function drain(): Promise<void> {
	return new Promise((resolve) => setTimeout(resolve, 0));
}

describe('PushToggle', () => {
	it('shows nothing while the deployment pushes nothing', async () => {
		const api = fakePushApi(null);
		const { container } = render(PushToggle, { api, device: fakeDevice() });
		await waitFor(() => expect(api.key).toHaveBeenCalled());
		await Promise.resolve();
		expect(container.textContent?.trim()).toBe('');
	});

	it('turns push on, and then offers to turn it off', async () => {
		const api = fakePushApi('BKEY');
		const device = fakeDevice();
		render(PushToggle, { api, device });
		await fireEvent.click(await screen.findByRole('button', { name: ON }));
		expect(device.subscribe).toHaveBeenCalledWith('BKEY');
		expect(api.subscribe).toHaveBeenCalledWith(KEYS);
		expect(await screen.findByRole('button', { name: OFF })).toBeTruthy();
	});

	it('turns push off', async () => {
		const api = fakePushApi('BKEY');
		render(PushToggle, { api, device: fakeDevice({ permission: 'granted', subscribed: true }) });
		await fireEvent.click(await screen.findByRole('button', { name: OFF }));
		expect(api.unsubscribe).toHaveBeenCalledWith(KEYS.endpoint);
		expect(await screen.findByRole('button', { name: ON })).toBeTruthy();
	});

	it('says so when Gordon did not store the subscription, after the state is read again', async () => {
		const device = fakeDevice();
		render(PushToggle, { api: fakePushApi('BKEY', { subscribe: true }), device });
		await fireEvent.click(await screen.findByRole('button', { name: ON }));
		await waitFor(() => expect(device.current).toHaveBeenCalledTimes(2));
		await drain();
		expect(screen.getByText('push not turned on')).toBeTruthy();
		expect(screen.getByRole('button', { name: ON })).toBeTruthy();
	});

	it('says so when the device did not unsubscribe, still offering to turn it off', async () => {
		const api = fakePushApi('BKEY');
		const device = fakeDevice({ permission: 'granted', subscribed: true, failingUnsubscribe: true });
		render(PushToggle, { api, device });
		await fireEvent.click(await screen.findByRole('button', { name: OFF }));
		await waitFor(() => expect(device.current).toHaveBeenCalledTimes(4));
		await drain();
		expect(screen.getByText('push not turned off')).toBeTruthy();
		expect(screen.getByRole('button', { name: OFF })).toBeTruthy();
		expect(api.unsubscribe).not.toHaveBeenCalled();
	});

	it("stores a subscribed device's subscription again when it reads the state", async () => {
		const api = fakePushApi('BKEY');
		render(PushToggle, { api, device: fakeDevice({ permission: 'granted', subscribed: true }) });
		await waitFor(() => expect(api.subscribe).toHaveBeenCalledWith(KEYS));
		expect(await screen.findByRole('button', { name: OFF })).toBeTruthy();
	});

	it('says so when the subscription read cannot be stored again', async () => {
		const api = fakePushApi('BKEY', { subscribe: true });
		render(PushToggle, { api, device: fakeDevice({ permission: 'granted', subscribed: true }) });
		expect(await screen.findByText('push subscription not stored')).toBeTruthy();
		expect(screen.getByRole('button', { name: OFF })).toBeTruthy();
	});

	it('says so when the state cannot be read', async () => {
		render(PushToggle, { api: fakePushApi('BKEY', { key: true }), device: fakeDevice() });
		expect(await screen.findByText('push state not read')).toBeTruthy();
		expect(screen.queryByRole('button')).toBeNull();
	});

	it('explains a browser without Web Push', async () => {
		render(PushToggle, { api: fakePushApi('BKEY'), device: fakeDevice({ supported: false }) });
		expect(await screen.findByText(/add Gordon to the Home Screen/)).toBeTruthy();
	});

	it('explains blocked notifications', async () => {
		render(PushToggle, { api: fakePushApi('BKEY'), device: fakeDevice({ permission: 'denied' }) });
		expect(await screen.findByText(/blocked in this browser/)).toBeTruthy();
	});

	it('turns push off only after a read under way stored the subscription again', async () => {
		const api = fakePushApi('BKEY');
		let stored = () => {};
		api.subscribe.mockImplementationOnce(() => new Promise<void>((resolve) => (stored = resolve)));
		const device = fakeDevice({ permission: 'granted', subscribed: true });
		render(PushToggle, { api, device });
		await waitFor(() => expect(api.subscribe).toHaveBeenCalledOnce());
		await fireEvent.click(await screen.findByRole('button', { name: OFF }));
		await drain();
		expect(device.unsubscribe).not.toHaveBeenCalled();
		stored();
		await waitFor(() => expect(api.unsubscribe).toHaveBeenCalledWith(KEYS.endpoint));
		expect(await screen.findByRole('button', { name: ON })).toBeTruthy();
		expect(api.subscribe).toHaveBeenCalledOnce();
	});
});

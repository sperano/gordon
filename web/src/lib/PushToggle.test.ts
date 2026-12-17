import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import PushToggle from './PushToggle.svelte';
import { fakeDevice, fakePushApi, KEYS } from './webpush.fixture';

const ON = 'Push notifications to this device';
const OFF = 'Stop pushing to this device';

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

	it('says so when Gordon did not store the subscription', async () => {
		render(PushToggle, { api: fakePushApi('BKEY', { subscribe: true }), device: fakeDevice() });
		await fireEvent.click(await screen.findByRole('button', { name: ON }));
		expect(await screen.findByText('push not turned on')).toBeTruthy();
		expect(await screen.findByRole('button', { name: ON })).toBeTruthy();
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
});

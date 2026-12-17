// A fake browser push and a fake Gordon side for the push tests.
import { vi } from 'vitest';
import type { PushApi, PushDevice, PushKeys } from './webpush';

export const KEYS: PushKeys = { endpoint: 'https://push.example/phone', p256dh: 'BP', auth: 'AU' };

/** A device with permission and, when subscribed, KEYS; its unsubscribe
 * fails when failingUnsubscribe. */
export function fakeDevice(
	opts: { supported?: boolean; permission?: NotificationPermission; subscribed?: boolean; failingUnsubscribe?: boolean } = {}
) {
	let sub: PushKeys | null = opts.subscribed ? KEYS : null;
	return {
		supported: vi.fn(() => opts.supported ?? true),
		permission: vi.fn(() => opts.permission ?? 'default'),
		current: vi.fn(async () => sub),
		subscribe: vi.fn(async () => {
			sub = KEYS;
			return KEYS;
		}),
		unsubscribe: vi.fn(async () => {
			if (opts.failingUnsubscribe) {
				throw new Error('push service unavailable');
			}
			const endpoint = sub?.endpoint ?? null;
			sub = null;
			return endpoint;
		})
	} satisfies PushDevice;
}

/** Gordon's side, with key and a subscribe that fails when failing. */
export function fakePushApi(key: string | null, failing: { subscribe?: boolean; key?: boolean } = {}) {
	return {
		key: vi.fn(async () => {
			if (failing.key) {
				throw new Error('database unavailable');
			}
			return key;
		}),
		subscribe: vi.fn(async () => {
			if (failing.subscribe) {
				throw new Error('database unavailable');
			}
		}),
		unsubscribe: vi.fn(async () => undefined)
	} satisfies PushApi;
}

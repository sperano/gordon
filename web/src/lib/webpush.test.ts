import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import {
	browserPush,
	disablePush,
	enablePush,
	keyBytes,
	keysOf,
	pushApi,
	pushState,
	registerServiceWorker,
	restorePush,
	whenActive,
	SERVICE_WORKER_PATH,
	SUBSCRIBE_WEB_PUSH,
	UNSUBSCRIBE_WEB_PUSH,
	WEB_PUSH_KEY_QUERY
} from './webpush';
import { fakeDevice, fakePushApi, KEYS } from './webpush.fixture';

function answering(data: unknown) {
	const bodies: { query: string; variables?: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('the push API', () => {
	it('reads the key', async () => {
		const { bodies, fetchFn } = answering({ webPushKey: 'BKEY' });
		expect(await pushApi(fetchFn).key()).toBe('BKEY');
		expect(bodies[0].query).toBe(WEB_PUSH_KEY_QUERY);
	});

	it('subscribes with the endpoint and keys', async () => {
		const { bodies, fetchFn } = answering({ subscribeWebPush: true });
		await pushApi(fetchFn).subscribe(KEYS);
		expect(bodies[0]).toEqual({ query: SUBSCRIBE_WEB_PUSH, variables: { ...KEYS } });
	});

	it('unsubscribes by endpoint', async () => {
		const { bodies, fetchFn } = answering({ unsubscribeWebPush: true });
		await pushApi(fetchFn).unsubscribe(KEYS.endpoint);
		expect(bodies[0]).toEqual({ query: UNSUBSCRIBE_WEB_PUSH, variables: { endpoint: KEYS.endpoint } });
	});
});

describe('pushState', () => {
	it('is off without a key, before asking the browser', async () => {
		const device = fakeDevice();
		expect(await pushState(null, device)).toBe('off');
		expect(device.supported).not.toHaveBeenCalled();
	});

	it.each([
		[{ supported: false }, 'unsupported'],
		[{ permission: 'denied' as const }, 'denied'],
		[{}, 'unsubscribed'],
		[{ permission: 'granted' as const, subscribed: true }, 'subscribed']
	])('tells %j as %s', async (opts, want) => {
		expect(await pushState('BKEY', fakeDevice(opts))).toBe(want);
	});
});

describe('enablePush and disablePush', () => {
	it('subscribes the device with the key, then stores it', async () => {
		const api = fakePushApi('BKEY');
		const device = fakeDevice();
		await enablePush(api, device, 'BKEY');
		expect(device.subscribe).toHaveBeenCalledWith('BKEY');
		expect(api.subscribe).toHaveBeenCalledWith(KEYS);
	});

	it('unsubscribes the device again when Gordon did not store it', async () => {
		const api = fakePushApi('BKEY', { subscribe: true });
		const device = fakeDevice();
		await expect(enablePush(api, device, 'BKEY')).rejects.toThrow('database unavailable');
		expect(device.unsubscribe).toHaveBeenCalledOnce();
		expect(await device.current()).toBeNull();
	});

	it('unsubscribes the device, then has Gordon forget it', async () => {
		const api = fakePushApi('BKEY');
		await disablePush(api, fakeDevice({ subscribed: true }));
		expect(api.unsubscribe).toHaveBeenCalledWith(KEYS.endpoint);
	});

	it('asks Gordon nothing for a device not subscribed', async () => {
		const api = fakePushApi('BKEY');
		await disablePush(api, fakeDevice());
		expect(api.unsubscribe).not.toHaveBeenCalled();
	});
});

describe('restorePush', () => {
	it("stores the device's subscription again", async () => {
		const api = fakePushApi('BKEY');
		await restorePush(api, fakeDevice({ subscribed: true }));
		expect(api.subscribe).toHaveBeenCalledWith(KEYS);
	});

	it('asks Gordon nothing for a device not subscribed', async () => {
		const api = fakePushApi('BKEY');
		await restorePush(api, fakeDevice());
		expect(api.subscribe).not.toHaveBeenCalled();
	});

	it("rejects with Gordon's refusal", async () => {
		const api = fakePushApi('BKEY', { subscribe: true });
		await expect(restorePush(api, fakeDevice({ subscribed: true }))).rejects.toThrow('database unavailable');
	});
});

describe('browserPush', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it('refuses to subscribe without a registered service worker, rather than wait for one', async () => {
		const getRegistration = vi.fn(async () => undefined);
		vi.stubGlobal('navigator', { serviceWorker: { getRegistration } });
		await expect(browserPush.subscribe('AQID')).rejects.toThrow('no service worker registered');
		expect(getRegistration).toHaveBeenCalledOnce();
	});

	it("subscribes through the registration with the key's bytes", async () => {
		const subscribe = vi.fn(async () => ({
			endpoint: KEYS.endpoint,
			toJSON: () => ({ endpoint: KEYS.endpoint, keys: { p256dh: KEYS.p256dh, auth: KEYS.auth } })
		}));
		vi.stubGlobal('navigator', { serviceWorker: { getRegistration: async () => ({ active: {}, pushManager: { subscribe } }) } });
		expect(await browserPush.subscribe('AQID')).toEqual(KEYS);
		expect(subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: new Uint8Array([1, 2, 3]) });
	});

	it('subscribes only once a worker still installing is active', async () => {
		const worker = fakeWorker('installing');
		const subscribe = vi.fn(async () => ({
			endpoint: KEYS.endpoint,
			toJSON: () => ({ endpoint: KEYS.endpoint, keys: { p256dh: KEYS.p256dh, auth: KEYS.auth } })
		}));
		vi.stubGlobal('navigator', {
			serviceWorker: { getRegistration: async () => ({ active: null, installing: worker, pushManager: { subscribe } }) }
		});
		const done = browserPush.subscribe('AQID');
		await vi.waitFor(() => expect(worker.addEventListener).toHaveBeenCalledOnce());
		expect(subscribe).not.toHaveBeenCalled();
		worker.become('activated');
		expect(await done).toEqual(KEYS);
		expect(subscribe).toHaveBeenCalledOnce();
	});
});

/** A service worker in state, whose become(next) fires its statechange. */
function fakeWorker(state: ServiceWorkerState) {
	const listeners: (() => void)[] = [];
	return {
		state,
		addEventListener: vi.fn((_: string, l: () => void) => listeners.push(l)),
		removeEventListener: vi.fn(),
		become(next: ServiceWorkerState) {
			this.state = next;
			listeners.forEach((l) => l());
		}
	};
}

function registration(r: object): ServiceWorkerRegistration {
	return r as unknown as ServiceWorkerRegistration;
}

describe('whenActive', () => {
	it('resolves at once with an active worker', async () => {
		await expect(whenActive(registration({ active: {} }))).resolves.toBeUndefined();
	});

	it('waits for an installing worker to activate', async () => {
		const worker = fakeWorker('installing');
		let done = false;
		const wait = whenActive(registration({ active: null, installing: worker })).then(() => {
			done = true;
		});
		worker.become('installed');
		await Promise.resolve();
		expect(done).toBe(false);
		worker.become('activating');
		await wait;
		expect(done).toBe(true);
		expect(worker.removeEventListener).toHaveBeenCalledOnce();
	});

	it('waits for a waiting worker to activate', async () => {
		const worker = fakeWorker('installed');
		const wait = whenActive(registration({ active: null, installing: null, waiting: worker }));
		worker.become('activated');
		await expect(wait).resolves.toBeUndefined();
	});

	it('rejects when the worker fails to install', async () => {
		const worker = fakeWorker('installing');
		const wait = whenActive(registration({ active: null, installing: worker }));
		worker.become('redundant');
		await expect(wait).rejects.toThrow('service worker not installed');
	});

	it('rejects a registration with no worker at all', async () => {
		await expect(whenActive(registration({ active: null, installing: null, waiting: null }))).rejects.toThrow(
			'no service worker active'
		);
	});
});

describe('keys', () => {
	it('decodes a base64url key, padding or not', () => {
		expect([...keyBytes('-_8')]).toEqual([0xfb, 0xff]);
		expect([...keyBytes('AQID')]).toEqual([1, 2, 3]);
	});

	it("reads a subscription's endpoint and keys", () => {
		const sub = {
			endpoint: KEYS.endpoint,
			toJSON: () => ({ endpoint: KEYS.endpoint, keys: { p256dh: KEYS.p256dh, auth: KEYS.auth } })
		} as unknown as PushSubscription;
		expect(keysOf(sub)).toEqual(KEYS);
	});
});

describe('registerServiceWorker', () => {
	it('registers the root worker where the browser has them', () => {
		const register = vi.fn(async () => ({}));
		registerServiceWorker({ serviceWorker: { register } } as unknown as Navigator);
		expect(register).toHaveBeenCalledWith(SERVICE_WORKER_PATH);
	});

	it('does nothing without them, and swallows a refusal', async () => {
		expect(() => registerServiceWorker({} as Navigator)).not.toThrow();
		const register = vi.fn(async () => {
			throw new Error('private window');
		});
		registerServiceWorker({ serviceWorker: { register } } as unknown as Navigator);
		await Promise.resolve();
		expect(register).toHaveBeenCalledOnce();
	});
});

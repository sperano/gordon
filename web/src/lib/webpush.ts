// Web Push of the notifications to this device: the service worker
// (public/sw.js) shows what Gordon's worker pushes, once the bell has
// subscribed this browser with the deployment's VAPID public key.
import { graphql, type Fetch } from './api';

export const WEB_PUSH_KEY_QUERY = `query WebPushKey { webPushKey }`;

export const SUBSCRIBE_WEB_PUSH = `mutation SubscribeWebPush($endpoint: String!, $p256dh: String!, $auth: String!) {
  subscribeWebPush(endpoint: $endpoint, p256dh: $p256dh, auth: $auth)
}`;

export const UNSUBSCRIBE_WEB_PUSH = `mutation UnsubscribeWebPush($endpoint: String!) {
  unsubscribeWebPush(endpoint: $endpoint)
}`;

/** The service worker's path: at the root, so its scope is the app. */
export const SERVICE_WORKER_PATH = '/sw.js';

/** A browser's subscription as Gordon stores it. */
export interface PushKeys {
	endpoint: string;
	p256dh: string;
	auth: string;
}

/** Gordon's side: the key to subscribe with, and the subscriptions. */
export interface PushApi {
	/** The VAPID public key, null while the deployment sets none. */
	key: () => Promise<string | null>;
	subscribe: (sub: PushKeys) => Promise<void>;
	unsubscribe: (endpoint: string) => Promise<void>;
}

export function pushApi(fetchFn: Fetch): PushApi {
	return {
		key: async () => (await graphql<{ webPushKey: string | null }>(fetchFn, WEB_PUSH_KEY_QUERY)).webPushKey,
		subscribe: async (sub) => {
			await graphql(fetchFn, SUBSCRIBE_WEB_PUSH, { ...sub });
		},
		unsubscribe: async (endpoint) => {
			await graphql(fetchFn, UNSUBSCRIBE_WEB_PUSH, { endpoint });
		}
	};
}

/** The browser's side: its push subscription, through the service
 * worker's registration (a fake in tests). */
export interface PushDevice {
	/** Whether the browser has Web Push here (on iOS, only an app added
	 * to the Home Screen does). */
	supported: () => boolean;
	permission: () => NotificationPermission;
	/** The current subscription, null for none. */
	current: () => Promise<PushKeys | null>;
	/** Asks for the permission and subscribes with key; called from a
	 * click, as browsers require. */
	subscribe: (key: string) => Promise<PushKeys>;
	/** Ends the current subscription, if any; its endpoint, or null. */
	unsubscribe: () => Promise<string | null>;
}

/** What the bell offers for this device. */
export type PushState = 'off' | 'unsupported' | 'denied' | 'unsubscribed' | 'subscribed';

/** The state from the key and the device: off without a key (the
 * deployment pushes nothing), then what the browser allows. */
export async function pushState(key: string | null, device: PushDevice): Promise<PushState> {
	if (key === null) {
		return 'off';
	}
	if (!device.supported()) {
		return 'unsupported';
	}
	if (device.permission() === 'denied') {
		return 'denied';
	}
	return (await device.current()) === null ? 'unsubscribed' : 'subscribed';
}

/** Subscribes the device with key and stores it in Gordon; a browser
 * that subscribed but could not be stored is unsubscribed again where it
 * can be (a failure there is ignored: the store's error is the one
 * thrown), so it rarely believes it gets pushes Gordon does not send. */
export async function enablePush(api: PushApi, device: PushDevice, key: string): Promise<void> {
	const sub = await device.subscribe(key);
	try {
		await api.subscribe(sub);
	} catch (e) {
		await device.unsubscribe().catch(() => null);
		throw e;
	}
}

/** Stores the device's current subscription in Gordon again, if it has
 * one (Gordon renews a stored endpoint's keys): a subscription the
 * service worker renewed but could not store reaches Gordon this way. */
export async function restorePush(api: PushApi, device: PushDevice): Promise<void> {
	const sub = await device.current();
	if (sub !== null) {
		await api.subscribe(sub);
	}
}

/** Ends the device's subscription, then has Gordon forget it. */
export async function disablePush(api: PushApi, device: PushDevice): Promise<void> {
	const endpoint = await device.unsubscribe();
	if (endpoint !== null) {
		await api.unsubscribe(endpoint);
	}
}

/** The applicationServerKey of a base64url key. */
export function keyBytes(key: string): Uint8Array<ArrayBuffer> {
	const b64 = key.replace(/-/g, '+').replace(/_/g, '/');
	const raw = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4));
	return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

/** A subscription's endpoint and keys. */
export function keysOf(sub: PushSubscription): PushKeys {
	const json = sub.toJSON();
	return { endpoint: json.endpoint ?? sub.endpoint, p256dh: json.keys?.p256dh ?? '', auth: json.keys?.auth ?? '' };
}

/** Registers the service worker, where the browser has them; a refusal
 * (a private window, an old browser) leaves the app as it was. */
export function registerServiceWorker(nav: Navigator = navigator): void {
	if ('serviceWorker' in nav) {
		nav.serviceWorker.register(SERVICE_WORKER_PATH).catch(() => undefined);
	}
}

/** Resolves once reg has an active worker, which pushManager.subscribe
 * needs: a worker still installing just after the first registration is
 * waited for; one that fails to install (redundant) rejects. */
export function whenActive(reg: ServiceWorkerRegistration): Promise<void> {
	if (reg.active) {
		return Promise.resolve();
	}
	const worker = reg.installing ?? reg.waiting;
	if (!worker) {
		return Promise.reject(new Error('no service worker active'));
	}
	return new Promise((resolve, reject) => {
		const settle = () => {
			if (worker.state === 'activating' || worker.state === 'activated') {
				worker.removeEventListener('statechange', settle);
				resolve();
			} else if (worker.state === 'redundant') {
				worker.removeEventListener('statechange', settle);
				reject(new Error('service worker not installed'));
			}
		};
		worker.addEventListener('statechange', settle);
	});
}

/** The browser's PushManager, through the service worker's registration. */
export const browserPush: PushDevice = {
	supported: () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window,
	permission: () => Notification.permission,
	current: async () => {
		// getRegistration, not ready: a worker that never registered
		// means no subscription, not a wait forever.
		const reg = await navigator.serviceWorker.getRegistration();
		const sub = reg ? await reg.pushManager.getSubscription() : null;
		return sub === null ? null : keysOf(sub);
	},
	subscribe: async (key) => {
		// getRegistration, not ready, as in current: a worker that never
		// registered would leave the click waiting forever.
		const reg = await navigator.serviceWorker.getRegistration();
		if (!reg) {
			throw new Error('no service worker registered');
		}
		await whenActive(reg);
		const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) });
		return keysOf(sub);
	},
	unsubscribe: async () => {
		const reg = await navigator.serviceWorker.getRegistration();
		const sub = reg ? await reg.pushManager.getSubscription() : null;
		if (sub === null) {
			return null;
		}
		await sub.unsubscribe();
		return sub.endpoint;
	}
};

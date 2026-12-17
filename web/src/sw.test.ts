// public/sw.js, run in a fake service worker global: what it shows for
// a push, what a click opens, and how it reports a renewed subscription.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { runInNewContext } from 'node:vm';
import { describe, expect, it, vi } from 'vitest';

const ORIGIN = 'https://gordon.example';
const source = readFileSync(join(process.cwd(), 'public', 'sw.js'), 'utf8');

interface FakeWindow {
	url: string;
	focus: ReturnType<typeof vi.fn>;
}

/** Loads the worker with windows open; its listeners, and what it did. */
function load(windows: FakeWindow[] = [], answer: () => Response = () => new Response('{}')) {
	const listeners = new Map<string, (e: unknown) => void>();
	const showNotification = vi.fn(async () => undefined);
	const openWindow = vi.fn(async () => null);
	const subscribe = vi.fn(async () => ({
		toJSON: () => ({ endpoint: 'https://push.example/new', keys: { p256dh: 'NP', auth: 'NA' } })
	}));
	const fetchFn = vi.fn(async () => answer());
	const self = {
		addEventListener: (name: string, fn: (e: unknown) => void) => listeners.set(name, fn),
		skipWaiting: vi.fn(),
		location: new URL(ORIGIN + '/sw.js'),
		registration: { showNotification, pushManager: { subscribe } },
		clients: { claim: vi.fn(async () => undefined), matchAll: vi.fn(async () => windows), openWindow }
	};
	runInNewContext(source, { self, URL, JSON, fetch: fetchFn });
	return { listeners, showNotification, openWindow, subscribe, fetchFn };
}

/** Dispatches event to the listener of name; the promise it waits on. */
async function dispatch(listeners: Map<string, (e: unknown) => void>, name: string, event: object) {
	let waited: Promise<unknown> = Promise.resolve();
	listeners.get(name)!({ ...event, waitUntil: (p: Promise<unknown>) => (waited = p) });
	await waited;
}

function pushData(payload: unknown) {
	return {
		json: () => {
			if (typeof payload === 'string') {
				return JSON.parse(payload);
			}
			return payload;
		}
	};
}

describe('the service worker', () => {
	it("shows a push's title, body and tag, keeping its page", async () => {
		const sw = load();
		await dispatch(sw.listeners, 'push', {
			data: pushData({ title: 'Waiting on you: Fix it', body: 'gordon', url: '/tasks/7', tag: 'gordon-task-7' })
		});
		expect(sw.showNotification).toHaveBeenCalledWith('Waiting on you: Fix it', {
			body: 'gordon',
			icon: '/icon-192.png',
			data: { url: '/tasks/7' },
			tag: 'gordon-task-7',
			renotify: true
		});
	});

	it.each([
		['no data', undefined],
		['a payload that is no JSON', pushData('not json{')],
		['a payload that is no object', pushData('3')],
		['fields of the wrong type', pushData({ title: 7, body: null, url: 'https://evil.example/', tag: 1 })]
	])('shows a plain notification for %s', async (_name, data) => {
		const sw = load();
		await dispatch(sw.listeners, 'push', { data });
		expect(sw.showNotification).toHaveBeenCalledWith('Gordon', {
			body: '',
			icon: '/icon-192.png',
			data: { url: '/' }
		});
	});

	it.each(['//evil.example/x', '/\\evil.example', '/\t/evil.example', '/\n/evil.example', 'https://evil.example/', 'tasks/7'])(
		'never opens another site from the url %j',
		async (url) => {
			const sw = load();
			await dispatch(sw.listeners, 'push', { data: pushData({ title: 't', url }) });
			expect(sw.showNotification.mock.calls[0]).toEqual(['t', expect.objectContaining({ data: { url: '/' } })]);
		}
	);

	it("focuses a window already on the task's page", async () => {
		const open = { url: ORIGIN + '/tasks/7', focus: vi.fn(async () => undefined) };
		const other = { url: ORIGIN + '/', focus: vi.fn(async () => undefined) };
		const sw = load([other, open]);
		const close = vi.fn();
		await dispatch(sw.listeners, 'notificationclick', { notification: { close, data: { url: '/tasks/7' } } });
		expect(close).toHaveBeenCalledOnce();
		expect(open.focus).toHaveBeenCalledOnce();
		expect(other.focus).not.toHaveBeenCalled();
		expect(sw.openWindow).not.toHaveBeenCalled();
	});

	it("opens the task's page when no window shows it, and the inbox for a foreign url", async () => {
		const inbox = { url: ORIGIN + '/', focus: vi.fn(async () => undefined) };
		const sw = load([inbox]);
		await dispatch(sw.listeners, 'notificationclick', { notification: { close: vi.fn(), data: { url: '/tasks/7' } } });
		expect(sw.openWindow.mock.calls).toEqual([[ORIGIN + '/tasks/7']]);
		expect(inbox.focus).not.toHaveBeenCalled();
		await dispatch(sw.listeners, 'notificationclick', {
			notification: { close: vi.fn(), data: { url: 'https://evil.example/' } }
		});
		expect(inbox.focus).toHaveBeenCalledOnce();
		expect(sw.openWindow).toHaveBeenCalledOnce();
	});

	it('subscribes again with the same key on a renewal, then forgets the old endpoint', async () => {
		const sw = load();
		const key = new Uint8Array([4, 1]);
		await dispatch(sw.listeners, 'pushsubscriptionchange', {
			oldSubscription: { endpoint: 'https://push.example/old', options: { applicationServerKey: key } }
		});
		expect(sw.subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: key });
		const bodies = sw.fetchFn.mock.calls.map((c) => {
			const [path, init] = c as unknown as [string, RequestInit];
			expect(path).toBe('/api/graphql');
			expect(init.credentials).toBe('same-origin');
			return JSON.parse(init.body as string).variables;
		});
		expect(bodies).toEqual([
			{ endpoint: 'https://push.example/new', p256dh: 'NP', auth: 'NA' },
			{ endpoint: 'https://push.example/old' }
		]);
	});

	it.each([
		['an HTTP error', () => new Response('denied', { status: 502 }), 'HTTP 502'],
		[
			'a GraphQL error',
			() => new Response(JSON.stringify({ errors: [{ message: 'at most 20 browsers may subscribe at once' }] })),
			'at most 20 browsers may subscribe at once'
		]
	])('keeps the old endpoint when Gordon answers the renewal with %s', async (_name, answer, message) => {
		const sw = load([], answer);
		const renewal = dispatch(sw.listeners, 'pushsubscriptionchange', {
			oldSubscription: { endpoint: 'https://push.example/old', options: { applicationServerKey: new Uint8Array([4]) } }
		});
		await expect(renewal).rejects.toThrow(message);
		const queries = sw.fetchFn.mock.calls.map((c) => JSON.parse((c as unknown as [string, RequestInit])[1].body as string).query);
		expect(queries).toHaveLength(1);
		expect(queries[0]).toContain('subscribeWebPush');
	});

	it('keeps a renewed subscription whose endpoint did not change', async () => {
		const sw = load();
		await dispatch(sw.listeners, 'pushsubscriptionchange', {
			oldSubscription: { endpoint: 'https://push.example/new', options: { applicationServerKey: new Uint8Array([4]) } }
		});
		const queries = sw.fetchFn.mock.calls.map((c) => JSON.parse((c as unknown as [string, RequestInit])[1].body as string).query);
		expect(queries).toHaveLength(1);
		expect(queries[0]).toContain('subscribeWebPush');
	});

	it('does nothing on a renewal without the old subscription', async () => {
		const sw = load();
		listenersCall(sw.listeners, 'pushsubscriptionchange', { oldSubscription: null });
		expect(sw.subscribe).not.toHaveBeenCalled();
	});
});

function listenersCall(listeners: Map<string, (e: unknown) => void>, name: string, event: object) {
	listeners.get(name)!({ ...event, waitUntil: vi.fn() });
}

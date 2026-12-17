// @ts-nocheck: a service worker's globals (self.registration, clients, push
// events) are not in the app's DOM typings this file is checked against.
// Gordon's service worker: it shows the notifications Gordon's worker
// pushes (internal/webpush: a JSON payload of title, body, url and tag)
// and opens the task's page on a click. Plain script, served from the
// site's root so its scope is the whole app; registered by
// src/lib/webpush.ts. Nothing is cached: the app works as before offline
// or not.
'use strict';

/** The title shown when a payload carries none. */
var DEFAULT_TITLE = 'Gordon';
/** The icon of every notification, from the web app manifest. */
var ICON = '/icon-192.png';
/** The GraphQL path the subscription change reports to (src/lib/api.ts). */
var GRAPHQL_PATH = '/api/graphql';

/** path when it resolves to a path on this origin ("/tasks/7"), "/"
 * otherwise: a payload never opens another site. The URL parser decides,
 * as it is the one that opens it ("//", "/\\", a tab or a newline it
 * strips all lead elsewhere). */
function samePath(path) {
	if (typeof path !== 'string' || path.charAt(0) !== '/') {
		return '/';
	}
	var u;
	try {
		u = new URL(path, self.location.origin);
	} catch (e) {
		return '/';
	}
	return u.origin === self.location.origin ? u.pathname + u.search + u.hash : '/';
}

/** The payload's fields, defaults for any missing or not a string. */
function readPayload(data) {
	var p = {};
	try {
		p = data ? data.json() : {};
	} catch (e) {
		p = {};
	}
	if (p === null || typeof p !== 'object') {
		p = {};
	}
	return {
		title: typeof p.title === 'string' && p.title !== '' ? p.title : DEFAULT_TITLE,
		body: typeof p.body === 'string' ? p.body : '',
		url: samePath(p.url),
		tag: typeof p.tag === 'string' ? p.tag : ''
	};
}

self.addEventListener('install', function () {
	self.skipWaiting();
});

self.addEventListener('activate', function (event) {
	event.waitUntil(self.clients.claim());
});

self.addEventListener('push', function (event) {
	var p = readPayload(event.data);
	var options = { body: p.body, icon: ICON, data: { url: p.url } };
	if (p.tag !== '') {
		// A task's later notification replaces its earlier one.
		options.tag = p.tag;
		options.renotify = true;
	}
	event.waitUntil(self.registration.showNotification(p.title, options));
});

self.addEventListener('notificationclick', function (event) {
	event.notification.close();
	var data = event.notification.data || {};
	var url = new URL(samePath(data.url), self.location.origin).href;
	event.waitUntil(
		self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(function (windows) {
			for (var i = 0; i < windows.length; i++) {
				if (windows[i].url === url && 'focus' in windows[i]) {
					return windows[i].focus();
				}
			}
			return self.clients.openWindow(url);
		})
	);
});

/** Sends one GraphQL operation with the session's cookie; it rejects
 * unless Gordon answered it without errors. */
function graphql(query, variables) {
	return fetch(GRAPHQL_PATH, {
		method: 'POST',
		credentials: 'same-origin',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ query: query, variables: variables })
	}).then(function (res) {
		if (!res.ok) {
			throw new Error('HTTP ' + res.status);
		}
		return res.json().then(function (body) {
			if (body && Array.isArray(body.errors) && body.errors.length > 0) {
				throw new Error(String(body.errors[0].message));
			}
			return body;
		});
	});
}

// The browser renewed the subscription (an expiry, a key rotation):
// subscribe again with the same key and tell Gordon, which forgets the
// old endpoint once the new one is stored. A store that fails leaves
// the old endpoint (its push service answers it is gone, and the worker
// drops it) and the event rejects; the bell's panel stores the new one
// the next time it reads the state (src/lib/webpush.ts's restorePush).
self.addEventListener('pushsubscriptionchange', function (event) {
	var old = event.oldSubscription;
	var options = old && old.options;
	if (!options || !options.applicationServerKey) {
		return;
	}
	event.waitUntil(
		self.registration.pushManager
			.subscribe({ userVisibleOnly: true, applicationServerKey: options.applicationServerKey })
			.then(function (sub) {
				var json = sub.toJSON();
				return graphql(
					'mutation SubscribeWebPush($endpoint: String!, $p256dh: String!, $auth: String!) { subscribeWebPush(endpoint: $endpoint, p256dh: $p256dh, auth: $auth) }',
					{ endpoint: json.endpoint, p256dh: json.keys.p256dh, auth: json.keys.auth }
				).then(function () {
					if (json.endpoint === old.endpoint) {
						return undefined;
					}
					return graphql('mutation UnsubscribeWebPush($endpoint: String!) { unsubscribeWebPush(endpoint: $endpoint) }', {
						endpoint: old.endpoint
					});
				});
			})
	);
});
